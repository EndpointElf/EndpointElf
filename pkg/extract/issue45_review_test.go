package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// TestExtract_Issue45ReviewFixes covers the CodeRabbit findings on PR #74.
func TestExtract_Issue45ReviewFixes(t *testing.T) {
	spec := mustExtract(t, "issue45/app", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	// depparams: shadowed inner variable must not mark the outer one.
	require.False(t, hasParam(got["GET /dep-shadow-scope"], extract.InQuery, "depShadowGhost"))
	scalar := got["GET /dep-shadow-scalar"]
	require.True(t, hasParam(scalar, extract.InQuery, "depScalarInner"))
	require.True(t, hasParam(scalar, extract.InQuery, "depScalarOuter"))

	// depparams: sibling branches are tracked separately until the join.
	branch := got["GET /dep-branch-order"]
	require.False(t, hasParam(branch, extract.InQuery, "depBranchGhost"))
	require.False(t, hasParam(branch, extract.InQuery, "depSwitchGhost"))
	require.False(t, hasParam(branch, extract.InQuery, "depSwitchGhost2"))
	require.True(t, hasParam(branch, extract.InQuery, "depBranchReal"))

	// depparams: RHS of a parallel assignment is evaluated before binding.
	require.False(t, hasParam(got["GET /dep-parallel-rhs"], extract.InQuery, "depParallelGhost"))

	// depparams: a local func value shadowing a package function is not followed.
	shadowFn := got["GET /dep-shadow-func"]
	require.False(t, hasParam(shadowFn, extract.InHeader, "X-Dep-Shadow-Ghost"))
	require.True(t, hasParam(shadowFn, extract.InHeader, "X-Dep-Shadow-Real"))

	// depparams: r.Header passed to a dependency helper.
	require.True(t, hasParam(got["GET /dep-header-arg"], extract.InHeader, "X-Dep-Header-Arg"))

	// Unused function-literal bodies in dependency helpers stay documented
	// but do not prove request-path reads for security inference.
	unusedLit := got["GET /dep-unused-lit"]
	require.True(t, hasParam(unusedLit, extract.InHeader, "X-Used-Dep"))
	require.True(t, hasParam(unusedLit, extract.InHeader, "X-API-Key"), "documented unused-literal header stays")
	require.True(t, hasStatus(unusedLit, http.StatusUnauthorized))
	require.False(t, hasSecurityScheme(unusedLit, "apiKeyAuth"), "unused dependency FuncLit must not infer apiKeyAuth")
	require.Empty(t, unusedLit.Security)

	// stringlist: parallel swap resolves both RHS values first.
	swap := got["GET /list-parallel-swap"]
	require.True(t, hasParam(swap, extract.InQuery, "swapA"))
	require.True(t, hasParam(swap, extract.InQuery, "swapB"))

	// stringlist: writes through a slice alias invalidate the original.
	alias := got["GET /list-alias-mutate"]
	require.False(t, hasParam(alias, extract.InQuery, "aliasStale"))
	require.False(t, hasParam(got["GET /list-alias-branch"], extract.InQuery, "branchStale"))
	// Arrays are copied, so the original keeps its contents.
	require.True(t, hasParam(got["GET /list-array-copy"], extract.InQuery, "arrayKeep"))

	// stringlist: keyed composite literal elements keep their index.
	keyed := got["GET /list-keyed"]
	require.True(t, hasParam(keyed, extract.InQuery, "keyedZero"))
	require.True(t, hasParam(keyed, extract.InQuery, "keyedOne"))
	require.True(t, hasParam(keyed, extract.InQuery, "mixedZero"))
	require.True(t, hasParam(keyed, extract.InQuery, "mixedTwo"))

	// stringlist: a range binding wins over an earlier scalar initializer.
	reuse := got["GET /range-reuse-scalar"]
	require.True(t, hasParam(reuse, extract.InQuery, "reuseRangeA"))
	require.True(t, hasParam(reuse, extract.InQuery, "reuseRangeB"))
	require.False(t, hasParam(reuse, extract.InQuery, "reuseScalar"))
	reuseHdr := got["GET /range-reuse-header"]
	require.True(t, hasParam(reuseHdr, extract.InHeader, "X-Reuse-A"))
	require.True(t, hasParam(reuseHdr, extract.InHeader, "X-Reuse-B"))
	require.False(t, hasParam(reuseHdr, extract.InHeader, "Reusehdrscalar"))

	// handler: closures inside a range loop see the captured range binding.
	closure := got["GET /range-closure"]
	require.True(t, hasParam(closure, extract.InQuery, "closureA"))
	require.True(t, hasParam(closure, extract.InQuery, "closureB"))

	// handler: an = range with an unresolved list drops the earlier binding.
	nested := got["GET /range-nested-assign"]
	require.False(t, hasParam(nested, extract.InQuery, "nestedOuterA"))
	require.False(t, hasParam(nested, extract.InQuery, "nestedOuterB"))

	// depparams: method calls follow the receiver's type, not another type's
	// method of the same name.
	ident := got["GET /dep-method-ident"]
	require.True(t, hasParam(ident, extract.InHeader, "X-Method-Ghost"))
	require.False(t, hasParam(ident, extract.InHeader, "X-Method"))
	require.True(t, hasParam(got["GET /dep-method"], extract.InHeader, "X-Method"))

	// depparams: an unresolved receiver is not followed via a unique method
	// name (the call may be a function field).
	require.False(t, hasParam(got["GET /dep-field-read"], extract.InHeader, "X-Field-Ghost"))

	// depparams: a package-level CanonicalHeaderKey is not net/http's.
	localCanon := got["GET /dep-local-canonical"]
	require.True(t, hasParam(localCanon, extract.InHeader, "X-Dep-Local-Canon"))
	require.False(t, hasParam(localCanon, extract.InHeader, "X-Canonical"))
	require.False(t, hasParam(localCanon, extract.InHeader, "X-Dep-Not-Canonical"))

	// stringlist: a write through an alias after a join invalidates every
	// variable that may share storage, so stale names are not emitted.
	joinWrite := got["GET /list-alias-join-write"]
	require.False(t, hasParam(joinWrite, extract.InQuery, "joinStale"))
	require.False(t, hasParam(joinWrite, extract.InQuery, "joinOther"))
	require.False(t, hasParam(joinWrite, extract.InQuery, "joinLive"))
}
