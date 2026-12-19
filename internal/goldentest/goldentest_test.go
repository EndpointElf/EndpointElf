package goldentest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnifiedDiff_ShowsChangedLine(t *testing.T) {
	diff := UnifiedDiff("openapi.golden.yaml", []byte("a\nb\nc\n"), []byte("a\nB\nc\n"))
	if !strings.Contains(diff, "-b") || !strings.Contains(diff, "+B") {
		t.Fatalf("expected changed line in diff, got:\n%s", diff)
	}
	if !strings.Contains(diff, "--- openapi.golden.yaml") {
		t.Fatalf("expected golden path in diff header, got:\n%s", diff)
	}
}

func TestCompare_Match(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.golden.yaml")
	if err := os.WriteFile(path, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	Compare(t, path, []byte("ok\n"))
}

func TestCompare_IgnoresCRLF(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.golden.yaml")
	if err := os.WriteFile(path, []byte("openapi: 3.0.3\r\ninfo:\r\n  title: basic\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	Compare(t, path, []byte("openapi: 3.0.3\ninfo:\n  title: basic\n"))
}
