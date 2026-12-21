package update

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EndpointElf/EndpointElf/internal/endpointelf"
	"github.com/EndpointElf/EndpointElf/internal/syncbuf"
	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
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

	outputFilename := options.Config.OutputPath
	if outputFilename == "" {
		outputFilename = "openapi.yaml"
	}

	base := options.Config.BaseDocument
	if base == "" {
		if st, err := os.Stat(outputFilename); err == nil && !st.IsDir() {
			base = outputFilename
		}
	}

	engine := options.Config.Engine
	if engine == "" && options.Config.AST.Engine != "" {
		engine = options.Config.AST.Engine
	}

	openapiVersion, specified, err := openapi.ParseOpenAPIVersion(options.Config.OpenAPIVersion)
	if err != nil {
		return err
	}
	opts := openapi.GenerateOptions{
		Extract: extract.Options{
			Engine:       engine,
			ExcludePaths: options.Config.ExcludePaths,
			IncludePaths: options.Config.IncludePaths,
		},
		BaseFilename:  base,
		MaxOperations: options.Config.License.MaxOperations(),
	}
	if specified {
		opts.OpenAPIVersion = openapiVersion
	}

	if options.Logger != nil {
		options.Logger.Info("extracting HTTP routes from %s (engine=%s)", strings.Join(sourceDirs, ", "), orDefault(engine, "auto"))
	}

	res, err := openapi.GenerateFileWithOptions(sourceDirs, opts, outputFilename)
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
		wrote := res.DocumentOperations
		if wrote == 0 {
			wrote = countOpenAPIRoutes(res.Document)
		}
		options.Logger.Info("wrote %d operation(s) to %s", wrote, outputFilename)
	}
	return nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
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
