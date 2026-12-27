package update

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndpointElf/EndpointElf/internal/endpointelf"
	"github.com/EndpointElf/EndpointElf/internal/syncbuf"
	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/EndpointElf/EndpointElf/pkg/typespec"
	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

type Options struct {
	Config endpointelf.Config

	Cleanup bool
	Debug   bool
	Trace   bool

	Logger syncbuf.Logger
	Stderr io.Writer
}

func Run(sourceDirs []string, options Options) error {
	if options.Logger != nil {
		options.Logger.Debug("update.Run in %v", strings.Join(sourceDirs, ", "))
	}
	if len(sourceDirs) == 0 {
		return fmt.Errorf("no source directories")
	}

	format, formatSpecified, err := endpointelf.ParseOutputFormat(options.Config.OutputFormat)
	if err != nil {
		return err
	}

	outputFilename := options.Config.OutputPath
	if !formatSpecified && isTypeSpecFilename(outputFilename) {
		format = endpointelf.FormatTypeSpec
	}
	if outputFilename == "" {
		if format == endpointelf.FormatTypeSpec {
			outputFilename = "main.tsp"
		} else {
			outputFilename = "openapi.yaml"
		}
	}

	if format == endpointelf.FormatTypeSpec && strings.TrimSpace(options.Config.OpenAPIVersion) != "" {
		return fmt.Errorf("--openapi-version applies only to OpenAPI output and cannot be combined with TypeSpec output")
	}

	engine := options.Config.Engine
	if engine == "" && options.Config.AST.Engine != "" {
		engine = options.Config.AST.Engine
	}

	opts := openapi.GenerateOptions{
		Extract: extract.Options{
			Engine:       engine,
			ExcludePaths: options.Config.ExcludePaths,
			IncludePaths: options.Config.IncludePaths,
		},
		MaxOperations: options.Config.License.MaxOperations(),
		IncludeRoutes: options.Config.IncludeRoutes,
		ExcludeRoutes: options.Config.ExcludeRoutes,
	}

	if format != endpointelf.FormatTypeSpec {
		openapiVersion, specified, verErr := openapi.ParseOpenAPIVersion(options.Config.OpenAPIVersion)
		if verErr != nil {
			return verErr
		}
		if specified {
			opts.OpenAPIVersion = openapiVersion
		}
	}

	base := options.Config.BaseDocument
	if base == "" && format != endpointelf.FormatTypeSpec {
		base = implicitOpenAPIBase(outputFilename)
	}
	opts.BaseFilename = base

	if options.Logger != nil {
		options.Logger.Info("extracting HTTP routes from %s (engine=%s)", strings.Join(sourceDirs, ", "), orDefault(engine, "auto"))
	}

	res, err := openapi.GenerateWithOptions(sourceDirs, opts)
	if err != nil {
		return err
	}
	var tspStats typespec.Stats
	if format == endpointelf.FormatTypeSpec {
		tspStats, err = typespec.WriteDocumentWithStats(res.Document, outputFilename)
	} else {
		err = openapi.WriteDocument(res.Document, outputFilename)
	}
	if err != nil {
		return err
	}

	w := options.Stderr
	if w == nil {
		w = os.Stderr
	}
	for _, msg := range res.Warnings {
		fmt.Fprintln(w, msg)
		if options.Logger != nil {
			options.Logger.Info("%s", msg)
		}
	}

	if res.Truncated {
		var msg string
		if options.Config.License.Status.Licensed {
			msg = fmt.Sprintf("Generated %d of %d detected operations (license operation limit %d).",
				res.EmittedOperations, res.TotalOperations, options.Config.License.MaxOperations())
		} else {
			msg = fmt.Sprintf("Generated %d of %d detected operations (free tier limit). Set ENDPOINTELF_LICENSE_KEY to unlock all %d.",
				res.EmittedOperations, res.TotalOperations, res.TotalOperations)
		}
		if res.RetainedOperations > 0 {
			msg += fmt.Sprintf(" %d operation(s) from the existing document were kept without being refreshed.", res.RetainedOperations)
		}
		fmt.Fprintln(w, msg)
		if options.Logger != nil {
			options.Logger.Info("%s", msg)
		}
	}

	if options.Logger != nil {
		if format == endpointelf.FormatTypeSpec {
			options.Logger.Info("wrote %d operation(s) to %s", tspStats.EmittedOperations, outputFilename)
			if tspStats.OmittedOperations > 0 {
				options.Logger.Info("omitted %d operation(s) that cannot be represented in TypeSpec", tspStats.OmittedOperations)
			}
		} else {
			wrote := res.DocumentOperations
			if wrote == 0 {
				wrote = countOpenAPIRoutes(res.Document)
			}
			options.Logger.Info("wrote %d operation(s) to %s", wrote, outputFilename)
		}
	}
	return nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func isTypeSpecFilename(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".tsp")
}

// implicitOpenAPIBase returns path when it exists as a file whose contents are
// not TypeSpec source, so a re-run of OpenAPI output can merge into the
// existing document. Selection is by content, not suffix: an OpenAPI document
// stored at a .tsp path is selected, and TypeSpec source at any path is not.
//
// A missing path or a directory yields no base. If the file exists but cannot
// be read, path is still returned so the OpenAPI loader reports the read error.
func implicitOpenAPIBase(path string) string {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return path
	}
	if looksLikeTypeSpecSource(data) {
		return ""
	}
	return path
}

func looksLikeTypeSpecSource(data []byte) bool {
	s := strings.TrimSpace(string(data))
	s = strings.TrimPrefix(s, "\ufeff")
	// OpenAPI YAML can place `openapi` after a block scalar that contains
	// TypeSpec-like tokens such as `using`; classify a parsed OpenAPI root
	// before statement heuristics.
	if looksLikeOpenAPIDocument([]byte(s)) {
		return false
	}
	inBlock := false
	meaningful := 0
	const maxMeaningful = 8
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if inBlock {
			idx := strings.Index(line, "*/")
			if idx < 0 {
				continue
			}
			inBlock = false
			line = strings.TrimSpace(line[idx+2:])
		}
		for line != "" {
			if strings.HasPrefix(line, "//") {
				if isTypeSpecFilenameDirective(line) {
					return true
				}
				break
			}
			if strings.HasPrefix(line, "/*") {
				rest := line[2:]
				idx := strings.Index(rest, "*/")
				if idx < 0 {
					inBlock = true
					break
				}
				line = strings.TrimSpace(rest[idx+2:])
				continue
			}
			if strings.HasPrefix(line, "#") {
				// TypeSpec directives (#suppress, #deprecated) do not
				// count toward maxMeaningful.
				break
			}
			if looksLikeOpenAPIContent(line) {
				return false
			}
			if looksLikeTypeSpecStmt(line) {
				return true
			}
			meaningful++
			if meaningful >= maxMeaningful {
				return false
			}
			break
		}
	}
	return false
}

func isTypeSpecFilenameDirective(line string) bool {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "//"))
	return strings.HasPrefix(rest, "@filename")
}

func looksLikeOpenAPIDocument(data []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return false
	}
	n := &doc
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return false
		}
		n = n.Content[0]
	}
	if n.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind != yaml.ScalarNode {
			continue
		}
		if key.Value == "openapi" || key.Value == "swagger" {
			return true
		}
	}
	return false
}

func looksLikeOpenAPIContent(line string) bool {
	if strings.HasPrefix(line, "{") {
		return true
	}
	switch {
	case strings.HasPrefix(line, "openapi:"),
		strings.HasPrefix(line, "swagger:"),
		strings.HasPrefix(line, "info:"),
		strings.HasPrefix(line, "paths:"):
		return true
	}
	return false
}

func looksLikeTypeSpecStmt(line string) bool {
	if strings.HasPrefix(line, "@") {
		return true
	}
	for _, kw := range []string{
		"import", "using", "namespace", "model", "interface",
		"alias", "enum", "scalar", "op", "union",
		"const", "extern",
	} {
		if line == kw {
			return true
		}
		if !strings.HasPrefix(line, kw) || len(line) == len(kw) {
			continue
		}
		switch line[len(kw)] {
		case ' ', '\t', '{', ';', '(':
			return true
		}
	}
	return false
}

func countOpenAPIRoutes(doc *openapi3.T) int {
	if doc == nil || doc.Paths == nil {
		return 0
	}
	count := 0
	for _, path := range doc.Paths.Map() {
		count += len(path.Operations())
	}
	return count
}
