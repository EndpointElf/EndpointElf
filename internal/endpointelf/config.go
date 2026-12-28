package endpointelf

import (
	"cmp"
	"fmt"
	"os"

	"github.com/EndpointElf/EndpointElf/internal/license"
	"gopkg.in/yaml.v3"
)

// Config is the EndpointElf configuration file.
type Config struct {
	BaseDocument string `yaml:"baseDocument"`
	OutputPath   string `yaml:"outputPath"`
	// OutputFormat selects the emitted document format: openapi (default) or typespec.
	OutputFormat string `yaml:"outputFormat"`
	// Engine selects the detector: auto (default), stdlib, gorilla, gin, chi, or httprouter.
	Engine string `yaml:"engine"`
	// OpenAPIVersion selects the emitted OpenAPI spec version: 3.0.3 (default)
	// or 3.1.1. Aliases "3.0" and "3.1" are accepted.
	OpenAPIVersion string `yaml:"openapiVersion"`

	License License `yaml:"license"`

	// ExcludePaths are prefixes or globs relative to the analyzed directory.
	// Matching packages are skipped during extraction.
	ExcludePaths []string `yaml:"excludePaths"`
	// IncludePaths re-includes directories that default skip rules would omit
	// (for example e2e/, examples/, or testutil/).
	IncludePaths []string `yaml:"includePaths"`

	// IncludeRoutes keeps only extracted operations matching at least one
	// pattern. Each pattern is PATH (any method) or "METHOD PATH". Empty
	// means no include filter. Applied before the operation cap.
	IncludeRoutes []string `yaml:"includeRoutes"`
	// ExcludeRoutes drops extracted operations matching any pattern.
	// Exclude wins over IncludeRoutes. Empty means no exclude filter.
	ExcludeRoutes []string `yaml:"excludeRoutes"`

	// Deprecated fields are accepted so older config files still parse.
	AI     yaml.Node `yaml:"ai,omitempty"`
	AST    AST       `yaml:"ast,omitempty"`
	UseAI  *bool     `yaml:"useAI,omitempty"`
	UseAST *bool     `yaml:"useAST,omitempty"`
}

// AST is accepted for backward compatibility. Engine is preferred.
type AST struct {
	Engine string `yaml:"engine"`
}

func FindConfigFilepath(flagConfigPath string) string {
	path := cmp.Or(os.Getenv("ENDPOINTELF_CONFIG"), flagConfigPath)
	if path == "" {
		for _, candidate := range []string{"endpointelf.yaml", "endpointelf.yml"} {
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}
	return path
}

func ConfigFromFile(path string) (Config, error) {
	config, err := ConfigFromFileWithoutLicense(path)
	if err != nil {
		return config, err
	}

	lic, err := determineLicense(config.License)
	if err != nil {
		return config, fmt.Errorf("loading license key: %w", err)
	}
	config.License = lic
	return config, nil
}

// ConfigFromFileWithoutLicense loads YAML from path without resolving or
// verifying ambient license sources (ENDPOINTELF_LICENSE_KEY, license.key,
// license files). License.Key and License.Filepath are the raw file values.
// Call ApplyLicenseKey to install a selected key.
func ConfigFromFileWithoutLicense(path string) (Config, error) {
	var config Config
	if path != "" {
		fd, err := os.Open(path)
		if err != nil {
			return config, fmt.Errorf("opening %s: %w", path, err)
		}
		defer fd.Close()

		if err := yaml.NewDecoder(fd).Decode(&config); err != nil {
			return config, fmt.Errorf("reading %s: %w", path, err)
		}

		if config.Engine == "" && config.AST.Engine != "" {
			config.Engine = config.AST.Engine
		}
	}
	return config, nil
}

type License struct {
	Key      string `yaml:"key"`
	Filepath string `yaml:"filepath"`

	Level  LicenseLevel   `yaml:"-"`
	Status license.Status `yaml:"-"`
}

type LicenseLevel string

const (
	LicenseFree       LicenseLevel = "free"
	LicenseEnterprise LicenseLevel = "enterprise"
)
