package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/internal/endpointelf"
	"github.com/EndpointElf/EndpointElf/internal/license"
	"github.com/EndpointElf/EndpointElf/internal/syncbuf"
	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/EndpointElf/EndpointElf/pkg/typespec"
	"github.com/stretchr/testify/require"
)

func TestRun_Stdlib(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "/home:")
	require.Contains(t, text, "/contact:")
	require.Contains(t, text, "/users/{id}")
	require.Contains(t, text, "operationId:")
}

func TestRun_IncludeExcludeRoutes(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")

	t.Run("include routes", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{
				OutputPath:    out,
				Engine:        "stdlib",
				IncludeRoutes: []string{"/users/{id}"},
			},
			Logger: syncbuf.NewTestLogger(),
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "/users/{id}")
		require.NotContains(t, text, "/home:")
		require.NotContains(t, text, "/contact:")
		require.NotContains(t, text, "ContactRequest:")
		require.Contains(t, text, "User:")
	})

	t.Run("invalid pattern does not write", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{
				OutputPath:    out,
				Engine:        "stdlib",
				IncludeRoutes: []string{"noleadingslash"},
			},
			Logger: syncbuf.NewTestLogger(),
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "invalid route pattern")
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Equal(t, "sentinel\n", string(raw))
	})

	t.Run("existing output operations are filtered", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
			Logger: syncbuf.NewTestLogger(),
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		patched := strings.Replace(string(raw), "operationId: getUsersId", "summary: Kept summary\n      operationId: getUsersId", 1)
		require.NotEqual(t, string(raw), patched)
		require.NoError(t, os.WriteFile(out, []byte(patched), 0o644))

		err = Run([]string{src}, Options{
			Config: endpointelf.Config{
				OutputPath:    out,
				Engine:        "stdlib",
				ExcludeRoutes: []string{"/contact", "DELETE /users/{id}"},
			},
			Logger: syncbuf.NewTestLogger(),
		})
		require.NoError(t, err)
		raw, err = os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.NotContains(t, text, "/contact:")
		require.NotContains(t, text, "deleteUsersId")
		require.Contains(t, text, "/users/{id}")
		require.Contains(t, text, "Kept summary")
		require.Contains(t, text, "/home:")
		require.NotContains(t, text, "ContactRequest:")
	})

	t.Run("typespec uses filtered operations", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "main.tsp")
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{
				OutputPath:    out,
				OutputFormat:  "typespec",
				Engine:        "stdlib",
				IncludeRoutes: []string{"GET /users/{id}"},
			},
			Logger: syncbuf.NewTestLogger(),
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "getUsersId")
		require.Contains(t, text, `@route("/users")`)
		require.NotContains(t, text, "postContact")
		require.NotContains(t, text, "getHome")
		require.NotContains(t, text, "deleteUsersId")
	})
}

func TestRun_GorillaAndMerge(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "api.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "gorilla", "multifile")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "gorilla"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	// Hand-edit the generated document.
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	edited := strings.Replace(string(raw), "title: ", "title: Signup API\n  description: Kept by merge\n  x: \n  title: ", 1)
	// More reliably, rewrite info via a second run after patching title.
	patched := strings.Replace(string(raw), "version: 1.0.0", "version: 1.0.0\n  description: Kept by merge", 1)
	// Change title
	patched = replaceTitle(patched, "Signup API")
	require.NoError(t, os.WriteFile(out, []byte(patched), 0o644))

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "gorilla"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	raw, err = os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "Signup API")
	require.Contains(t, text, "Kept by merge")
	require.Contains(t, text, "/signup:")
	require.Contains(t, text, "/posts:")
	_ = edited
}

func TestRun_OpenAPIVersion(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "nullable")

	t.Run("alias 3.0", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{OutputPath: out, Engine: "stdlib", OpenAPIVersion: "  3.0  "},
			Logger: syncbuf.NewTestLogger(),
		})
		require.NoError(t, err)
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), "openapi: 3.0.3")
		require.Contains(t, string(raw), "nullable: true")
	})

	t.Run("invalid does not write", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "openapi.yaml")
		require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
		err := Run([]string{src}, Options{
			Config: endpointelf.Config{OutputPath: out, Engine: "stdlib", OpenAPIVersion: "3.1.0"},
			Logger: syncbuf.NewTestLogger(),
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported OpenAPI version")
		raw, err := os.ReadFile(out)
		require.NoError(t, err)
		require.Equal(t, "sentinel\n", string(raw))
	})
}

func TestRun_NoDirs(t *testing.T) {
	err := Run(nil, Options{})
	require.Error(t, err)
}

func TestRun_UnresolvedPathWarning(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "unresolved")

	var stderr bytes.Buffer
	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
		Stderr: &stderr,
	})
	require.NoError(t, err)
	notice := stderr.String()
	require.Contains(t, notice, "warning: could not resolve route path at")
	require.Contains(t, notice, "path.Join")
}

func TestRun_FreeTierCapsOperations(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "basic")

	var stderr bytes.Buffer
	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
		Stderr: &stderr,
	})
	require.NoError(t, err)

	doc, err := openapi.OpenDocument(out)
	require.NoError(t, err)
	require.Equal(t, 5, countOpenAPIRoutes(doc))
	require.Nil(t, doc.Paths.Find("/items/{id}").Delete, "6th operation must be dropped under the free-tier cap")

	notice := stderr.String()
	require.Contains(t, notice, "Generated 5 of")
	require.Contains(t, notice, "detected operations (free tier limit)")
	require.Contains(t, notice, "Set ENDPOINTELF_LICENSE_KEY to unlock all")
}

func TestRun_LicensedFiniteLimitMessage(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	prev := license.DefaultPublicKeyBase64
	license.DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { license.DefaultPublicKeyBase64 = prev })

	tok, err := license.Sign(license.Payload{Plan: "team", MaxOperations: 5}, priv)
	require.NoError(t, err)
	lic, err := endpointelf.ApplyLicenseKey(endpointelf.License{}, tok)
	require.NoError(t, err)
	require.True(t, lic.Status.Licensed)
	require.Equal(t, 5, lic.MaxOperations())

	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "basic")

	var stderr bytes.Buffer
	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib", License: lic},
		Logger: syncbuf.NewTestLogger(),
		Stderr: &stderr,
	})
	require.NoError(t, err)

	doc, err := openapi.OpenDocument(out)
	require.NoError(t, err)
	require.Equal(t, 5, countOpenAPIRoutes(doc))

	notice := stderr.String()
	require.Contains(t, notice, "Generated 5 of")
	require.Contains(t, notice, "license operation limit 5")
	require.NotContains(t, notice, "free tier limit")
	require.NotContains(t, notice, "ENDPOINTELF_LICENSE_KEY")
}

func TestRun_TruncatedRetainedBaseNotice(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "basic")
	unlimited, err := openapi.GenerateWithOptions([]string{src}, openapi.GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	require.Greater(t, unlimited.TotalOperations, 5)

	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, openapi.WriteDocument(unlimited.Document, out))

	var stderr bytes.Buffer
	var logBuf bytes.Buffer
	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.New(&logBuf, &syncbuf.Options{Level: syncbuf.LevelTrace}),
		Stderr: &stderr,
	})
	require.NoError(t, err)

	doc, err := openapi.OpenDocument(out)
	require.NoError(t, err)
	require.Equal(t, countOpenAPIRoutes(unlimited.Document), countOpenAPIRoutes(doc))
	require.Greater(t, countOpenAPIRoutes(doc), 5)

	notice := stderr.String()
	require.Contains(t, notice, "free tier limit")
	require.Contains(t, notice, "kept without being refreshed")
	require.Contains(t, logBuf.String(), "wrote "+strconv.Itoa(countOpenAPIRoutes(doc))+" operation(s)")
}

func TestRun_UnlockedLicenseKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	prev := license.DefaultPublicKeyBase64
	license.DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { license.DefaultPublicKeyBase64 = prev })

	tok, err := license.Sign(license.Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)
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
	t.Setenv("ENDPOINTELF_LICENSE_FILE", "")
	t.Setenv("ENDPOINTELF_LICENSE_KEY", tok)

	cfg, err := endpointelf.ConfigFromFile("")
	require.NoError(t, err)
	require.True(t, cfg.License.Status.Licensed)
	require.Equal(t, 0, cfg.License.MaxOperations())

	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "openapi", "testdata", "e2e", "stdlib", "basic")

	var stderr bytes.Buffer
	cfg.OutputPath = out
	cfg.Engine = "stdlib"
	err = Run([]string{src}, Options{
		Config: cfg,
		Logger: syncbuf.NewTestLogger(),
		Stderr: &stderr,
	})
	require.NoError(t, err)

	doc, err := openapi.OpenDocument(out)
	require.NoError(t, err)
	require.Greater(t, countOpenAPIRoutes(doc), 5)
	require.NotNil(t, doc.Paths.Find("/items/{id}").Delete)
	require.NotContains(t, stderr.String(), "free tier limit")
}

func TestRun_TypeSpecFormat(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "main.tsp")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, `import "@typespec/http";`)
	require.Contains(t, text, "using TypeSpec.Http;")
	require.Contains(t, text, "namespace")
	require.NotContains(t, text, "openapi:")
}

func TestRun_TypeSpecDefaultPath(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic"))
	require.NoError(t, err)
	dir := t.TempDir()
	t.Chdir(dir)

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile("main.tsp")
	require.NoError(t, err)
	require.Contains(t, string(raw), `import "@typespec/http";`)
	_, err = os.Stat("openapi.yaml")
	require.Error(t, err)
}

func TestRun_TypeSpecExtensionAutodetect(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "api.tsp")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `import "@typespec/http";`)
}

func TestRun_InvalidFormatDoesNotWrite(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "json", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported output format")
	require.Contains(t, err.Error(), "openapi")
	require.Contains(t, err.Error(), "typespec")
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, "sentinel\n", string(raw))
}

func TestRun_OpenAPIVersionWithTypeSpecError(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "main.tsp")
	require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{
			OutputPath:     out,
			OutputFormat:   "typespec",
			OpenAPIVersion: "3.1.1",
			Engine:         "stdlib",
		},
		Logger: syncbuf.NewTestLogger(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "--openapi-version applies only to OpenAPI output")
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, "sentinel\n", string(raw))
}

func TestRun_TypeSpecSkipsExistingTspBase(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "main.tsp")
	require.NoError(t, os.WriteFile(out, []byte("not openapi\n"), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `import "@typespec/http";`)
}

func TestRun_DefaultOpenAPIPathUnchanged(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic"))
	require.NoError(t, err)
	dir := t.TempDir()
	t.Chdir(dir)

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile("openapi.yaml")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(raw), "openapi:"))
	_, err = os.Stat("main.tsp")
	require.Error(t, err)
}

func TestRun_TypeSpecLogsWrite(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "main.tsp")
	var logBuf bytes.Buffer
	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.New(&logBuf, &syncbuf.Options{Level: syncbuf.LevelTrace}),
	})
	require.NoError(t, err)
	logText := logBuf.String()
	require.Contains(t, logText, strconv.Quote("wrote 5 operation(s) to "+out))
	require.NotContains(t, logText, "omitted")
	_, err = os.Stat(out)
	require.NoError(t, err)
}

func TestRun_TypeSpecLogsOmittedOperations(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	prev := license.DefaultPublicKeyBase64
	license.DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { license.DefaultPublicKeyBase64 = prev })

	tok, err := license.Sign(license.Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)
	lic, err := endpointelf.ApplyLicenseKey(endpointelf.License{}, tok)
	require.NoError(t, err)

	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "chi", "basic")
	res, err := openapi.GenerateWithOptions([]string{src}, openapi.GenerateOptions{
		Extract: extract.Options{Engine: "chi"},
	})
	require.NoError(t, err)
	_, stats, err := typespec.MarshalWithStats(res.Document)
	require.NoError(t, err)
	require.Greater(t, stats.OmittedOperations, 0)
	require.Greater(t, stats.EmittedOperations, 0)

	dir := t.TempDir()
	out := filepath.Join(dir, "main.tsp")
	var logBuf bytes.Buffer
	err = Run([]string{src}, Options{
		Config: endpointelf.Config{
			OutputPath:   out,
			OutputFormat: "typespec",
			Engine:       "chi",
			License:      lic,
		},
		Logger: syncbuf.New(&logBuf, &syncbuf.Options{Level: syncbuf.LevelTrace}),
	})
	require.NoError(t, err)
	logText := logBuf.String()
	require.Contains(t, logText, strconv.Quote("wrote "+strconv.Itoa(stats.EmittedOperations)+" operation(s) to "+out))
	require.Contains(t, logText, strconv.Quote("omitted "+strconv.Itoa(stats.OmittedOperations)+" operation(s) that cannot be represented in TypeSpec"))
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), "no verb decorator for TRACE")
	require.NotEqual(t, res.DocumentOperations, stats.EmittedOperations)
}

func TestRun_OpenAPIFormatPreservesExistingAtTspPath(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "api.tsp")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "openapi", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(raw), "openapi:"))
	patched := strings.Replace(string(raw), "version: 1.0.0", "version: 1.0.0\n  description: Kept by merge at tsp path", 1)
	patched = replaceTitle(patched, "Hand Edited API")
	require.NoError(t, os.WriteFile(out, []byte(patched), 0o644))

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "openapi", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err = os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi:")
	require.Contains(t, text, "Hand Edited API")
	require.Contains(t, text, "Kept by merge at tsp path")
}

func TestRun_TypeSpecToNonTspPathTwice(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "api.yaml")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `import "@typespec/http";`)

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "typespec", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err = os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `import "@typespec/http";`)
	require.NotContains(t, string(raw), "openapi:")
}

func TestRun_TypeSpecWithExplicitOpenAPIBase(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	out := filepath.Join(dir, "main.tsp")
	require.NoError(t, os.WriteFile(base, []byte(`openapi: 3.0.3
info:
  title: Base API
  version: 9.9.9
  description: Explicit base description
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: ok
`), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{
			OutputPath:   out,
			OutputFormat: "typespec",
			BaseDocument: base,
			Engine:       "stdlib",
		},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, `import "@typespec/http";`)
	require.Contains(t, text, `@doc("Explicit base description")`)
	require.Contains(t, text, `@route("/legacy")`)
	require.Contains(t, text, "op getLegacy")
}

func TestImplicitOpenAPIBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	require.Equal(t, "", implicitOpenAPIBase(filepath.Join(dir, "missing.yaml")))

	sub := filepath.Join(dir, "subdir")
	require.NoError(t, os.Mkdir(sub, 0o755))
	require.Equal(t, "", implicitOpenAPIBase(sub))

	tsp := filepath.Join(dir, "main.tsp")
	require.NoError(t, os.WriteFile(tsp, []byte("import \"@typespec/http\";\nnamespace X;\n"), 0o644))
	require.Equal(t, "", implicitOpenAPIBase(tsp))

	openapiAtTsp := filepath.Join(dir, "spec.tsp")
	require.NoError(t, os.WriteFile(openapiAtTsp, []byte("openapi: 3.0.3\ninfo:\n  title: API\n  version: 1.0.0\n"), 0o644))
	require.Equal(t, openapiAtTsp, implicitOpenAPIBase(openapiAtTsp))

	yaml := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(yaml, []byte("openapi: 3.0.3\ninfo:\n  title: API\n  version: 1.0.0\n"), 0o644))
	require.Equal(t, yaml, implicitOpenAPIBase(yaml))

	swaggerYAML := filepath.Join(dir, "swagger.yaml")
	require.NoError(t, os.WriteFile(swaggerYAML, []byte("swagger: 2.0\ninfo:\n  title: API\n  version: 1.0.0\n"), 0o644))
	require.Equal(t, swaggerYAML, implicitOpenAPIBase(swaggerYAML))

	swaggerJSON := filepath.Join(dir, "swagger.json")
	require.NoError(t, os.WriteFile(swaggerJSON, []byte(`{"swagger":"2.0","info":{"title":"API","version":"1.0.0"}}`), 0o644))
	require.Equal(t, swaggerJSON, implicitOpenAPIBase(swaggerJSON))
}

func TestRun_Swagger20BaseRejected(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	const swaggerErr = "base document is Swagger 2.0; convert it to OpenAPI 3 first (for example with swagger2openapi)"

	cases := []struct {
		name     string
		base     string
		json     bool
		implicit bool
	}{
		{name: "explicit yaml quoted", base: "swagger: \"2.0\"\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{name: "explicit yaml unquoted", base: "swagger: 2.0\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{name: "explicit json", base: `{"swagger":"2.0","info":{"title":"API","version":"1.0.0"},"paths":{}}`, json: true},
		{name: "implicit yaml", base: "swagger: \"2.0\"\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n", implicit: true},
		{name: "implicit json", base: `{"swagger":"2.0","info":{"title":"API","version":"1.0.0"},"paths":{}}`, json: true, implicit: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ext := ".yaml"
			if tc.json {
				ext = ".json"
			}
			out := filepath.Join(dir, "openapi"+ext)
			sentinel := []byte("sentinel-unchanged\n")
			require.NoError(t, os.WriteFile(out, sentinel, 0o644))

			cfg := endpointelf.Config{OutputPath: out, Engine: "stdlib"}
			if tc.implicit {
				require.NoError(t, os.WriteFile(out, []byte(tc.base), 0o644))
			} else {
				base := filepath.Join(dir, "base"+ext)
				require.NoError(t, os.WriteFile(base, []byte(tc.base), 0o644))
				cfg.BaseDocument = base
			}

			err := Run([]string{src}, Options{
				Config: cfg,
				Logger: syncbuf.NewTestLogger(),
			})
			require.Error(t, err)
			require.Contains(t, err.Error(), swaggerErr)

			want := sentinel
			if tc.implicit {
				want = []byte(tc.base)
			}
			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			require.Equal(t, string(want), string(raw))
		})
	}
}

func TestImplicitOpenAPIBase_UnreadableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permission bits are not enforced the same way on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(path, []byte("openapi: 3.0.3\n"), 0o644))
	require.NoError(t, os.Chmod(path, 0))
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("process can read mode-0 files")
	}
	require.Equal(t, path, implicitOpenAPIBase(path))
}

func TestLooksLikeTypeSpecSource(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"import typespec", "import \"@typespec/http\";\nnamespace X;\n", true},
		{"using after comment", "\n// comment\nusing TypeSpec.Http;\n", true},
		{"block comment then import", "/*\n * Copyright\n */\nimport \"@typespec/http\";\n", true},
		{"inline block then import", "/* Copyright */ import \"@typespec/http\";\n", true},
		{"stacked blocks then using", "/* a */ /* b */\nusing TypeSpec.Http;\n", true},
		{"namespace only", "namespace Demo;\n", true},
		{"model only", "model Pet {\n  name: string;\n}\n", true},
		{"interface", "interface Routes {\n  op ping(): void;\n}\n", true},
		{"alias", "alias Id = string;\n", true},
		{"enum", "enum Kind { A, B }\n", true},
		{"scalar", "scalar uuid extends string;\n", true},
		{"op", "op ping(): void;\n", true},
		{"union", "union Status { A, B }\n", true},
		{"service decorator", "@service(#{ title: \"API\" })\nnamespace X;\n", true},
		{"route decorator", "@route(\"/pets\")\ninterface Pets {}\n", true},
		{"doc decorator", "@doc(\"hi\")\nmodel Pet {}\n", true},
		{"filename directive", "// @filename: main.tsp\nmodel Pet {}\n", true},
		{"filename directive only", "// @filename: main.tsp\n", true},
		{"comment then model", "// copyright\n\nmodel Pet {\n  name: string;\n}\n", true},
		{"block comment then namespace", "/* header */\nnamespace X;\n", true},
		{"BOM namespace", "\ufeffnamespace X;\n", true},
		{"suppress then model", "#suppress \"foo\"\nmodel Pet {}\n", true},
		{"many suppress then model", strings.Repeat("#suppress \"deprecated\"\n", 9) + "model Pet {}\n", true},
		{"const", "const Limit = 10;\n", true},
		{"extern", "extern dec tag(target: unknown);\n", true},
		{"openapi yaml", "openapi: 3.0.3\ninfo:\n  title: API\n", false},
		{"swagger yaml", "swagger: \"2.0\"\ninfo:\n  title: API\n", false},
		{"info first", "info:\n  title: API\npaths: {}\n", false},
		{"paths first", "paths: {}\nopenapi: 3.0.3\n", false},
		{"tags first using in block scalar", tagsFirstOpenAPIYAML, false},
		{"json object", "{\n  \"openapi\": \"3.0.3\",\n  \"info\": {\"title\": \"API\", \"version\": \"1.0.0\"}\n}\n", false},
		{"json compact", `{"openapi":"3.0.3","info":{"title":"API"}}`, false},
		{"comment then openapi", "/*\n * Copyright\n */\nopenapi: 3.0.3\n", false},
		{"yaml doc start then openapi", "---\nopenapi: 3.0.3\ninfo:\n  title: API\n", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, looksLikeTypeSpecSource([]byte(tc.in)), tc.in)
		})
	}
}

func TestImplicitOpenAPIBase_MultilineTypeSpecHeader(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tsp := filepath.Join(dir, "api.tsp")
	require.NoError(t, os.WriteFile(tsp, []byte("/*\n * Copyright\n */\nimport \"@typespec/http\";\nnamespace X;\n"), 0o644))
	require.Equal(t, "", implicitOpenAPIBase(tsp))

	openapiAtTsp := filepath.Join(dir, "spec.tsp")
	require.NoError(t, os.WriteFile(openapiAtTsp, []byte("/* not typespec */\nopenapi: 3.0.3\ninfo:\n  title: API\n  version: 1.0.0\n"), 0o644))
	require.Equal(t, openapiAtTsp, implicitOpenAPIBase(openapiAtTsp))
}

func TestImplicitOpenAPIBase_HeaderlessTypeSpec(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tsp := filepath.Join(dir, "api.tsp")
	require.NoError(t, os.WriteFile(tsp, []byte("namespace Demo;\nmodel Pet {\n  name: string;\n}\n"), 0o644))
	require.Equal(t, "", implicitOpenAPIBase(tsp))
}

func TestImplicitOpenAPIBase_JSONAtTspPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "api.tsp")
	require.NoError(t, os.WriteFile(path, []byte(`{"openapi":"3.0.3","info":{"title":"API","version":"1.0.0"},"paths":{}}`), 0o644))
	require.Equal(t, path, implicitOpenAPIBase(path))
}

func TestImplicitOpenAPIBase_TagsFirstUsingInBlockScalar(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(path, []byte(tagsFirstOpenAPIYAML), 0o644))
	require.Equal(t, path, implicitOpenAPIBase(path))
}

func TestImplicitOpenAPIBase_ManySuppressDirectives(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tsp := filepath.Join(dir, "api.tsp")
	src := strings.Repeat("#suppress \"deprecated\"\n", 9) + "model Pet {}\n"
	require.NoError(t, os.WriteFile(tsp, []byte(src), 0o644))
	require.Equal(t, "", implicitOpenAPIBase(tsp))
}

const tagsFirstOpenAPIYAML = `tags:
  - name: pets
    description: |
      using this API
openapi: 3.0.3
info: {title: API, version: 1.0.0}
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: ok
`

func TestRun_OpenAPIFormatPreservesTagsFirstBaseOnlyRoute(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(out, []byte(tagsFirstOpenAPIYAML), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "openapi", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi:")
	require.Contains(t, text, "/legacy:")
	require.Contains(t, text, "getLegacy")
	require.Contains(t, text, "/home:")
}

func TestRun_OpenAPIFormatSkipsHeaderlessTypeSpecAtTspPath(t *testing.T) {
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")
	dir := t.TempDir()
	out := filepath.Join(dir, "api.tsp")
	require.NoError(t, os.WriteFile(out, []byte("namespace Demo;\nmodel Pet {\n  name: string;\n}\n"), 0o644))

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, OutputFormat: "openapi", Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.True(t, strings.HasPrefix(text, "openapi:"))
	require.NotContains(t, text, "namespace Demo")
	require.Contains(t, text, "/home:")
}

func replaceTitle(yamlText, title string) string {
	lines := strings.Split(yamlText, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "title:") && i < 8 {
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			lines[i] = indent + "title: " + title
			break
		}
	}
	return strings.Join(lines, "\n")
}
