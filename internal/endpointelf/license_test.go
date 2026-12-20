package endpointelf

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/internal/license"
	"github.com/stretchr/testify/require"
)

func TestLicense_MaxOperationsZeroValue(t *testing.T) {
	var l License
	require.Equal(t, license.DefaultFreeMaxOperations, l.MaxOperations())
	require.Equal(t, LicenseLevel(""), l.Level)
}

func TestConfigFromFile_LicenseEnv(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{Plan: "pro", MaxOperations: 0, Subject: "env-user"}, priv)
	require.NoError(t, err)
	t.Setenv("ENDPOINTELF_LICENSE_KEY", tok)

	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.Equal(t, LicenseEnterprise, cfg.License.Level)
	require.True(t, cfg.License.Status.Licensed)
	require.Equal(t, "pro", cfg.License.Status.Plan)
	require.Equal(t, "env-user", cfg.License.Status.Subject)
	require.Equal(t, 0, cfg.License.MaxOperations())
}

func TestConfigFromFile_LicenseYAMLFile(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{Plan: "team", MaxOperations: 25}, priv)
	require.NoError(t, err)

	dir := t.TempDir()
	path := filepath.Join(dir, "license.yml")
	require.NoError(t, os.WriteFile(path, []byte("key: "+tok+"\n"), 0o644))
	t.Setenv("ENDPOINTELF_LICENSE_FILE", path)

	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.Equal(t, LicenseEnterprise, cfg.License.Level)
	require.True(t, cfg.License.Status.Licensed)
	require.Equal(t, "team", cfg.License.Status.Plan)
	require.Equal(t, 25, cfg.License.MaxOperations())
}

func TestConfigFromFile_LicenseYAMLJSONShape(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{Plan: "enterprise", MaxOperations: 0}, priv)
	require.NoError(t, err)

	dir := t.TempDir()
	path := filepath.Join(dir, "license.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`{"key":"`+tok+`"}`+"\n"), 0o644))
	t.Setenv("ENDPOINTELF_LICENSE_FILE", path)

	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.True(t, cfg.License.Status.Licensed)
	require.Equal(t, 0, cfg.License.MaxOperations())
}

func TestConfigFromFile_EmptyPathResolvesEnv(t *testing.T) {
	isolateLicenseSources(t)
	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.Equal(t, LicenseFree, cfg.License.Level)
	require.False(t, cfg.License.Status.Licensed)
	require.Equal(t, license.DefaultFreeMaxOperations, cfg.License.MaxOperations())
}

func TestConfigFromFile_InvalidLicenseKey(t *testing.T) {
	isolateLicenseSources(t)
	pub, _ := mustLicenseKey(t)
	installPublicKey(t, pub)

	t.Setenv("ENDPOINTELF_LICENSE_KEY", "not-a-valid-token")
	_, err := ConfigFromFile("")
	require.Error(t, err)
	require.Contains(t, err.Error(), "loading license key")
}

func TestConfigFromFile_InvalidKeyNoPublicKey(t *testing.T) {
	isolateLicenseSources(t)
	prev := license.DefaultPublicKeyBase64
	license.DefaultPublicKeyBase64 = ""
	t.Cleanup(func() { license.DefaultPublicKeyBase64 = prev })

	t.Setenv("ENDPOINTELF_LICENSE_KEY", "eelf1.abc.def")
	_, err := ConfigFromFile("")
	require.Error(t, err)
	require.Contains(t, err.Error(), "public key")
}

func TestConfigFromFileWithoutLicense_SkipsInvalidAmbientKey(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte("license:\n  key: not-a-valid-token\nengine: gorilla\n"), 0o644))
	t.Setenv("ENDPOINTELF_LICENSE_KEY", "also-not-a-valid-token")

	cfg, err := ConfigFromFileWithoutLicense(path)
	require.NoError(t, err)
	require.Equal(t, "not-a-valid-token", cfg.License.Key)
	require.False(t, cfg.License.Status.Licensed)
	require.Equal(t, "gorilla", cfg.Engine)

	_, err = ConfigFromFile(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "loading license key")
}

func TestApplyLicenseKey(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{Plan: "pro", MaxOperations: 40}, priv)
	require.NoError(t, err)

	lic, err := ApplyLicenseKey(License{}, tok)
	require.NoError(t, err)
	require.Equal(t, tok, lic.Key)
	require.Equal(t, LicenseEnterprise, lic.Level)
	require.Equal(t, 40, lic.MaxOperations())
}

func TestDetermineLicense_HomeYAML(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".endpointelf"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".endpointelf", "license.yml"), []byte("key: "+tok+"\n"), 0o644))

	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.True(t, cfg.License.Status.Licensed)
}

func isolateLicenseSources(t *testing.T) {
	t.Helper()
	origHome, err := os.UserHomeDir()
	require.NoError(t, err)
	// Preserve Go caches: GOPATH defaults to $HOME/go, so changing HOME
	// would otherwise make go/packages write into the temp dir.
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

func TestDetermineLicense_NoHomeDir(t *testing.T) {
	isolateLicenseSources(t)
	prev := userHomeDir
	userHomeDir = func() (string, error) {
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { userHomeDir = prev })

	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.Equal(t, LicenseFree, cfg.License.Level)
	require.Equal(t, license.DefaultFreeMaxOperations, cfg.License.MaxOperations())

	dir := t.TempDir()
	path := filepath.Join(dir, "license.yml")
	require.NoError(t, os.WriteFile(path, []byte("key: not-a-token\n"), 0o644))
	t.Setenv("ENDPOINTELF_LICENSE_FILE", path)
	_, err = ConfigFromFile("")
	require.Error(t, err, "ENDPOINTELF_LICENSE_FILE must still be checked when home lookup fails")
}

func TestLicenseExpiredFile(t *testing.T) {
	isolateLicenseSources(t)
	pub, priv := mustLicenseKey(t)
	installPublicKey(t, pub)

	tok, err := license.Sign(license.Payload{
		Plan:          "pro",
		MaxOperations: 0,
		ExpiresAt:     time.Now().Add(-time.Hour).Unix(),
	}, priv)
	require.NoError(t, err)
	t.Setenv("ENDPOINTELF_LICENSE_KEY", tok)

	_, err = ConfigFromFile("")
	require.Error(t, err)
	require.Contains(t, err.Error(), "expired")
}
