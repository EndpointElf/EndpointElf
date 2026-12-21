package endpointelf

import (
	"fmt"
	"strings"
)

// Canonical output formats EndpointElf can emit.
const (
	FormatOpenAPI  = "openapi"
	FormatTypeSpec = "typespec"
)

// ParseOutputFormat canonicalizes s and reports whether a format was specified.
// Empty or whitespace-only input is unspecified and defaults to FormatOpenAPI.
// Matching is case-insensitive.
func ParseOutputFormat(s string) (format string, specified bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return FormatOpenAPI, false, nil
	}
	switch strings.ToLower(s) {
	case FormatOpenAPI:
		return FormatOpenAPI, true, nil
	case FormatTypeSpec:
		return FormatTypeSpec, true, nil
	default:
		return "", false, fmt.Errorf("unsupported output format %q; supported values are %s and %s", s, FormatOpenAPI, FormatTypeSpec)
	}
}
