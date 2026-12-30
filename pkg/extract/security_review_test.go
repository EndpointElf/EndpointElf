package extract

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestMethodForwardsWriteHeader_TenHelperOrder(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	ten := writeHeaderMethod(t, p, "tenForwarded")
	nine := writeHeaderMethod(t, p, "nineForwarded")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	alone := p.methodForwardsWriteHeader(nil, ten)

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, nine), "suffix chain starting at fwd2 must forward")
	after := p.methodForwardsWriteHeader(nil, ten)

	require.Equal(t, alone, after, "ten-helper forwarding must not depend on cache warm-up order")
	require.True(t, alone, "ten-helper chain analyzed alone must forward")
}

func TestMethodForwardsWriteHeader_SeventeenHelperOrder(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	seventeen := writeHeaderMethod(t, p, "seventeenForwarded")
	sixteen := writeHeaderMethod(t, p, "sixteenForwarded")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	alone := p.methodForwardsWriteHeader(nil, seventeen)

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, sixteen), "suffix chain starting at d2 must forward")
	after := p.methodForwardsWriteHeader(nil, seventeen)

	require.Equal(t, alone, after, "seventeen-helper forwarding must not depend on cache warm-up order")
}

func TestExtract_SeventeenHelperSecurityOrder(t *testing.T) {
	alone := seventeenRouteSecurity(t, false)
	after := seventeenRouteSecurity(t, true)
	require.Equal(t, alone, after, "seventeen-helper security must not depend on cache warm-up order")
}

func seventeenRouteSecurity(t *testing.T, warmSuffix bool) []SecurityRequirement {
	t.Helper()
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	if warmSuffix {
		sixteen := writeHeaderMethod(t, p, "sixteenForwarded")
		require.True(t, p.methodForwardsWriteHeader(nil, sixteen), "suffix chain starting at d2 must forward")
	}
	spec, err := p.Extract(Options{Engine: "stdlib"})
	require.NoError(t, err)
	for _, r := range spec.Routes {
		if r.Method+" "+r.Path == "GET /forward-seventeen" {
			return r.Security
		}
	}
	t.Fatal("GET /forward-seventeen not found")
	return nil
}

func TestMethodForwardsWriteHeader_CycleCacheOrder(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	ab := writeHeaderMethod(t, p, "cycleAB")
	onlyB := writeHeaderMethod(t, p, "cycleBOnly")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	alone := p.methodForwardsWriteHeader(nil, onlyB)

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, ab), "A writes after calling B")
	after := p.methodForwardsWriteHeader(nil, onlyB)

	require.Equal(t, alone, after, "cycleB forwarding must not depend on cache warm-up order")
	require.True(t, alone, "B calls A, and A writes through the writer")
}

func TestExtract_CycleHelperSecurityOrder(t *testing.T) {
	alone := cycleBRouteSecurity(t, false)
	after := cycleBRouteSecurity(t, true)
	require.Equal(t, alone, after, "cycle-B security must not depend on cache warm-up order")
	require.True(t, securityHasScheme(alone, schemeAPIKeyAuth), "B calls A, and A writes through the writer")
}

func securityHasScheme(reqs []SecurityRequirement, name string) bool {
	for _, req := range reqs {
		if _, ok := req[name]; ok {
			return true
		}
	}
	return false
}

func cycleBRouteSecurity(t *testing.T, warmAB bool) []SecurityRequirement {
	t.Helper()
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	onlyB := writeHeaderMethod(t, p, "cycleBOnly")
	if warmAB {
		ab := writeHeaderMethod(t, p, "cycleAB")
		require.True(t, p.methodForwardsWriteHeader(nil, ab), "A writes after calling B")
	} else {
		require.True(t, p.methodForwardsWriteHeader(nil, onlyB), "B calls A, and A writes through the writer")
	}
	spec, err := p.Extract(Options{Engine: "stdlib"})
	require.NoError(t, err)
	for _, r := range spec.Routes {
		if r.Method+" "+r.Path == "GET /cycle-b" {
			return r.Security
		}
	}
	t.Fatal("GET /cycle-b not found")
	return nil
}

func TestMethodForwardsWriteHeader_SwitchAssignAfter(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	fn := writeHeaderMethod(t, p, "switchAssignForwarded")
	require.True(t, p.methodForwardsWriteHeader(nil, fn), "assignment in default case must be visible after the switch")
}

func TestIsLiveWriterExpr_OverwriteThenBranch(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	pkg, decl := findAuthReviewFunc(t, p, "overwriteThenBranch")
	arg := checkAPIKeyWriterArg(t, decl)
	h := resolvedHandler{pkg: pkg, fn: decl, body: decl.Body, name: decl.Name.Name}
	in := p.newInspector(h, map[string]*Schema{}, newVisitSet(), 0, "")
	require.True(t, in.isLiveWriterExpr(arg), "unconditional rw = w must supersede the earlier recorder assignment")
}

func TestIsLiveWriterExpr_OverwriteRecorderThenBranch(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	pkg, decl := findAuthReviewFunc(t, p, "overwriteRecorderThenBranch")
	arg := checkAPIKeyWriterArg(t, decl)
	h := resolvedHandler{pkg: pkg, fn: decl, body: decl.Body, name: decl.Name.Name}
	in := p.newInspector(h, map[string]*Schema{}, newVisitSet(), 0, "")
	require.False(t, in.isLiveWriterExpr(arg), "unconditional recorder overwrite must reset liveness, not restore true")
}

func TestIsLiveWriterExpr_ReassignSameLiveAlias(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)

	pkg, decl := findAuthReviewFunc(t, p, "reassignSameLiveAlias")
	arg := checkAPIKeyWriterArg(t, decl)
	h := resolvedHandler{pkg: pkg, fn: decl, body: decl.Body, name: decl.Name.Name}
	in := p.newInspector(h, map[string]*Schema{}, newVisitSet(), 0, "")
	require.True(t, in.isLiveWriterExpr(arg), "unconditional rw := out must stay live when a later branch assigns out again")

	pkg, decl = findAuthReviewFunc(t, p, "reassignSameLiveAliasNoBranch")
	arg = checkAPIKeyWriterArg(t, decl)
	h = resolvedHandler{pkg: pkg, fn: decl, body: decl.Body, name: decl.Name.Name}
	in = p.newInspector(h, map[string]*Schema{}, newVisitSet(), 0, "")
	require.True(t, in.isLiveWriterExpr(arg), "unconditional out := w; rw := out must stay live")
}

func TestMethodForwardsWriteHeader_MethodCycleCacheOrder(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	a := writeHeaderMethod(t, p, "methodCycleA")
	b := writeHeaderMethod(t, p, "methodCycleB")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	alone := p.methodForwardsWriteHeader(nil, b)

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, a), "A writes after forwarding to B")
	after := p.methodForwardsWriteHeader(nil, b)

	require.Equal(t, alone, after, "method-cycle B forwarding must not depend on cache warm-up order")
	require.True(t, alone, "B forwards to A, and A writes through the embedded writer")
}

func TestHelperWriteThru_MethodCycleDoesNotPoison(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	a := writeHeaderMethod(t, p, "methodCycleA")
	b := writeHeaderMethod(t, p, "methodCycleB")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, a), "A writes after forwarding to B")
	for _, v := range p.helperWriteThru {
		require.True(t, v.found, "cycle-cut helper walks must not be cached as completed negatives")
	}

	p.writeHeaderFwd = nil
	require.True(t, p.methodForwardsWriteHeader(nil, b), "cycle-cut helper walks must not be cached as completed negatives")
}

func TestExtract_MethodCycleHelperSecurityOrder(t *testing.T) {
	alone := methodCycleBRouteSecurity(t, false)
	after := methodCycleBRouteSecurity(t, true)
	require.Equal(t, alone, after, "method-cycle-B security must not depend on cache warm-up order")
	require.True(t, securityHasScheme(alone, schemeAPIKeyAuth), "B forwards to A, and A writes through the embedded writer")
}

func methodCycleBRouteSecurity(t *testing.T, warmA bool) []SecurityRequirement {
	t.Helper()
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	b := writeHeaderMethod(t, p, "methodCycleB")
	if warmA {
		a := writeHeaderMethod(t, p, "methodCycleA")
		require.True(t, p.methodForwardsWriteHeader(nil, a), "A writes after forwarding to B")
	} else {
		require.True(t, p.methodForwardsWriteHeader(nil, b), "B forwards to A, and A writes through the embedded writer")
	}
	spec, err := p.Extract(Options{Engine: "stdlib"})
	require.NoError(t, err)
	for _, r := range spec.Routes {
		if r.Method+" "+r.Path == "GET /method-cycle-b" {
			return r.Security
		}
	}
	t.Fatal("GET /method-cycle-b not found")
	return nil
}

func findAuthReviewFunc(t *testing.T, p *Program, name string) (*packages.Package, *ast.FuncDecl) {
	t.Helper()
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && fn.Name != nil && fn.Name.Name == name {
					return pkg, fn
				}
			}
		}
	}
	t.Fatalf("function %s not found", name)
	return nil, nil
}

func checkAPIKeyWriterArg(t *testing.T, decl *ast.FuncDecl) ast.Expr {
	t.Helper()
	var arg ast.Expr
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if identName(call.Fun) != "checkAPIKey" || len(call.Args) < 1 {
			return true
		}
		arg = call.Args[0]
		return false
	})
	require.NotNil(t, arg, "checkAPIKey writer argument")
	return arg
}

func TestExprIsEncoderToTracked_CyclicInitTerminates(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	fn := writeHeaderMethod(t, p, "cycleEnc")
	done := make(chan bool, 1)
	go func() {
		done <- p.methodForwardsWriteHeader(nil, fn)
	}()
	select {
	case found := <-done:
		require.True(t, found, "json.NewEncoder on the embedded writer still forwards")
	case <-time.After(2 * time.Second):
		t.Fatal("cyclic encoder initializers did not terminate")
	}
}

func TestExtract_RecursiveWrapperTerminates(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	fn := writeHeaderMethod(t, p, "recWrap")
	done := make(chan bool, 1)
	go func() {
		done <- p.methodForwardsWriteHeader(nil, fn)
	}()
	select {
	case found := <-done:
		require.True(t, found, "else branch WriteHeader on the embedded writer still forwards")
	case <-time.After(2 * time.Second):
		t.Fatal("recursive wrapper WriteHeader analysis did not terminate")
	}

	doneExtract := make(chan error, 1)
	go func() {
		_, err := p.Extract(Options{Engine: "stdlib"})
		doneExtract <- err
	}()
	select {
	case err := <-doneExtract:
		require.NoError(t, err, "Extract of recursive wrapper must terminate")
	case <-time.After(5 * time.Second):
		t.Fatal("Extract of recursive wrapper did not terminate")
	}
}

func TestMethodForwardsWriteHeader_CycleFanoutMemoized(t *testing.T) {
	for _, tc := range []struct {
		rel string
		typ string
	}{
		{"authreview6cyclefan6", "fan6"},
		{"authreview6cyclefan7", "fan7"},
	} {
		t.Run(tc.rel, func(t *testing.T) {
			p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", tc.rel)}, Options{Engine: "stdlib"})
			require.NoError(t, err)
			fn := writeHeaderMethod(t, p, tc.typ)
			p.writeHeaderFwd = nil
			p.helperWriteThru = nil
			start := time.Now()
			found := p.methodForwardsWriteHeader(nil, fn)
			elapsed := time.Since(start)
			t.Logf("%s methodForwardsWriteHeader took %s", tc.rel, elapsed)
			require.False(t, found, "header-only fan-out after a method cycle must not count as forwarding")
			require.Less(t, elapsed, 2*time.Second, "cycle-prefixed completed negatives must be memoized")
			neg := 0
			for _, v := range p.helperWriteThru {
				if !v.found {
					neg++
				}
			}
			require.Greater(t, neg, 0, "completed header-only helper scans must be cached as negatives")
		})
	}
}

func TestMethodForwardsWriteHeader_LoopNeverEntered(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	never := writeHeaderMethod(t, p, "loopNever")
	once := writeHeaderMethod(t, p, "loopOnceRecorder")
	require.True(t, p.methodForwardsWriteHeader(nil, never), "unentered loop must not drop the live receiver")
	require.False(t, p.methodForwardsWriteHeader(nil, once), "loop that replaces the receiver with a recorder must not forward")
}

func writeHeaderMethod(t *testing.T, p *Program, typeName string) *types.Func {
	t.Helper()
	for _, pkg := range p.userPackages() {
		if pkg.Types == nil {
			continue
		}
		obj := pkg.Types.Scope().Lookup(typeName)
		if obj == nil {
			continue
		}
		valueFn := methodInSet(obj.Type(), "WriteHeader")
		ptrFn := methodInSet(types.NewPointer(obj.Type()), "WriteHeader")
		if fn := userWriteHeaderMethod(valueFn, ptrFn); fn != nil {
			return fn
		}
	}
	t.Fatalf("WriteHeader method for %s not found", typeName)
	return nil
}

func userWriteHeaderMethod(fns ...*types.Func) *types.Func {
	for _, fn := range fns {
		if fn == nil || fn.Pkg() == nil {
			continue
		}
		switch fn.Pkg().Path() {
		case pkgNetHTTP, pkgGin:
			continue
		}
		return fn
	}
	for _, fn := range fns {
		if fn != nil {
			return fn
		}
	}
	return nil
}
