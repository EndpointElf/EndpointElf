// Package goldentest compares generated artifacts against checked-in golden files.
//
// Tests that import this package accept -update:
//
//	go test ./... -update
//
// Without -update, a mismatch fails with a unified diff. With -update, the
// golden file is rewritten from the current output.
package goldentest

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files from current test output")

// Updating reports whether -update was passed to the test binary.
func Updating() bool {
	return update != nil && *update
}

// Compare fails t when got does not match the golden file at path.
// When -update is set, path is rewritten with got instead.
func Compare(t *testing.T, path string, got []byte) {
	t.Helper()

	got = normalizeNewlines(got)

	if Updating() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating golden dir for %s: %v", path, err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec
			t.Fatalf("writing golden %s: %v", path, err)
		}
		t.Logf("updated %s", path)
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Fatalf("missing golden file %s (re-run with -update to create it)", path)
		}
		t.Fatalf("reading golden %s: %v", path, err)
	}
	want = normalizeNewlines(want)
	if string(want) == string(got) {
		return
	}
	t.Fatalf("golden file mismatch: %s\nre-run with -update to accept the new output\n\n%s", path, UnifiedDiff(path, want, got))
}

// normalizeNewlines converts CRLF and CR line endings to LF so golden files
// checked out on Windows still match generated output.
func normalizeNewlines(b []byte) []byte {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return []byte(s)
}

// UnifiedDiff returns a unified diff of want versus got.
func UnifiedDiff(path string, want, got []byte) string {
	a := splitLines(string(want))
	b := splitLines(string(got))
	ops := lcsDiff(a, b)

	var bld strings.Builder
	fmt.Fprintf(&bld, "--- %s\n", path)
	fmt.Fprintf(&bld, "+++ generated\n")

	i := 0
	for i < len(ops) {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start := i
		for start > 0 && ops[start-1].kind == ' ' && i-start < 3 {
			start--
		}
		end := i
		ctx := 0
		for end < len(ops) {
			if ops[end].kind == ' ' {
				ctx++
				if ctx > 3 {
					break
				}
			} else {
				ctx = 0
			}
			end++
		}
		if ctx > 3 {
			end -= ctx - 3
		}

		oldStart, newStart := 1, 1
		oldCount, newCount := 0, 0
		for _, op := range ops[:start] {
			switch op.kind {
			case ' ':
				oldStart++
				newStart++
			case '-':
				oldStart++
			case '+':
				newStart++
			}
		}
		for _, op := range ops[start:end] {
			switch op.kind {
			case ' ':
				oldCount++
				newCount++
			case '-':
				oldCount++
			case '+':
				newCount++
			}
		}
		fmt.Fprintf(&bld, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range ops[start:end] {
			bld.WriteByte(op.kind)
			bld.WriteString(op.line)
			bld.WriteByte('\n')
		}
		i = end
	}
	return bld.String()
}

type diffOp struct {
	kind byte
	line string
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func lcsDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var ops []diffOp
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, diffOp{kind: ' ', line: a[i]})
			i++
			j++
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, diffOp{kind: '-', line: a[i]})
			i++
			continue
		}
		ops = append(ops, diffOp{kind: '+', line: b[j]})
		j++
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{kind: '-', line: a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{kind: '+', line: b[j]})
	}
	return ops
}
