// Command endpointelf generates OpenAPI or TypeSpec documents from Go HTTP source.
//
// Documentation: https://endpointelf.com
package main

import (
	"fmt"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	"github.com/EndpointElf/EndpointElf"
	"github.com/EndpointElf/EndpointElf/cmd/endpointelf/update"
	"github.com/EndpointElf/EndpointElf/internal/endpointelf"
	"github.com/EndpointElf/EndpointElf/internal/syncbuf"

	"github.com/urfave/cli/v2"
)

var (
	flagBaseDoc = &cli.StringFlag{
		Name:    "base",
		Usage:   "Existing OpenAPI document to merge into (preserves summary, description, tags, info)",
		Aliases: []string{"b"},
	}
	flagOutput = &cli.StringFlag{
		Name:    "output",
		Usage:   "Filepath to write the spec (default: openapi.yaml, or main.tsp for TypeSpec)",
		Aliases: []string{"o"},
	}
	flagOutputFormat = &cli.StringFlag{
		Name:        "output.format",
		Aliases:     []string{"format"},
		Usage:       "Output format: openapi (default) or typespec",
		DefaultText: "openapi",
	}
	flagConfig = &cli.StringFlag{
		Name:    "config",
		Usage:   "Path to an EndpointElf config file (endpointelf.yaml)",
		Aliases: []string{"c"},
	}
	flagEngine = &cli.StringFlag{
		Name:        "engine",
		Usage:       "Route detector: auto, stdlib, gorilla, gin, chi, or httprouter",
		DefaultText: "auto",
	}
	flagOpenAPIVersion = &cli.StringFlag{
		Name:        "openapi-version",
		Usage:       "OpenAPI version to emit: 3.0.3 (default) or 3.1.1; aliases 3.0 and 3.1",
		DefaultText: "3.0.3",
	}
	flagIncludeRoute = &cli.StringSliceFlag{
		Name:  "include-route",
		Usage: "Keep only routes matching PATH or \"METHOD PATH\" (repeatable). Overrides config includeRoutes",
	}
	flagExcludeRoute = &cli.StringSliceFlag{
		Name:  "exclude-route",
		Usage: "Drop routes matching PATH or \"METHOD PATH\" (repeatable). Overrides config excludeRoutes",
	}
	flagLicenseKey = &cli.StringFlag{
		Name:  "license-key",
		Usage: "Offline license key (overrides config license.key; ENDPOINTELF_LICENSE_KEY is also honored)",
	}
	flagVerbose = &cli.BoolFlag{
		Name:  "verbose",
		Usage: "Verbose logging",
	}
	flagDebug = &cli.BoolFlag{
		Name:   "debug",
		Usage:  "Debug logging",
		Hidden: true,
	}
	flagTrace = &cli.BoolFlag{
		Name:   "trace",
		Usage:  "Trace logging",
		Hidden: true,
	}
)

func main() {
	if err := newApp().Run(os.Args); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}
}

func newApp() *cli.App {
	return &cli.App{
		Name:                      "EndpointElf",
		Usage:                     "Generate OpenAPI documents from Go HTTP source",
		UsageText:                 "endpointelf [global options] command [command options]",
		Description:               "Walks Go source with go/packages and go/types (no AI) and writes an OpenAPI 3 spec for net/http, gorilla/mux, gin, chi, and httprouter routes.",
		DisableSliceFlagSeparator: true,
		Authors: []*cli.Author{
			{Name: "EndpointElf Team", Email: "support@endpointelf.com"},
		},
		Copyright: copyrightNotice(),
		Flags: []cli.Flag{
			flagVerbose,
			flagDebug,
			flagTrace,
		},
		Commands: []*cli.Command{
			{
				Name:      "update",
				Usage:     "Extract HTTP routes and write an OpenAPI or TypeSpec document",
				UsageText: "endpointelf update [options] <source-dir> [source-dir...]",
				ArgsUsage: "<source-dir> [source-dir...]",
				Flags: []cli.Flag{
					flagBaseDoc,
					flagOutput,
					flagOutputFormat,
					flagConfig,
					flagEngine,
					flagOpenAPIVersion,
					flagIncludeRoute,
					flagExcludeRoute,
					flagLicenseKey,
				},
				Action: runUpdate,
			},
		},
		Action: func(ctx *cli.Context) error {
			cli.ShowAppHelp(ctx)
			return cli.Exit("ERROR: No command provided", 1)
		},
		Suggest: true,
		Version: EndpointElf.Version(),
	}
}

const copyrightStartYear = 2024

func copyrightNotice() string {
	year := time.Now().Year()
	if year <= copyrightStartYear {
		return fmt.Sprintf("(c) %d EndpointElf LLC", copyrightStartYear)
	}
	return fmt.Sprintf("(c) %d-%d EndpointElf LLC", copyrightStartYear, year)
}

func runUpdate(ctx *cli.Context) error {
	if ctx.Bool(flagDebug.Name) || ctx.Bool(flagVerbose.Name) {
		debugFlags(ctx)
	}

	logger := setupLogger(ctx.Bool(flagDebug.Name), ctx.Bool(flagTrace.Name), ctx.Bool(flagVerbose.Name))

	configFilepath := endpointelf.FindConfigFilepath(ctx.String(flagConfig.Name))
	flagKey := ctx.String(flagLicenseKey.Name)

	// An explicit --license-key is selected before ambient license sources are
	// resolved, so an expired or malformed env/config key cannot block it.
	var config endpointelf.Config
	var err error
	if flagKey != "" {
		config, err = endpointelf.ConfigFromFileWithoutLicense(configFilepath)
	} else {
		config, err = endpointelf.ConfigFromFile(configFilepath)
	}
	if err != nil {
		return err
	}

	sourceDirs := ctx.Args().Slice()
	if len(sourceDirs) == 0 {
		sourceDirs = []string{"."}
	}

	if v := ctx.String(flagBaseDoc.Name); v != "" {
		config.BaseDocument = v
	}
	if v := ctx.String(flagOutput.Name); v != "" {
		config.OutputPath = v
	}
	if v := ctx.String(flagOutputFormat.Name); v != "" {
		config.OutputFormat = v
	}
	if v := ctx.String(flagEngine.Name); v != "" {
		config.Engine = v
	}
	if v := ctx.String(flagOpenAPIVersion.Name); v != "" {
		config.OpenAPIVersion = v
	}
	if v := ctx.StringSlice(flagIncludeRoute.Name); len(v) > 0 {
		config.IncludeRoutes = v
	}
	if v := ctx.StringSlice(flagExcludeRoute.Name); len(v) > 0 {
		config.ExcludeRoutes = v
	}
	if flagKey != "" {
		lic, licErr := endpointelf.ApplyLicenseKey(config.License, flagKey)
		if licErr != nil {
			return fmt.Errorf("loading license key: %w", licErr)
		}
		config.License = lic
	}

	return update.Run(sourceDirs, update.Options{
		Config: config,
		Debug:  ctx.Bool(flagDebug.Name) || ctx.Bool(flagTrace.Name),
		Trace:  ctx.Bool(flagTrace.Name),
		Logger: logger,
	})
}

func debugFlags(ctx *cli.Context) {
	fmt.Println("CLI flags")
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, flag := range ctx.FlagNames() {
		val := ctx.Value(flag)
		if flag == flagLicenseKey.Name {
			if s, ok := val.(string); ok && s != "" {
				val = "<redacted>"
			}
		}
		fmt.Fprintf(w, "%s\t%v\n", flag, val)
	}
	w.Flush()
	fmt.Println()
}

func setupLogger(debug, trace, verbose bool) syncbuf.Logger {
	opts := &syncbuf.Options{Level: slog.LevelInfo}
	if verbose {
		opts.Level = slog.LevelInfo
	}
	if debug {
		opts.Level = slog.LevelDebug
	}
	if trace {
		opts.Level = syncbuf.LevelTrace
	}
	return syncbuf.New(os.Stdout, opts)
}
