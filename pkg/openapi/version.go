package openapi

import (
	"fmt"
	"strings"
)

// Canonical OpenAPI versions EndpointElf can emit.
const (
	Version303 = "3.0.3"
	Version311 = "3.1.1"
)

// NormalizeOpenAPIVersion returns the canonical patch version for v.
// Empty or whitespace-only input yields Version303. Aliases "3.0" and "3.1"
// map to Version303 and Version311. Surrounding whitespace is ignored.
func NormalizeOpenAPIVersion(v string) (string, error) {
	v = strings.TrimSpace(v)
	switch v {
	case "", "3.0", Version303:
		return Version303, nil
	case "3.1", Version311:
		return Version311, nil
	default:
		return "", fmt.Errorf("unsupported OpenAPI version %q; supported values are %s and %s (aliases: 3.0, 3.1)", v, Version303, Version311)
	}
}

// ParseOpenAPIVersion canonicalizes v and reports whether a version was specified.
// Empty or whitespace-only input is unspecified and defaults to Version303.
func ParseOpenAPIVersion(v string) (version string, specified bool, err error) {
	if strings.TrimSpace(v) == "" {
		return Version303, false, nil
	}
	version, err = NormalizeOpenAPIVersion(v)
	if err != nil {
		return "", false, err
	}
	return version, true, nil
}

func isOpenAPI31x(v string) bool {
	v = strings.TrimSpace(v)
	if v == "3.1" {
		return true
	}
	return strings.HasPrefix(v, "3.1.")
}

func resolveOpenAPIVersion(explicit string, specified bool, baseOpenAPI string) string {
	if specified {
		return explicit
	}
	if isOpenAPI31x(baseOpenAPI) {
		return Version311
	}
	return Version303
}
