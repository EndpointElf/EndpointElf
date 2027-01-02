package extract_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 131: when an outer-loop revisit suppresses a nested inner-loop
// revisit, the conservative loop summary must not union assignments from
// terminating branches into the loop-exit environment. Handler b is assigned
// only on a branch that returns a; the constructor's final return is always a.
// The control returns h on that branch so both handlers are live.
const issue131Src = `package main

import "net/http"

func a(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/a" {
		w.WriteHeader(http.StatusOK)
	}
}

func b(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/b" {
		w.WriteHeader(http.StatusCreated)
	}
}

func ctrlA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ctrl-a" {
		w.WriteHeader(http.StatusOK)
	}
}

func ctrlB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ctrl-b" {
		w.WriteHeader(http.StatusCreated)
	}
}

func makeOnlyA(flag bool) http.Handler {
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(b)
				return http.HandlerFunc(a)
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}

func makeBoth(flag bool) http.Handler {
	h := http.HandlerFunc(ctrlA)
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(ctrlB)
				return h
			}
			h = http.HandlerFunc(ctrlA)
		}
	}
	return h
}

func main() {
	go http.ListenAndServe(":8081", makeBoth(false))
	http.ListenAndServe(":8080", makeOnlyA(false))
}
`

func TestExtract_Issue131SuppressedInnerLoopTerminatingAssign(t *testing.T) {
	spec := extractStdlibSrc(t, issue131Src)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /a")
	require.True(t, hasStatus(got["GET /a"], http.StatusOK))
	require.NotContains(t, got, "GET /b", "h = b on a returning inner-loop branch must not reach return h")

	require.Contains(t, got, "GET /ctrl-a")
	require.Contains(t, got, "GET /ctrl-b", "returning h after h = b must keep both handlers")
	require.True(t, hasStatus(got["GET /ctrl-a"], http.StatusOK))
	require.True(t, hasStatus(got["GET /ctrl-b"], http.StatusCreated))
}

const issue131AB = `package main

import "net/http"

func a(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/a" {
		w.WriteHeader(http.StatusOK)
	}
}

func b(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/b" {
		w.WriteHeader(http.StatusCreated)
	}
}
`

func issue131Listen(ctor string) string {
	return issue131AB + ctor + `
func main() {
	http.ListenAndServe(":8080", makeHandler())
}
`
}

func requireIssue131OnlyA(t *testing.T, spec *extract.Spec, msg string) {
	t.Helper()
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /a")
	require.True(t, hasStatus(got["GET /a"], http.StatusOK))
	require.NotContains(t, got, "GET /b", msg)
}

func requireIssue131Both(t *testing.T, spec *extract.Spec, msg string) {
	t.Helper()
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /a", msg)
	require.Contains(t, got, "GET /b", msg)
	require.True(t, hasStatus(got["GET /a"], http.StatusOK))
	require.True(t, hasStatus(got["GET /b"], http.StatusCreated))
}

func TestExtract_Issue131LoopCarriedReturn(t *testing.T) {
	spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	x := h
	y := h
	z := h
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 10; j = j + 1 {
			if j == 8 {
				return h
			}
			h = x
			x = y
			y = z
			z = http.HandlerFunc(b)
		}
	}
	return http.HandlerFunc(a)
}
`))
	requireIssue131Both(t, spec, "loop-carried h = x = y = z = b must reach return h")
}

func issue131TenSiblingLoops() string {
	var siblings strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&siblings, `
			dummy = v
			for s%d := 0; s%d < 2; s%d = s%d + 1 {
				dummy = http.HandlerFunc(a)
			}
`, i, i, i, i)
	}
	return siblings.String()
}

func TestExtract_Issue131SiblingLoopExtraPassBudget(t *testing.T) {
	t.Run("loop_carried_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 1 {
					return h
				}
				h = v
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131Both(t, spec, "after earlier sibling loops exhaust extra passes, return h must still see loop-carried b")
	})

	t.Run("terminating_assign_stays_off_exit", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 1 {
					h = v
					return http.HandlerFunc(a)
				}
				h = http.HandlerFunc(a)
			}
		}
	}
	return h
}
`, issue131TenSiblingLoops())))
		requireIssue131OnlyA(t, spec, "budget fallback must not leak terminating h = b into return h")
	})

	t.Run("local_assign_before_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 1 {
					h = http.HandlerFunc(a)
					return h
				}
				h = v
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131OnlyA(t, spec, "budget fallback must apply h = a before return h, not mark continuing h = b")
	})
}

func TestExtract_Issue131SiblingLoopBudgetFallbackTargets(t *testing.T) {
	t.Run("goto_done_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 8 && i == 1 && j == 1 {
					goto Done
				}
				h = v
				continue
			Done:
				return h
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131Both(t, spec, "budget fallback must resume at goto Done and mark return h with loop-carried b")
	})

	t.Run("labeled_switch_break_then_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 1 {
					S:
					switch {
					default:
						break S
					}
					return h
				}
				h = v
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131Both(t, spec, "budget fallback must resume after labeled switch break and mark return h")
	})

	t.Run("nested_for_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				for q := 0; q < 1; q = q + 1 {
					if k == 8 && i == 1 && j == 1 {
						return h
					}
				}
				h = v
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131Both(t, spec, "budget fallback must carry loop-carried b into return h inside a nested for")
	})

	t.Run("nested_range_return", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				for range []int{0} {
					if k == 1 {
						return h
					}
				}
				h = v
			}
		}
	}
	return http.HandlerFunc(a)
}
`, issue131TenSiblingLoops())))
		requireIssue131Both(t, spec, "budget fallback must carry loop-carried b into return h inside a nested range")
	})

	t.Run("goto_terminating_assign_stays_off_exit", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				if k == 1 {
					h = v
					goto Done
				}
				h = http.HandlerFunc(a)
				continue
			Done:
				return http.HandlerFunc(a)
			}
		}
	}
	return h
}
`, issue131TenSiblingLoops())))
		requireIssue131OnlyA(t, spec, "budget fallback goto must not leak terminating h = b into return h")
	})

	t.Run("nested_for_terminating_assign_stays_off_exit", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(fmt.Sprintf(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	dummy := v
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
%s
			for k := 0; k < 10; k = k + 1 {
				for q := 0; q < 1; q = q + 1 {
					if k == 1 {
						h = v
						return http.HandlerFunc(a)
					}
				}
				h = http.HandlerFunc(a)
			}
		}
	}
	return h
}
`, issue131TenSiblingLoops())))
		requireIssue131OnlyA(t, spec, "budget fallback nested for must not leak terminating h = b into return h")
	})
}

func TestExtract_Issue131LabeledContinueNextPass(t *testing.T) {
	t.Run("same_loop", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
	inner:
		for k := 0; k < 10; k = k + 1 {
			if k == 1 {
				return h
			}
			if k == 0 {
				h = v
				continue inner
			}
		}
	}
	return http.HandlerFunc(a)
}
`))
		requireIssue131Both(t, spec, "labeled continue must feed h = v into the next iteration return h")
	})

	t.Run("nested_loop", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
	inner:
		for k := 0; k < 10; k = k + 1 {
			if k == 1 {
				return h
			}
			for j := 0; j < 2; j = j + 1 {
				if k == 0 {
					h = v
					continue inner
				}
			}
		}
	}
	return http.HandlerFunc(a)
}
`))
		requireIssue131Both(t, spec, "labeled continue from a deeper nested loop must reach the next inner iteration")
	})

	t.Run("all_return_except_labeled_continue", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	v := http.HandlerFunc(b)
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
	inner:
		for k := 0; k < 10; k = k + 1 {
			if k == 1 {
				return http.HandlerFunc(a)
			}
			h = v
			continue inner
		}
	}
	return h
}
`))
		requireIssue131Both(t, spec, "labeled continue on an all-return summarized loop must keep h = b at loop exit")
	})
}

func TestExtract_Issue131LabeledBreakContinueGoto(t *testing.T) {
	t.Run("labeled_break", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	v0 := http.HandlerFunc(b)
Outer:
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 10; j = j + 1 {
			for k := 0; j == 8 && k < 1; k = k + 1 {
				if j == 8 {
					h = v0
					break Outer
				}
				return http.HandlerFunc(a)
			}
		}
	}
	return h
}
`))
		requireIssue131Both(t, spec, "labeled break must keep h = b at the Outer target")
	})

	t.Run("labeled_continue", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
Outer:
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(b)
				continue Outer
			}
			return http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131Both(t, spec, "labeled continue must keep h = b at the Outer target")
	})

	t.Run("goto", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(b)
				goto Done
			}
			return http.HandlerFunc(a)
		}
	}
Done:
	return h
}
`))
		requireIssue131Both(t, spec, "goto must keep h = b at the Done target")
	})
}

func TestExtract_Issue131NestedForPost(t *testing.T) {
	spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	v0 := http.HandlerFunc(a)
	v1 := v0
	v2 := v0
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			for k := 0; k < 10; v0 = v1 {
				v1 = v2
				v2 = http.HandlerFunc(b)
			}
			return v0
		}
	}
	return http.HandlerFunc(a)
}
`))
	requireIssue131Both(t, spec, "nested for post v0 = v1 must carry b into return v0")
}

func TestExtract_Issue131SwitchSelectSummary(t *testing.T) {
	t.Run("switch_terminating_assign", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch {
			case flag:
				h = http.HandlerFunc(b)
				return http.HandlerFunc(a)
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131OnlyA(t, spec, "switch terminating h = b must not reach return h")
	})

	t.Run("switch_return_h", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch {
			case flag:
				h = http.HandlerFunc(b)
				return h
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131Both(t, spec, "switch return h after h = b must keep both handlers")
	})

	t.Run("switch_break_then_reassign", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch {
			case flag:
				h = http.HandlerFunc(b)
				break
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131OnlyA(t, spec, "unlabeled switch break must leave the switch so later h = a overwrites b")
	})

	t.Run("switch_break_keeps_b", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch {
			case flag:
				h = http.HandlerFunc(b)
				break
			}
		}
	}
	return h
}
`))
		requireIssue131Both(t, spec, "unlabeled switch break must still let h = b reach loop exit")
	})

	t.Run("switch_fallthrough", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	n := 1
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch n {
			case 1:
				h = http.HandlerFunc(b)
				fallthrough
			case 2:
				return h
			}
		}
	}
	return http.HandlerFunc(a)
}
`))
		requireIssue131Both(t, spec, "switch fallthrough must carry h = b into return h")
	})

	t.Run("typeswitch_terminating_assign", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	var v any = flag
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			switch v.(type) {
			case bool:
				h = http.HandlerFunc(b)
				return http.HandlerFunc(a)
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131OnlyA(t, spec, "type-switch terminating h = b must not reach return h")
	})

	t.Run("select_terminating_assign", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	var flag bool
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			select {
			default:
				if flag {
					h = http.HandlerFunc(b)
					return http.HandlerFunc(a)
				}
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131OnlyA(t, spec, "select terminating h = b must not reach return h")
	})

	t.Run("select_break_then_reassign", func(t *testing.T) {
		spec := extractStdlibSrc(t, issue131Listen(`
func makeHandler() http.Handler {
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			select {
			default:
				h = http.HandlerFunc(b)
				break
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}
`))
		requireIssue131OnlyA(t, spec, "unlabeled select break must leave the select so later h = a overwrites b")
	})
}

func TestExtract_Issue131DeeplyNestedLoopSummary(t *testing.T) {
	const depth = 8
	src := issue131DeepNestedSrc(depth)
	start := time.Now()
	spec := extractStdlibSrc(t, src)
	elapsed := time.Since(start)
	require.Less(t, elapsed, 5*time.Second, "8 nested loop summaries took %s", elapsed)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /a")
	require.Contains(t, got, "GET /b")
}

func issue131DeepNestedSrc(depth int) string {
	var b strings.Builder
	b.WriteString(issue131AB)
	b.WriteString("func makeHandler() http.Handler {\n")
	b.WriteString("	h := http.HandlerFunc(a)\n")
	b.WriteString("	for i := 0; i < 2; i = i + 1 {\n")
	for d := 0; d < depth; d++ {
		pad := strings.Repeat("\t", d+2)
		fmt.Fprintf(&b, "%sfor i%d := 0; i%d < 2; i%d = i%d + 1 {\n", pad, d, d, d, d)
	}
	inner := strings.Repeat("\t", depth+2)
	fmt.Fprintf(&b, "%sh = http.HandlerFunc(a)\n", inner)
	fmt.Fprintf(&b, "%sh = http.HandlerFunc(b)\n", inner)
	for d := depth - 1; d >= 0; d-- {
		b.WriteString(strings.Repeat("\t", d+2) + "}\n")
	}
	b.WriteString("	}\n	return h\n}\n")
	b.WriteString("func main() {\n	http.ListenAndServe(\":8080\", makeHandler())\n}\n")
	return b.String()
}
