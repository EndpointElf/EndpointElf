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
	if base == "" {
		if st, statErr := os.Stat(outputFilename); statErr == nil && !st.IsDir() && !isTypeSpecFilename(outputFilename) {
			base = outputFilename
		}
	}
	opts.BaseFilename = base

	if options.Logger != nil {
		options.Logger.Info("extracting HTTP routes from %s (engine=%s)", strings.Join(sourceDirs, ", "), orDefault(engine, "auto"))
	}

	res, err := openapi.GenerateWithOptions(sourceDirs, opts)
	if err != nil {
		return err
	}
	if format == endpointelf.FormatTypeSpec {
		err = typespec.WriteDocument(res.Document, outputFilename)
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

func isTypeSpecFilename(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".tsp")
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
