package endpointelf

import (
	"cmp"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config is the EndpointElf configuration file.
type Config struct {
	BaseDocument string `yaml:"baseDocument"`
	OutputPath   string `yaml:"outputPath"`
	OutputFormat string `yaml:"outputFormat"`
	// Engine selects the detector: auto (default), stdlib, gorilla, or gin.
	Engine string `yaml:"engine"`

	License License `yaml:"license"`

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
	var config Config
	if path == "" {
		return config, nil
	}

	fd, err := os.Open(path)
	if err != nil {
		return config, fmt.Errorf("opening %s: %w", path, err)
	}
	defer fd.Close()

	dec := yaml.NewDecoder(fd)
	if err := dec.Decode(&config); err != nil {
		return config, fmt.Errorf("reading %s: %w", path, err)
	}

	if config.Engine == "" && config.AST.Engine != "" {
		config.Engine = config.AST.Engine
	}

	config.License.Level, err = determineLicense(config.License)
	if err != nil {
		return config, fmt.Errorf("loading license key: %w", err)
	}
	return config, nil
}

type License struct {
	Key      string `yaml:"key"`
	Filepath string `yaml:"filepath"`

	Level LicenseLevel `yaml:"-"`
}

type LicenseLevel string

const (
	LicenseFree       LicenseLevel = "free"
	LicenseEnterprise LicenseLevel = "enterprise"
)
