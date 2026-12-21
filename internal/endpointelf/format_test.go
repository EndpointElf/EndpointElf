package endpointelf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseOutputFormat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in        string
		want      string
		specified bool
		wantErr   bool
	}{
		{"", FormatOpenAPI, false, false},
		{"  ", FormatOpenAPI, false, false},
		{"openapi", FormatOpenAPI, true, false},
		{" OpenAPI ", FormatOpenAPI, true, false},
		{"typespec", FormatTypeSpec, true, false},
		{" TypeSpec ", FormatTypeSpec, true, false},
		{"TYPESPEC", FormatTypeSpec, true, false},
		{"foo", "", false, true},
		{"json", "", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got, specified, err := ParseOutputFormat(tc.in)
			if tc.wantErr {
				require.Error(t, err)
				require.Contains(t, err.Error(), "unsupported output format")
				require.Contains(t, err.Error(), FormatOpenAPI)
				require.Contains(t, err.Error(), FormatTypeSpec)
				require.False(t, specified)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.specified, specified)
		})
	}
}

func TestConfigFromFile_OutputFormat(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
outputPath: main.tsp
outputFormat: typespec
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, "main.tsp", cfg.OutputPath)
	require.Equal(t, "typespec", cfg.OutputFormat)
}
