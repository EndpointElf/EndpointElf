package endpointelf

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndpointElf/EndpointElf/internal/license"
	"gopkg.in/yaml.v3"
)

type licenseFile struct {
	Key string `yaml:"key"`
}

func determineLicense(conf License) (License, error) {
	licenseKey := cmp.Or(
		strings.TrimSpace(os.Getenv("ENDPOINTELF_LICENSE_KEY")),
		conf.Key,
	)
	if licenseKey != "" {
		return applyLicenseKey(conf, licenseKey)
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return conf, fmt.Errorf("resolving home directory: %w", err)
	}

	var paths []string
	if conf.Filepath != "" {
		paths = append(paths, conf.Filepath)
	}
	if path := strings.TrimSpace(os.Getenv("ENDPOINTELF_LICENSE_FILE")); path != "" {
		paths = append(paths, path)
	}
	paths = append(paths,
		filepath.Join(homeDir, ".endpointelf", "license.yml"),
		filepath.Join(homeDir, ".endpointelf", "license.yaml"),
	)
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		key, err := loadLicenseFile(path)
		if err != nil {
			return conf, err
		}
		return applyLicenseKey(conf, key)
	}

	return applyLicenseKey(conf, "")
}

// ApplyLicenseKey verifies key and returns conf with Status and Level populated.
func ApplyLicenseKey(conf License, key string) (License, error) {
	conf.Key = key
	return applyLicenseKey(conf, key)
}

func applyLicenseKey(conf License, key string) (License, error) {
	status, err := license.Resolve(key, time.Now())
	if err != nil {
		return conf, err
	}
	conf.Status = status
	if status.Licensed {
		conf.Level = LicenseEnterprise
	} else {
		conf.Level = LicenseFree
	}
	return conf, nil
}

func loadLicenseFile(path string) (string, error) {
	fd, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("opening %s failed: %w", path, err)
	}
	defer fd.Close()

	var lf licenseFile
	if err := yaml.NewDecoder(fd).Decode(&lf); err != nil {
		return "", fmt.Errorf("reading %s as license: %w", path, err)
	}
	return lf.Key, nil
}

// MaxOperations returns the OpenAPI operation cap for this license.
// A zero-value or unlicensed License yields license.DefaultFreeMaxOperations.
func (l License) MaxOperations() int {
	return l.Status.MaxOperations()
}
