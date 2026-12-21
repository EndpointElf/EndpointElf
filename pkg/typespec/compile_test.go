package typespec

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func compileTSP(t *testing.T, src []byte) {
	t.Helper()
	tsp, env, modules, ok := tspToolchain()
	if !ok {
		t.Skip("tsp compiler not available")
	}
	dir := t.TempDir()
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Skipf("linking @typespec modules: %v", err)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tsp"), src, 0o644))
	cmd := exec.Command(tsp, "compile", "main.tsp", "--pretty", "false")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "tsp compile failed:\n%s", out)
	require.NotContains(t, string(out), " - error ", "tsp compile reported errors:\n%s", out)
}

func tspToolchain() (tsp string, env []string, modules string, ok bool) {
	tsp = os.Getenv("TSP_BIN")
	if tsp == "" {
		found, err := exec.LookPath("tsp")
		if err != nil {
			return "", nil, "", false
		}
		tsp = found
	}
	if _, err := os.Stat(tsp); err != nil {
		return "", nil, "", false
	}

	modules = os.Getenv("TSP_NODE_MODULES")
	if modules == "" {
		modules = inferNodeModules(tsp)
	}
	if modules == "" {
		return "", nil, "", false
	}
	if _, err := os.Stat(filepath.Join(modules, "@typespec", "http")); err != nil {
		return "", nil, "", false
	}

	node, err := exec.LookPath("node")
	if err != nil {
		return "", nil, "", false
	}
	// @typespec/compiler 1.19 needs Node 22+ (fs/promises.glob).
	if err := exec.Command(node, "-e", "process.exit(Number(process.versions.node.split('.')[0])>=22?0:1)").Run(); err != nil {
		return "", nil, "", false
	}
	return tsp, os.Environ(), modules, true
}

func inferNodeModules(tsp string) string {
	resolved, err := filepath.EvalSymlinks(tsp)
	if err != nil {
		resolved = tsp
	}
	dir := filepath.Dir(resolved)
	if filepath.Base(dir) != ".bin" {
		return ""
	}
	candidate := filepath.Dir(dir)
	if _, err := os.Stat(filepath.Join(candidate, "@typespec", "http")); err != nil {
		return ""
	}
	return candidate
}
