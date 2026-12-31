package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSignResolveRoundTrip(t *testing.T) {
	pub, priv := mustKey(t)
	now := time.Unix(1_700_000_000, 0).UTC()

	tok, err := Sign(Payload{
		Subject:       "cust_1",
		Plan:          "pro",
		MaxOperations: 0,
		IssuedAt:      now.Unix(),
		ExpiresAt:     now.Add(24 * time.Hour).Unix(),
	}, priv)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(tok, "eelf1."))
	parts := strings.Split(tok, ".")
	require.Len(t, parts, 3)

	st, err := ResolveWithPublicKey(tok, pub, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, "pro", st.Plan)
	require.Equal(t, "cust_1", st.Subject)
	require.Equal(t, 0, st.MaxOperations())
	require.Equal(t, now.Add(24*time.Hour).Unix(), st.ExpiresAt.Unix())
}

func TestResolve_UnlimitedAndCustomLimit(t *testing.T) {
	pub, priv := mustKey(t)
	now := time.Unix(1_700_000_000, 0).UTC()

	unlimited, err := Sign(Payload{Plan: "enterprise", MaxOperations: 0}, priv)
	require.NoError(t, err)
	st, err := ResolveWithPublicKey(unlimited, pub, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, 0, st.MaxOperations())
	require.Equal(t, "enterprise", st.Plan)

	custom, err := Sign(Payload{Plan: "team", MaxOperations: 25, Subject: "acme"}, priv)
	require.NoError(t, err)
	st, err = ResolveWithPublicKey(custom, pub, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, 25, st.MaxOperations())
	require.Equal(t, "team", st.Plan)
	require.Equal(t, "acme", st.Subject)
}

func TestResolve_Expired(t *testing.T) {
	pub, priv := mustKey(t)
	now := time.Unix(2_000, 0).UTC()
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0, ExpiresAt: 1_000}, priv)
	require.NoError(t, err)

	_, err = ResolveWithPublicKey(tok, pub, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "expired")

	st, err := ResolveWithPublicKey(tok, pub, time.Unix(999, 0).UTC())
	require.NoError(t, err)
	require.True(t, st.Licensed)
}

func TestResolve_TamperedPayload(t *testing.T) {
	pub, priv := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)

	parts := strings.Split(tok, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	tampered := strings.Replace(string(raw), "pro", "ent", 1)
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(tampered))
	bad := strings.Join(parts, ".")

	_, err = ResolveWithPublicKey(bad, pub, time.Unix(1, 0))
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")
}

func TestResolve_BadSignature(t *testing.T) {
	pub, priv := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)

	parts := strings.Split(tok, ".")
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	sig[0] ^= 0xff
	parts[2] = base64.RawURLEncoding.EncodeToString(sig)

	_, err = ResolveWithPublicKey(strings.Join(parts, "."), pub, time.Unix(1, 0))
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")
}

func TestResolve_WrongPublicKey(t *testing.T) {
	_, priv := mustKey(t)
	other, _ := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)

	_, err = ResolveWithPublicKey(tok, other, time.Unix(1, 0))
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")
}

func TestResolve_Malformed(t *testing.T) {
	pub, priv := mustKey(t)
	now := time.Unix(1, 0)

	cases := []struct {
		name string
		key  string
		want string
	}{
		{name: "plain text", key: "not-a-token", want: "malformed"},
		{name: "wrong version", key: "eelf2.abc.def", want: "version"},
		{name: "invalid payload b64", key: "eelf1.!!!.abcd", want: "payload encoding"},
		{name: "too many parts", key: "eelf1.a.b.c", want: "malformed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveWithPublicKey(tc.key, pub, now)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}

	payloadB64 := base64.RawURLEncoding.EncodeToString([]byte("not-json"))
	msg := "eelf1." + payloadB64
	sig := ed25519.Sign(priv, []byte(msg))
	tok := msg + "." + base64.RawURLEncoding.EncodeToString(sig)
	_, err := ResolveWithPublicKey(tok, pub, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "JSON")
}

func TestResolve_NegativeMaxOperations(t *testing.T) {
	pub, priv := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: -1}, priv)
	require.NoError(t, err)

	_, err = ResolveWithPublicKey(tok, pub, time.Unix(1, 0))
	require.Error(t, err)
	require.Contains(t, err.Error(), "max_operations")
}

func TestResolve_EmptyKey(t *testing.T) {
	st, err := Resolve("", time.Now())
	require.NoError(t, err)
	require.False(t, st.Licensed)
	require.Equal(t, DefaultFreeMaxOperations, st.MaxOperations())
	require.Equal(t, 5, st.MaxOperations())

	st, err = Resolve("   \n\t", time.Now())
	require.NoError(t, err)
	require.False(t, st.Licensed)
	require.Equal(t, DefaultFreeMaxOperations, st.MaxOperations())
}

func TestResolve_UnconfiguredPublicKey(t *testing.T) {
	prev := DefaultPublicKeyBase64
	DefaultPublicKeyBase64 = ""
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })

	_, err := Resolve("eelf1.abc.def", time.Now())
	require.Error(t, err)
	require.Contains(t, err.Error(), "public key")

	_, err = ResolveWithPublicKey("eelf1.abc.def", nil, time.Now())
	require.Error(t, err)
	require.Contains(t, err.Error(), "public key")
}

func TestResolve_DefaultPublicKeyEncodings(t *testing.T) {
	pub, priv := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)
	now := time.Unix(1, 0)
	prev := DefaultPublicKeyBase64
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })

	for _, encoded := range []string{
		base64.StdEncoding.EncodeToString(pub),
		base64.RawStdEncoding.EncodeToString(pub),
		base64.URLEncoding.EncodeToString(pub),
		base64.RawURLEncoding.EncodeToString(pub),
	} {
		DefaultPublicKeyBase64 = encoded
		st, err := Resolve(tok, now)
		require.NoError(t, err, "encoding %q", encoded)
		require.True(t, st.Licensed)
	}
}

func TestKeyID(t *testing.T) {
	pub, _ := mustKey(t)
	id := KeyID(pub)
	require.Len(t, id, 16)
	_, err := hex.DecodeString(id)
	require.NoError(t, err)
	require.Equal(t, strings.ToLower(id), id)
	require.Equal(t, id, KeyID(pub))

	sum := sha256.Sum256(pub)
	require.Equal(t, hex.EncodeToString(sum[:8]), id)

	other, _ := mustKey(t)
	require.NotEqual(t, KeyID(pub), KeyID(other))
	require.Empty(t, KeyID(nil))
	require.Empty(t, KeyID(ed25519.PublicKey{}))
}

func TestResolve_MultiPublicKey(t *testing.T) {
	pub1, priv1 := mustKey(t)
	pub2, priv2 := mustKey(t)
	_, privUnknown := mustKey(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	withDefaultKeys(t, pub1, pub2)

	tok1, err := Sign(Payload{Plan: "pro", MaxOperations: 0, Subject: "key1"}, priv1)
	require.NoError(t, err)
	st, err := Resolve(tok1, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, "key1", st.Subject)

	tok2, err := Sign(Payload{Plan: "team", MaxOperations: 25, Subject: "key2"}, priv2)
	require.NoError(t, err)
	st, err = Resolve(tok2, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, "key2", st.Subject)
	require.Equal(t, 25, st.MaxOperations())

	unknown, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, privUnknown)
	require.NoError(t, err)
	_, err = Resolve(unknown, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")

	parts := strings.Split(tok1, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	tampered := strings.Replace(string(raw), "pro", "ent", 1)
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(tampered))
	_, err = Resolve(strings.Join(parts, "."), now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")

	expired, err := Sign(Payload{Plan: "pro", MaxOperations: 0, ExpiresAt: now.Add(-time.Hour).Unix()}, priv1)
	require.NoError(t, err)
	_, err = Resolve(expired, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "expired")
}

func TestResolve_LegacySinglePublicKey(t *testing.T) {
	pub, priv := mustKey(t)
	now := time.Unix(1, 0)
	prev := DefaultPublicKeyBase64
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })
	DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub)

	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0, Subject: "legacy"}, priv)
	require.NoError(t, err)
	st, err := Resolve(tok, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, "legacy", st.Subject)

	_, otherPriv := mustKey(t)
	other, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, otherPriv)
	require.NoError(t, err)
	_, err = Resolve(other, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")
}

func TestResolve_KeyID(t *testing.T) {
	pub1, priv1 := mustKey(t)
	pub2, priv2 := mustKey(t)
	now := time.Unix(1, 0)
	withDefaultKeys(t, pub1, pub2)

	matched, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: KeyID(pub1), Subject: "kid1"}, priv1)
	require.NoError(t, err)
	st, err := Resolve(matched, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
	require.Equal(t, "kid1", st.Subject)

	mismatched, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: KeyID(pub2)}, priv1)
	require.NoError(t, err)
	_, err = Resolve(mismatched, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")

	unknown, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: "not-a-configured-key"}, priv1)
	require.NoError(t, err)
	_, err = Resolve(unknown, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown license key id")

	_, err = ResolveWithPublicKey(mismatched, pub1, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown license key id")

	// key2 signed a token that names key1; do not fall back to key2.
	noFallback, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: KeyID(pub1)}, priv2)
	require.NoError(t, err)
	_, err = Resolve(noFallback, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "signature")

	// A non-empty kid, including surrounding whitespace, must not fall back.
	paddedKid, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: KeyID(pub1) + " "}, priv1)
	require.NoError(t, err)
	_, err = Resolve(paddedKid, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown license key id")

	spaceKid, err := Sign(Payload{Plan: "pro", MaxOperations: 0, KeyID: " "}, priv1)
	require.NoError(t, err)
	_, err = Resolve(spaceKid, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown license key id")
}

func TestResolve_InvalidConfiguredPublicKeys(t *testing.T) {
	pub, priv := mustKey(t)
	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv)
	require.NoError(t, err)
	now := time.Unix(1, 0)
	prev := DefaultPublicKeyBase64
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })

	encoded := base64.StdEncoding.EncodeToString(pub)
	for _, cfg := range []string{
		encoded + ",not-a-key",
		encoded + ",",
		"," + encoded,
		",,,",
		",",
	} {
		DefaultPublicKeyBase64 = cfg
		_, err := Resolve(tok, now)
		require.Error(t, err, "config %q", cfg)
		require.Contains(t, err.Error(), "public key", "config %q", cfg)
	}

	DefaultPublicKeyBase64 = "   "
	_, err = Resolve(tok, now)
	require.Error(t, err)
	require.Contains(t, err.Error(), "no verifying public key is configured")
}

func TestResolve_CommaListTrimsEntries(t *testing.T) {
	pub1, priv1 := mustKey(t)
	pub2, priv2 := mustKey(t)
	now := time.Unix(1, 0)
	prev := DefaultPublicKeyBase64
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })
	DefaultPublicKeyBase64 = base64.StdEncoding.EncodeToString(pub1) + ", " + base64.StdEncoding.EncodeToString(pub2)

	tok, err := Sign(Payload{Plan: "pro", MaxOperations: 0}, priv2)
	require.NoError(t, err)
	st, err := Resolve(tok, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)

	tok, err = Sign(Payload{Plan: "pro", MaxOperations: 0}, priv1)
	require.NoError(t, err)
	st, err = Resolve(tok, now)
	require.NoError(t, err)
	require.True(t, st.Licensed)
}

func TestCheckReleasePublicKeys(t *testing.T) {
	pub1, _ := mustKey(t)
	pub2, _ := mustKey(t)
	k1 := base64.StdEncoding.EncodeToString(pub1)
	k2 := base64.StdEncoding.EncodeToString(pub2)

	require.NoError(t, CheckReleasePublicKeys(k1))
	require.NoError(t, CheckReleasePublicKeys(k1+","+k2))

	for _, encoded := range []string{
		base64.StdEncoding.EncodeToString(pub1),
		base64.RawStdEncoding.EncodeToString(pub1),
		base64.URLEncoding.EncodeToString(pub1),
		base64.RawURLEncoding.EncodeToString(pub1),
	} {
		require.NoError(t, CheckReleasePublicKeys(encoded), "encoding %q", encoded)
	}
	require.NoError(t, CheckReleasePublicKeys(
		base64.StdEncoding.EncodeToString(pub1)+","+base64.RawURLEncoding.EncodeToString(pub2),
	))

	for _, tc := range []struct {
		name string
		val  string
	}{
		{name: "empty", val: ""},
		{name: "whitespace", val: "   "},
		{name: "tab", val: "\t"},
		{name: "trailing comma", val: k1 + ","},
		{name: "leading comma", val: "," + k1},
		{name: "double comma", val: k1 + ",," + k2},
		{name: "invalid entry", val: k1 + ",not-a-key"},
		{name: "space between keys", val: k1 + " " + k2},
		{name: "comma and space", val: k1 + ", " + k2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckReleasePublicKeys(tc.val)
			require.Error(t, err)
			require.NotContains(t, err.Error(), k1)
			require.NotContains(t, err.Error(), k2)
			if tc.val != "" && strings.TrimSpace(tc.val) != "" && !strings.Contains(tc.val, ",") {
				require.NotContains(t, err.Error(), tc.val)
			}
		})
	}
}

func TestRequireLicensePublicKeyMake(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not available")
	}
	root := findRepoRoot(t)
	pub1, _ := mustKey(t)
	pub2, _ := mustKey(t)
	k1 := base64.StdEncoding.EncodeToString(pub1)
	k2 := base64.StdEncoding.EncodeToString(pub2)

	pass := []struct {
		name string
		val  string
	}{
		{name: "valid single key", val: k1},
		{name: "valid two-key list", val: k1 + "," + k2},
		{name: "url encoding", val: base64.RawURLEncoding.EncodeToString(pub1)},
	}
	for _, tc := range pass {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runRequireLicensePublicKey(t, root, tc.val, false)
			require.NoError(t, err, "output: %s", out)
			assertNoKeyLeak(t, out, k1, k2, tc.val)
		})
	}

	fail := []struct {
		name  string
		val   string
		unset bool
	}{
		{name: "empty", val: ""},
		{name: "unset", unset: true},
		{name: "whitespace", val: "   "},
		{name: "trailing comma", val: k1 + ","},
		{name: "double comma", val: k1 + ",," + k2},
		{name: "invalid entry", val: k1 + ",not-a-key"},
		{name: "space between keys", val: k1 + " " + k2},
		{name: "comma and space", val: k1 + ", " + k2},
	}
	for _, tc := range fail {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runRequireLicensePublicKey(t, root, tc.val, tc.unset)
			require.Error(t, err, "output: %s", out)
			require.Contains(t, out, "ENDPOINTELF_LICENSE_PUBLIC_KEY")
			assertNoKeyLeak(t, out, k1, k2, tc.val)
		})
	}
}

func TestSign_InvalidPrivateKey(t *testing.T) {
	_, err := Sign(Payload{}, ed25519.PrivateKey(nil))
	require.Error(t, err)
}

func TestStatus_ZeroValue(t *testing.T) {
	var st Status
	require.False(t, st.Licensed)
	require.Equal(t, DefaultFreeMaxOperations, st.MaxOperations())
}

func mustKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

func withDefaultKeys(t *testing.T, pubs ...ed25519.PublicKey) {
	t.Helper()
	parts := make([]string, len(pubs))
	for i, pub := range pubs {
		parts[i] = base64.StdEncoding.EncodeToString(pub)
	}
	prev := DefaultPublicKeyBase64
	DefaultPublicKeyBase64 = strings.Join(parts, ",")
	t.Cleanup(func() { DefaultPublicKeyBase64 = prev })
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "makefile")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("makefile not found")
		}
		dir = parent
	}
}

func runRequireLicensePublicKey(t *testing.T, root, key string, unset bool) (string, error) {
	t.Helper()
	cmd := exec.Command("make", "require-license-public-key")
	cmd.Dir = root
	cmd.Env = envWithoutLicensePublicKey()
	if !unset {
		cmd.Env = append(cmd.Env, "ENDPOINTELF_LICENSE_PUBLIC_KEY="+key)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func envWithoutLicensePublicKey() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(e, "ENDPOINTELF_LICENSE_PUBLIC_KEY=") {
			continue
		}
		out = append(out, e)
	}
	return out
}

func assertNoKeyLeak(t *testing.T, output string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if secret == "" || strings.TrimSpace(secret) == "" {
			continue
		}
		require.NotContains(t, output, secret)
	}
}
