package update

import (
	"fmt"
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

	if options.Logger != nil {
		options.Logger.Info("extracting HTTP routes from %s (engine=%s)", strings.Join(sourceDirs, ", "), orDefault(engine, "auto"))
	}

	doc, err := openapi.GenerateFile(sourceDirs, extract.Options{Engine: engine}, base, outputFilename)
	if err != nil {
		return err
	}

	if options.Logger != nil {
		options.Logger.Info("wrote %d operation(s) to %s", countOpenAPIRoutes(doc), outputFilename)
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
