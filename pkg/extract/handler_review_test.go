package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestInspectVisitKey_SkipAdoptReturns(t *testing.T) {
	t.Parallel()
	pkg := &packages.Package{PkgPath: "example.com/p"}
	body := &ast.BlockStmt{}
	h := resolvedHandler{pkg: pkg, name: "wrap", body: body}
	without := inspectVisitKey(h, nil, methodKnow{}, "GET")
	h.skipAdoptReturns = true
	withSkip := inspectVisitKey(h, nil, methodKnow{}, "GET")
	require.NotEqual(t, without, withSkip, "skipAdoptReturns must be part of the visit key")
	require.Contains(t, without, "example.com/p")
	require.Contains(t, without, "wrap")
	require.Contains(t, without, "\x00f:GET")
	require.Contains(t, withSkip, "example.com/p")
	require.Contains(t, withSkip, "wrap")
	require.Contains(t, withSkip, "\x00f:GET")
	h.skipAdoptReturns = false
	require.Equal(t, without, inspectVisitKey(h, nil, methodKnow{}, "GET"))
}

func TestJoinHeadersUnionAndFill(t *testing.T) {
	t.Parallel()
	a := []Header{{Name: "Location", Description: "/a", Schema: &Schema{Type: "string"}}}
	b := []Header{{Name: "X-Trace", Description: "t", Schema: &Schema{Type: "string"}}}
	got := joinHeaders(a, b)
	require.Len(t, got, 2)
	require.Equal(t, "Location", got[0].Name)
	require.Equal(t, "/a", got[0].Description)
	require.Equal(t, "X-Trace", got[1].Name)

	filled := joinHeaders(
		[]Header{{Name: "Location", Schema: &Schema{Type: "string"}}},
		[]Header{{Name: "Location", Description: "/b", Schema: &Schema{Type: "string"}}},
	)
	require.Len(t, filled, 1)
	require.Equal(t, "/b", filled[0].Description)

	before := []Header{{Name: "X-Trace", Description: "t", Schema: &Schema{Type: "string"}}}
	body := []Header{
		{Name: "X-Trace", Description: "t", Schema: &Schema{Type: "string"}},
		{Name: "Location", Description: "/x", Schema: &Schema{Type: "string"}},
	}
	joined := joinBranchHeaders(true, false, false, before, body, nil)
	require.Len(t, joined, 1)
	require.Equal(t, "X-Trace", joined[0].Name)
	joined = joinBranchHeaders(false, false, false, before, body, nil)
	require.Len(t, joined, 2)
}

func TestJoinLoopHeadersContinueAndBackedge(t *testing.T) {
	t.Parallel()
	before := []Header{{Name: "X-Trace", Description: "t", Schema: &Schema{Type: "string"}}}
	body := []Header{
		{Name: "X-Trace", Description: "t", Schema: &Schema{Type: "string"}},
		{Name: "X-Probe", Description: "v", Schema: &Schema{Type: "string"}},
	}
	cont := breakTarget{
		continueSet: true,
		continueHdr: []Header{{Name: "X-Probe", Description: "v", Schema: &Schema{Type: "string"}}},
	}

	joined := joinLoopHeaders(before, body, true, cont)
	require.Len(t, joined, 2)
	require.Equal(t, "X-Trace", joined[0].Name)
	require.Equal(t, "X-Probe", joined[1].Name)

	back := loopBackedgeHeaders(body, true, cont)
	require.Len(t, back, 1)
	require.Equal(t, "X-Probe", back[0].Name)

	back = loopBackedgeHeaders(body, false, breakTarget{})
	require.Len(t, back, 2)
}

func TestJoinLoopSawBodyZeroIterAndBreak(t *testing.T) {
	t.Parallel()
	brk := breakTarget{breakSet: true, breakBody: true}
	require.False(t, joinLoopSawBody(false, true, true, breakTarget{}),
		"returning body must not mark the zero-iteration continuation as written")
	require.False(t, joinLoopSawBody(false, true, true, brk),
		"zero-iteration path stays unwritten even when a break wrote")
	require.True(t, joinLoopSawBody(true, true, false, brk))
	require.False(t, joinLoopSawBody(true, false, false, breakTarget{}))
}

func TestJoinResponseHeadersTouchedMergedIndex(t *testing.T) {
	t.Parallel()
	in := &inspector{
		responses: []Response{
			{Status: http.StatusNoContent},
			{Status: http.StatusOK},
		},
	}
	extra := []Header{{Name: "X-Probe", Description: "v", Schema: &Schema{Type: "string"}}}
	in.joinResponseHeadersTouched(map[int]bool{0: true}, extra)
	require.Len(t, in.responses[0].Headers, 1)
	require.Equal(t, "X-Probe", in.responses[0].Headers[0].Name)
	require.Empty(t, in.responses[1].Headers)
}

func TestStatusJoinRecordBreakHeadersOnly(t *testing.T) {
	t.Parallel()
	j := statusJoin{
		sawBefore:     false,
		statusBefore:  0,
		choicesBefore: nil,
		hdrBefore:     nil,
		hasDefault:    true,
		fallSet:       true,
		fallSaw:       true,
		fall:          statusState{status: http.StatusNoContent},
		fallHdr:       nil,
	}
	j.recordBreak(breakTarget{
		breakSet:   true,
		breakSaw:   true,
		breakState: statusState{status: http.StatusNotFound},
		breakHdr:   []Header{{Name: "X-Probe", Description: "v", Schema: &Schema{Type: "string"}}},
	})
	require.Equal(t, http.StatusNoContent, j.fall.status)
	require.True(t, j.fallSaw)
	require.Len(t, j.fallHdr, 1)
	require.Equal(t, "X-Probe", j.fallHdr[0].Name)
}

func TestJoinIntBindsUnknownBranch(t *testing.T) {
	t.Parallel()
	a := types.NewVar(token.NoPos, nil, "a", types.Typ[types.Int])
	b := types.NewVar(token.NoPos, nil, "b", types.Typ[types.Int])

	ints, choices, unknown := joinIntBinds(
		map[types.Object]int{a: 400}, nil, nil,
		nil, nil, map[types.Object]bool{a: true},
	)
	require.Equal(t, 400, ints[a])
	require.Nil(t, choices)
	require.True(t, unknown[a], "known on one reachable arm and unknown on the other stays unknown")

	ints, choices, unknown = joinIntBinds(
		map[types.Object]int{a: 400}, nil, nil,
		map[types.Object]int{a: 500}, nil, nil,
	)
	require.Nil(t, ints)
	require.Equal(t, []int{400, 500}, choices[a])
	require.False(t, unknown[a], "two known integers are choices, not unknown")

	ints, choices, unknown = joinIntBinds(
		map[types.Object]int{a: 400, b: 500}, nil, nil,
		map[types.Object]int{a: 400, b: 500}, nil, nil,
	)
	require.Equal(t, 400, ints[a])
	require.Equal(t, 500, ints[b])
	require.Nil(t, choices)
	require.False(t, unknown[a])
	require.False(t, unknown[b])
}

func TestInspect_GinBranchRebindUnknownStatus(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "gin", "issue37review")}, Options{Engine: "gin"})
	require.NoError(t, err)
	h, ok := findResolvedFunc(p, "branchRebindUnknown")
	require.True(t, ok, "branchRebindUnknown fixture handler")

	info := p.inspectResolvedIn(h, map[string]*Schema{}, newVisitSet(), 0, http.MethodGet, methodKnow{})
	info = finalizeHandlerInfo(info)
	require.True(t, info.unknownStatus, "unresolved helper argument must keep an unknown status possibility")
	require.False(t, info.fallOpen, "AbortWithStatus is a write even when one branch is unresolved")
	require.True(t, handlerHasStatus(info, http.StatusBadRequest), "known 400 from the false path is kept")
	require.False(t, handlerHasStatus(info, http.StatusOK), "must not invent an implicit 200")

	known, ok := findResolvedFunc(p, "branchRebind")
	require.True(t, ok)
	knownInfo := finalizeHandlerInfo(p.inspectResolvedIn(known, map[string]*Schema{}, newVisitSet(), 0, http.MethodGet, methodKnow{}))
	require.False(t, knownInfo.unknownStatus, "both branches known must not be marked unknown")
	require.True(t, handlerHasStatus(knownInfo, http.StatusBadRequest))
	require.True(t, handlerHasStatus(knownInfo, http.StatusInternalServerError))
}

func findResolvedFunc(p *Program, name string) (resolvedHandler, bool) {
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name == nil || fn.Body == nil || fn.Name.Name != name {
					continue
				}
				return resolvedHandler{
					pkg:  pkg,
					file: file,
					body: fn.Body,
					fn:   fn,
					name: name,
				}, true
			}
		}
	}
	return resolvedHandler{}, false
}

func handlerHasStatus(info handlerInfo, code int) bool {
	for _, r := range info.responses {
		if r.Status == code {
			return true
		}
	}
	return false
}
