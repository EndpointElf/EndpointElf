package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue45CompositeLiterals(t *testing.T) {
	spec := mustExtract(t, "issue45/app", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	st := got["GET /composite-struct"]
	require.True(t, hasParam(st, extract.InHeader, "X-Composite"))
	require.True(t, hasParam(st, extract.InHeader, "X-Request-Id"))

	require.True(t, hasParam(got["GET /composite-map"], extract.InHeader, "X-Map"))
	require.True(t, hasParam(got["GET /composite-slice"], extract.InHeader, "X-Slice"))
	require.True(t, hasParam(got["GET /composite-nested"], extract.InHeader, "X-Nested"))
	require.True(t, hasParam(got["GET /helper-arg"], extract.InHeader, "X-Arg"))
	require.True(t, hasParam(got["GET /helper-recv"], extract.InHeader, "X-Recv"))
}

func TestExtract_Issue45DependencyHelpers(t *testing.T) {
	spec := mustExtract(t, "issue45/app", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	lit := got["GET /dep-literal"]
	require.True(t, hasParam(lit, extract.InHeader, "X-Line-Ending"))
	require.True(t, hasParam(lit, extract.InHeader, "X-Local"))

	cst := got["GET /dep-const"]
	require.True(t, hasParam(cst, extract.InHeader, "X-Request-Id"))
	require.True(t, hasParam(cst, extract.InHeader, "X-Canonical"))

	q := got["GET /dep-query"]
	require.True(t, hasParam(q, extract.InQuery, "depQuery"))
	require.True(t, hasParam(q, extract.InQuery, "depURL"))
	require.True(t, hasParam(q, extract.InQuery, "depVal"))

	require.True(t, hasParam(got["GET /dep-method"], extract.InHeader, "X-Method"))

	depth := got["GET /dep-depth"]
	require.True(t, hasParam(depth, extract.InHeader, "X-Shallow"))
	require.False(t, hasParam(depth, extract.InHeader, "X-Deep"))

	require.True(t, hasParam(got["GET /dep-cycle"], extract.InHeader, "X-Cycle"))

	std := got["GET /stdlib-skip"]
	require.True(t, hasParam(std, extract.InHeader, "X-Local-Std"))
	require.True(t, hasParam(std, extract.InQuery, "qLocal"))
	require.Equal(t, 2, paramCount(std))
}

func TestExtract_Issue45RangeStringLists(t *testing.T) {
	spec := mustExtract(t, "issue45/app", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	inline := got["GET /range-inline"]
	require.True(t, hasParam(inline, extract.InQuery, "inlineA"))
	require.True(t, hasParam(inline, extract.InQuery, "inlineB"))

	local := got["GET /range-local"]
	require.True(t, hasParam(local, extract.InQuery, "skipAll"))
	require.True(t, hasParam(local, extract.InQuery, "requireABAOrigin"))
	require.True(t, hasParam(local, extract.InQuery, "allowZeroBatches"))

	pkg := got["GET /range-pkg"]
	require.True(t, hasParam(pkg, extract.InQuery, "pkgA"))
	require.True(t, hasParam(pkg, extract.InQuery, "pkgB"))

	hdr := got["GET /range-headers"]
	require.True(t, hasParam(hdr, extract.InHeader, "X-Loop-A"))
	require.True(t, hasParam(hdr, extract.InHeader, "X-Loop-B"))

	idx := got["GET /range-index"]
	require.True(t, hasParam(idx, extract.InQuery, "idxA"))
	require.True(t, hasParam(idx, extract.InQuery, "idxB"))

	qidx := got["GET /range-query-index"]
	require.True(t, hasParam(qidx, extract.InQuery, "idxQ1"))
	require.True(t, hasParam(qidx, extract.InQuery, "idxQ2"))

	shadow := got["GET /range-shadow"]
	require.True(t, hasParam(shadow, extract.InQuery, "innerOnly"))
	require.False(t, hasParam(shadow, extract.InQuery, "outerA"))
	require.False(t, hasParam(shadow, extract.InQuery, "outerB"))

	reassignVar := got["GET /range-reassign-var"]
	require.False(t, hasParam(reassignVar, extract.InQuery, "reassignedA"))
	require.False(t, hasParam(reassignVar, extract.InQuery, "reassignedB"))

	reassignSlice := got["GET /range-reassign-slice"]
	require.False(t, hasParam(reassignSlice, extract.InQuery, "droppedA"))
	require.False(t, hasParam(reassignSlice, extract.InQuery, "droppedB"))
	require.False(t, hasParam(reassignSlice, extract.InQuery, "extra"))

	mp := got["GET /range-map"]
	require.False(t, hasParam(mp, extract.InQuery, "notAQuery"))
	require.False(t, hasParam(mp, extract.InQuery, "alsoNot"))

	cross := got["GET /range-cross"]
	require.True(t, hasParam(cross, extract.InQuery, "crossA"))
	require.True(t, hasParam(cross, extract.InQuery, "crossB"))

	create := got["POST /files/create"]
	require.True(t, hasParam(create, extract.InQuery, "skipAll"))
	require.True(t, hasParam(create, extract.InQuery, "requireABAOrigin"))
	require.True(t, hasParam(create, extract.InQuery, "allowZeroBatches"))
	require.True(t, hasParam(create, extract.InQuery, "validateTotals"))
}

func paramCount(r extract.Route) int {
	return len(r.Params)
}
