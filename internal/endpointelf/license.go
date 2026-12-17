package endpointelf

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

type licenseFile struct {
	Key string `yaml:"key"`
}

func determineLicense(conf License) (LicenseLevel, error) {
	licenseKey := cmp.Or(
		strings.TrimSpace(os.Getenv("ENDPOINTELF_LICENSE_KEY")),
		conf.Key,
	)
	if licenseKey != "" {
		return checkLicenseKey(licenseKey)
	}

	usr, err := user.Current()
	if err != nil {
		return LicenseFree, fmt.Errorf("getting current user: %w", err)
	}

	var paths []string
	if conf.Filepath != "" {
		paths = append(paths, conf.Filepath)
	}
	if path := strings.TrimSpace(os.Getenv("ENDPOINTELF_LICENSE_FILE")); path != "" {
		paths = append(paths, path)
	}
	paths = append(paths,
		filepath.Join(usr.HomeDir, ".endpointelf", "license.yml"),
		filepath.Join(usr.HomeDir, ".endpointelf", "license.yaml"),
	)
	for _, path := range paths {
		_, err := os.Stat(path)
		if err == nil {
			// TODO(adam): implement license check
			fd, err := os.Open(path)
			if err != nil {
				return LicenseFree, fmt.Errorf("opening %s failed: %w", path, err)
			}
			defer fd.Close()

			var license licenseFile
			err = json.NewDecoder(fd).Decode(&license)
			if err != nil {
				return LicenseFree, fmt.Errorf("reading %s as license: %w", path, err)
			}

			return checkLicenseKey(license.Key)
		}
	}

	return LicenseFree, nil
}

func checkLicenseKey(key string) (LicenseLevel, error) {
	return LicenseEnterprise, nil // TODO(adam):
}
