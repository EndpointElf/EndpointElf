package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/internal/license"
	"github.com/stretchr/testify/require"
)

func TestAppHelp(t *testing.T) {
	err := newApp().Run([]string{"endpointelf", "--help"})
	require.NoError(t, err)
}

func TestUpdateHelp(t *testing.T) {
	err := newApp().Run([]string{"endpointelf", "update", "--help"})
	require.NoError(t, err)
}

func TestCopyrightNotice(t *testing.T) {
	year := time.Now().Year()
	want := fmt.Sprintf("(c) 2024-%d EndpointElf LLC", year)
	if year <= copyrightStartYear {
		want = fmt.Sprintf("(c) %d EndpointElf LLC", copyrightStartYear)
	}
	require.Equal(t, want, copyrightNotice())
}

var copyrightYearRangeRe = regexp.MustCompile(`\(c\) 2024-\d+ EndpointElf LLC`)

func normalizeHelpCopyright(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return copyrightYearRangeRe.ReplaceAllString(s, "(c) 2024-YYYY EndpointElf LLC")
}

func TestAppHelp_MatchesInstallDoc(t *testing.T) {
	help := captureStdout(t, func() {
		require.NoError(t, newApp().Run([]string{"endpointelf", "--help"}))
	})
	updateHelp := captureStdout(t, func() {
		require.NoError(t, newApp().Run([]string{"endpointelf", "update", "--help"}))
	})
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "content", "docs", "introduction", "install.md"))
	require.NoError(t, err)
	text := normalizeHelpCopyright(string(doc))
	require.Contains(t, text, normalizeHelpCopyright(strings.TrimSpace(help)), "install.md CLI Reference global --help is stale")
	require.Contains(t, text, normalizeHelpCopyright(strings.TrimSpace(updateHelp)), "install.md CLI Reference update --help is stale")
}

func TestNormalizeHelpCopyright(t *testing.T) {
	a := "COPYRIGHT:\n   (c) 2024-2026 EndpointElf LLC\n"
	b := "COPYRIGHT:\n   (c) 2024-2027 EndpointElf LLC\n"
	require.Equal(t, normalizeHelpCopyright(a), normalizeHelpCopyright(b))
	require.Contains(t, normalizeHelpCopyright(a), "(c) 2024-YYYY EndpointElf LLC")
	require.NotEqual(t, a, normalizeHelpCopyright(b))

	crlf := "COPYRIGHT:\r\n   (c) 2024-2026 EndpointElf LLC\r\n"
	require.Equal(t, normalizeHelpCopyright(a), normalizeHelpCopyright(crlf))
	require.NotContains(t, normalizeHelpCopyright(crlf), "\r")
}

func TestUpdate_StdlibAndGorilla(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "gorilla", "comments")

	err := newApp().Run([]string{"endpointelf", "update", "--output", out, "--engine", "gorilla", src})
	require.NoError(t, err)

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "/comments:")
	require.Contains(t, text, "post:")
	require.Contains(t, text, "CreateComment")
	require.Contains(t, text, "X-User-Id")
}

func TestUpdate_OpenAPIVersionFlag(t *testing.T) {
	isolateLicenseSources(t)
	src := filepath.Join("..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "nullable")

	t.Run("default is 3.0.3", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "openapi: 3.0.3")
		require.Contains(t, text, "nullable: true")
	})

	t.Run("flag 3.1 alias", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--openapi-version", "3.1", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "openapi: 3.1.1")
		require.NotContains(t, text, "nullable:")
	})

	t.Run("flag overrides config", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nopenapiVersion: 3.0.3\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--openapi-version", "3.1.1", "--output", out, src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), "openapi: 3.1.1")
	})

	t.Run("config without flag", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nopenapiVersion: 3.1\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--output", out, src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), "openapi: 3.1.1")
	})

	t.Run("invalid version does not overwrite", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		for _, ver := range []string{"2.0", "3.2.0", "3.1.0", "foo"} {
			err := newApp().Run([]string{"endpointelf", "update", "--openapi-version", ver, "--output", out, "--engine", "stdlib", src})
			require.Error(t, err, ver)
			require.Contains(t, err.Error(), "unsupported OpenAPI version")
			require.Contains(t, err.Error(), "3.0.3")
			require.Contains(t, err.Error(), "3.1.1")
			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			require.Equal(t, "sentinel\n", string(raw), ver)
		}
	})
}

func TestUpdate_OutputFormatFlags(t *testing.T) {
	isolateLicenseSources(t)
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "stdlib", "basic")

	t.Run("format alias typespec", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "api.tsp")
		err := newApp().Run([]string{"endpointelf", "update", "--format", "typespec", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), `import "@typespec/http";`)
	})

	t.Run("output.format typespec", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "api.tsp")
		err := newApp().Run([]string{"endpointelf", "update", "--output.format", "typespec", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), `import "@typespec/http";`)
	})

	t.Run("config outputFormat", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\noutputFormat: typespec\n")
		out := filepath.Join(dir, "from-config.tsp")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--output", out, src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), `import "@typespec/http";`)
	})

	t.Run("tsp extension autodetect", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "generated.tsp")
		err := newApp().Run([]string{"endpointelf", "update", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), `import "@typespec/http";`)
	})

	t.Run("flag overrides config", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\noutputFormat: typespec\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--format", "openapi", "--output", out, src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(string(raw), "openapi:"))
	})

	t.Run("invalid format does not overwrite", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		err := newApp().Run([]string{"endpointelf", "update", "--format", "protobuf", "--output", out, "--engine", "stdlib", src})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported output format")
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Equal(t, "sentinel\n", string(raw))
	})

	t.Run("openapi-version combined with typespec", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "main.tsp")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		err := newApp().Run([]string{"endpointelf", "update", "--format", "typespec", "--openapi-version", "3.1.1", "--output", out, "--engine", "stdlib", src})
		require.Error(t, err)
		require.Contains(t, err.Error(), "--openapi-version applies only to OpenAPI output")
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Equal(t, "sentinel\n", string(raw))
	})

	t.Run("default remains openapi yaml", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--output", out, "--engine", "stdlib", src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(string(raw), "openapi:"))
	})
}

func TestUpdateHelp_OutputFormat(t *testing.T) {
	help := captureStdout(t, func() {
		_ = newApp().Run([]string{"endpointelf", "update", "--help"})
	})
	require.Contains(t, help, "--format")
	require.Contains(t, help, "--output.format")
	require.Contains(t, help, "typespec")
}

func TestUpdateHelp_RouteFilters(t *testing.T) {
	help := captureStdout(t, func() {
		_ = newApp().Run([]string{"endpointelf", "update", "--help"})
	})
	require.Contains(t, help, "--include-route")
	require.Contains(t, help, "--exclude-route")
}

func TestUpdate_RouteFilterFlags(t *testing.T) {
	isolateLicenseSources(t)
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "stdlib", "basic")

	t.Run("include-route flag", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--include-route", "/users/{id}",
			"--output", out, "--engine", "stdlib", src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/users/{id}")
		require.NotContains(t, text, "/home:")
		require.NotContains(t, text, "/contact:")
		require.Contains(t, text, "User:")
		require.NotContains(t, text, "ContactRequest:")
	})

	t.Run("exclude-route flag", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--exclude-route", "POST /contact",
			"--output", out, "--engine", "stdlib", src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/home:")
		require.NotContains(t, text, "/contact:")
	})

	t.Run("flag overrides config", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nincludeRoutes:\n  - /contact\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--config", cfg,
			"--include-route", "/home",
			"--output", out, src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/home:")
		require.NotContains(t, text, "/contact:")
	})

	t.Run("config without flag", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nexcludeRoutes:\n  - /about\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--output", out, src})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/home:")
		require.NotContains(t, text, "/about:")
	})

	t.Run("invalid pattern does not overwrite", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--include-route", "noleadingslash",
			"--output", out, "--engine", "stdlib", src,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "invalid route pattern")
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Equal(t, "sentinel\n", string(raw))
	})

	t.Run("comma in include-route is one pattern", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--include-route", "/reports/a,b",
			"--output", out, "--engine", "stdlib", src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.NotContains(t, text, "/home:")
		require.NotContains(t, text, "/users/{id}")
	})

	t.Run("exclude-route overrides config exclude only", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nincludeRoutes:\n  - /**\nexcludeRoutes:\n  - /about\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--config", cfg,
			"--exclude-route", "/contact",
			"--output", out, src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/about:")
		require.Contains(t, text, "/home:")
		require.Contains(t, text, "/users/{id}")
		require.NotContains(t, text, "/contact:")
	})

	t.Run("include-route overrides config include only", func(t *testing.T) {
		isolateLicenseSources(t)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "engine: stdlib\nincludeRoutes:\n  - /home\nexcludeRoutes:\n  - POST /contact\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{
			"endpointelf", "update",
			"--config", cfg,
			"--include-route", "/**",
			"--output", out, src,
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/home:")
		require.Contains(t, text, "/about:")
		require.Contains(t, text, "/users/{id}")
		require.NotContains(t, text, "/contact:")
	})
}

func TestUpdate_MissingEngine(t *testing.T) {
	isolateLicenseSources(t)
	err := newApp().Run([]string{"endpointelf", "update", "--engine", "echo", "."})
	require.Error(t, err)
}

func isolateLicenseSources(t *testing.T) {
	t.Helper()
	origHome, err := os.UserHomeDir()
	require.NoError(t, err)
	if _, ok := os.LookupEnv("GOPATH"); !ok {
		t.Setenv("GOPATH", filepath.Join(origHome, "go"))
	}
	if _, ok := os.LookupEnv("GOMODCACHE"); !ok {
		t.Setenv("GOMODCACHE", filepath.Join(origHome, "go", "pkg", "mod"))
	}
	if _, ok := os.LookupEnv("GOCACHE"); !ok {
		t.Setenv("GOCACHE", filepath.Join(origHome, ".cache", "go-build"))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDPOINTELF_LICENSE_KEY", "")
	t.Setenv("ENDPOINTELF_LICENSE_FILE", "")
	t.Setenv("ENDPOINTELF_CONFIG", "")
}

func TestUpdate_VerboseRedactsLicenseKey(t *testing.T) {
	isolateLicenseSources(t)
	secret := "eelf1.test-secret-token-do-not-leak.signature"
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "gorilla", "comments")

	stdout := captureStdout(t, func() {
		_ = newApp().Run([]string{
			"endpointelf", "--verbose", "update",
			"--license-key", secret,
			"--output", out,
			"--engine", "gorilla",
			src,
		})
	})
	require.NotContains(t, stdout, secret)
	require.Contains(t, stdout, "<redacted>")
}

func TestUpdate_LicenseKeyFlagOverridesAmbient(t *testing.T) {
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "gorilla", "comments")

	t.Run("overrides expired config key", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, priv := mustLicenseKey(t)
		installPublicKey(t, pub)
		expired := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0, ExpiresAt: time.Now().Add(-time.Hour).Unix()})
		valid := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0})
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "license:\n  key: "+expired+"\nengine: gorilla\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--license-key", valid, "--output", out, "--engine", "gorilla", src})
		require.NoError(t, err)
	})

	t.Run("overrides malformed config key", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, priv := mustLicenseKey(t)
		installPublicKey(t, pub)
		valid := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0})
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "license:\n  key: not-a-valid-token\nengine: gorilla\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--license-key", valid, "--output", out, "--engine", "gorilla", src})
		require.NoError(t, err)
	})

	t.Run("overrides malformed env key", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, priv := mustLicenseKey(t)
		installPublicKey(t, pub)
		valid := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0})
		t.Setenv("ENDPOINTELF_LICENSE_KEY", "not-a-valid-token")
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--license-key", valid, "--output", out, "--engine", "gorilla", src})
		require.NoError(t, err)
	})

	t.Run("overrides expired env key", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, priv := mustLicenseKey(t)
		installPublicKey(t, pub)
		expired := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0, ExpiresAt: time.Now().Add(-time.Hour).Unix()})
		valid := mustSign(t, priv, license.Payload{Plan: "pro", MaxOperations: 0})
		t.Setenv("ENDPOINTELF_LICENSE_KEY", expired)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--license-key", valid, "--output", out, "--engine", "gorilla", src})
		require.NoError(t, err)
	})

	t.Run("invalid flag key is rejected", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, _ := mustLicenseKey(t)
		installPublicKey(t, pub)
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--license-key", "not-a-valid-token", "--output", out, "--engine", "gorilla", src})
		require.Error(t, err)
		require.Contains(t, err.Error(), "loading license key")
	})

	t.Run("invalid config key without flag still errors", func(t *testing.T) {
		isolateLicenseSources(t)
		pub, _ := mustLicenseKey(t)
		installPublicKey(t, pub)
		dir := t.TempDir()
		cfg := writeConfig(t, dir, "license:\n  key: not-a-valid-token\nengine: gorilla\n")
		out := filepath.Join(dir, "openapi.yaml")
		err := newApp().Run([]string{"endpointelf", "update", "--config", cfg, "--output", out, "--engine", "gorilla", src})
		require.Error(t, err)
		require.Contains(t, err.Error(), "loading license key")
	})
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	orig := os.Stdout
	os.Stdout = w
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	fn()
	_ = w.Close()
	os.Stdout = orig
	<-done
	_ = r.Close()
	return buf.String()
}

func writeConfig(t *testing.T, dir, contents string) string {
	t.Helper()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	return path
}

func installPublicKey(t *testing.T, pub ed25519.PublicKey) {
	t.Helper()
	prev := license.DefaultPublicKeyBase64
	license.DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { license.DefaultPublicKeyBase64 = prev })
}

func mustLicenseKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

func mustSign(t *testing.T, priv ed25519.PrivateKey, payload license.Payload) string {
	t.Helper()
	tok, err := license.Sign(payload, priv)
	require.NoError(t, err)
	return tok
}
