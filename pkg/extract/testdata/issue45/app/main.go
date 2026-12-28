package main

import (
	"fmt"
	"net/http"
	"strings"

	"example.com/issue45/qnames"
	moovhttp "github.com/moov-io/base/http"
)

const (
	skipAll          = "skipAll"
	requireABAOrigin = "requireABAOrigin"
	allowZeroBatches = "allowZeroBatches"
	pkgQA            = "pkgA"
	pkgQB            = "pkgB"
)

var pkgQueryNames = []string{pkgQA, pkgQB}

type contentsReq struct {
	ID         string
	requestID  string
	lineEnding string
}

type innerReq struct {
	le string
}

type outerReq struct {
	inner innerReq
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /composite-struct", compositeStruct)
	mux.HandleFunc("GET /composite-map", compositeMap)
	mux.HandleFunc("GET /composite-slice", compositeSlice)
	mux.HandleFunc("GET /composite-nested", compositeNested)
	mux.HandleFunc("GET /helper-arg", helperArg)
	mux.HandleFunc("GET /dep-literal", depLiteral)
	mux.HandleFunc("GET /dep-const", depConst)
	mux.HandleFunc("GET /dep-query", depQuery)
	mux.HandleFunc("GET /dep-method", depMethod)
	mux.HandleFunc("GET /dep-depth", depDepth)
	mux.HandleFunc("GET /dep-cycle", depCycle)
	mux.HandleFunc("GET /stdlib-skip", stdlibSkip)
	mux.HandleFunc("GET /range-inline", rangeInline)
	mux.HandleFunc("GET /range-local", rangeLocal)
	mux.HandleFunc("GET /range-pkg", rangePkg)
	mux.HandleFunc("GET /range-headers", rangeHeaders)
	mux.HandleFunc("GET /range-index", rangeIndex)
	mux.HandleFunc("GET /range-query-index", rangeQueryIndex)
	mux.HandleFunc("GET /range-shadow", rangeShadow)
	mux.HandleFunc("GET /range-reassign-var", rangeReassignVar)
	mux.HandleFunc("GET /range-reassign-slice", rangeReassignSlice)
	mux.HandleFunc("GET /range-map", rangeMap)
	mux.HandleFunc("GET /range-cross", rangeCross)
	mux.HandleFunc("GET /helper-recv", helperRecv)
	mux.HandleFunc("POST /files/create", readValidateOpts)
	mux.HandleFunc("GET /dep-shadow-scope", depShadowScope)
	mux.HandleFunc("GET /dep-branch-order", depBranchOrder)
	mux.HandleFunc("GET /dep-parallel-rhs", depParallelRHS)
	mux.HandleFunc("GET /dep-shadow-func", depShadowFunc)
	mux.HandleFunc("GET /dep-header-arg", depHeaderArg)
	mux.HandleFunc("GET /dep-unused-lit", depUnusedLit)
	mux.HandleFunc("GET /dep-shadow-scalar", depShadowScalar)
	mux.HandleFunc("GET /list-parallel-swap", listParallelSwap)
	mux.HandleFunc("GET /list-alias-mutate", listAliasMutate)
	mux.HandleFunc("GET /list-array-copy", listArrayCopy)
	mux.HandleFunc("GET /list-keyed", listKeyed)
	mux.HandleFunc("GET /range-reuse-scalar", rangeReuseScalar)
	mux.HandleFunc("GET /range-reuse-header", rangeReuseHeader)
	mux.HandleFunc("GET /range-closure", rangeClosure)
	mux.HandleFunc("GET /closure-plain", closurePlain)
	mux.HandleFunc("GET /range-nested-assign", rangeNestedAssign)
	mux.HandleFunc("GET /range-nested-resolved", rangeNestedResolved)
	mux.HandleFunc("GET /range-after-assign", rangeAfterAssign)
	mux.HandleFunc("GET /list-alias-branch", listAliasBranch)
	mux.HandleFunc("GET /dep-method-ident", depMethodIdent)
	mux.HandleFunc("GET /dep-field-read", depFieldRead)
	mux.HandleFunc("GET /dep-local-canonical", depLocalCanonical)
	mux.HandleFunc("GET /list-alias-join-write", listAliasJoinWrite)
	http.ListenAndServe(":8080", mux)
}

func compositeStruct(w http.ResponseWriter, r *http.Request) {
	_ = contentsReq{
		ID:         "id",
		requestID:  moovhttp.GetRequestID(r),
		lineEnding: GetLineEndingLocal(r),
	}
	w.WriteHeader(http.StatusOK)
}

func compositeMap(w http.ResponseWriter, r *http.Request) {
	_ = map[string]string{"le": GetMapHeader(r)}
	w.WriteHeader(http.StatusOK)
}

func compositeSlice(w http.ResponseWriter, r *http.Request) {
	_ = []string{GetSliceHeader(r)}
	w.WriteHeader(http.StatusOK)
}

func compositeNested(w http.ResponseWriter, r *http.Request) {
	_ = outerReq{inner: innerReq{le: GetNestedHeader(r)}}
	w.WriteHeader(http.StatusOK)
}

func helperArg(w http.ResponseWriter, r *http.Request) {
	use(GetArgHeader(r))
	w.WriteHeader(http.StatusOK)
}

func use(s string) {}

func GetLineEndingLocal(r *http.Request) string { return r.Header.Get("X-Composite") }
func GetMapHeader(r *http.Request) string       { return r.Header.Get("X-Map") }
func GetSliceHeader(r *http.Request) string     { return r.Header.Get("X-Slice") }
func GetNestedHeader(r *http.Request) string    { return r.Header.Get("X-Nested") }
func GetArgHeader(r *http.Request) string       { return r.Header.Get("X-Arg") }

type headerVal string

func (h headerVal) String() string { return string(h) }

func GetRecvHeader(r *http.Request) headerVal {
	return headerVal(r.Header.Get("X-Recv"))
}

func helperRecv(w http.ResponseWriter, r *http.Request) {
	_ = GetRecvHeader(r).String()
	w.WriteHeader(http.StatusOK)
}

func depLiteral(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.GetLineEnding(r)
	_ = r.Header.Get("X-Local")
	w.WriteHeader(http.StatusOK)
}

func depConst(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.GetRequestID(r)
	_ = moovhttp.GetCanonical(r)
	w.WriteHeader(http.StatusOK)
}

func depQuery(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ReadQueryName(r)
	_ = moovhttp.ReadURLName(r.URL)
	_ = moovhttp.ReadValues(r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func depMethod(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.Reader{}.ID(r)
	w.WriteHeader(http.StatusOK)
}

func depDepth(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.Deep1(r)
	w.WriteHeader(http.StatusOK)
}

func depCycle(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.CycleA(r)
	w.WriteHeader(http.StatusOK)
}

func stdlibSkip(w http.ResponseWriter, r *http.Request) {
	_ = strings.ToUpper(r.Header.Get("X-Local-Std"))
	_ = fmt.Sprintf("%s", r.URL.Query().Get("qLocal"))
	w.WriteHeader(http.StatusOK)
}

func rangeInline(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range []string{"inlineA", "inlineB"} {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeLocal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{skipAll, requireABAOrigin, allowZeroBatches}
	for _, name := range names {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangePkg(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range pkgQueryNames {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeHeaders(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{"X-Loop-A", "X-Loop-B"} {
		_ = r.Header.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"idxA", "idxB"}
	for i := 0; i < len(names); i++ {
		_ = q.Get(names[i])
	}
	w.WriteHeader(http.StatusOK)
}

func rangeQueryIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range []string{"idxQ1", "idxQ2"} {
		_ = q[name]
	}
	w.WriteHeader(http.StatusOK)
}

func rangeShadow(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range []string{"outerA", "outerB"} {
		outer := name
		for _, name := range []string{"innerOnly"} {
			_ = q.Get(name)
			_ = outer
		}
	}
	w.WriteHeader(http.StatusOK)
}

func rangeReassignVar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var unknown string
	for _, name := range []string{"reassignedA", "reassignedB"} {
		name = unknown
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeMap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range map[string]string{"notAQuery": "alsoNot"} {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeCross(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, name := range qnames.List {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeReassignSlice(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"droppedA", "droppedB"}
	names = append(names, "extra")
	for _, name := range names {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func readValidateOpts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	validationNames := []string{skipAll, requireABAOrigin, allowZeroBatches}
	for _, name := range validationNames {
		_ = q.Get(name)
	}
	_ = q.Get("validateTotals")
	w.WriteHeader(http.StatusOK)
}

func depShadowScope(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ShadowScope(r, true)
	w.WriteHeader(http.StatusOK)
}

func depBranchOrder(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.BranchOrder(r, true)
	_ = moovhttp.BranchReal(r, true)
	_ = moovhttp.SwitchOrder(r, 1)
	w.WriteHeader(http.StatusOK)
}

func depParallelRHS(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ParallelRHS(r)
	w.WriteHeader(http.StatusOK)
}

func depShadowFunc(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ShadowFunc(r)
	w.WriteHeader(http.StatusOK)
}

func depHeaderArg(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ReadHeaderArg(r.Header)
	w.WriteHeader(http.StatusOK)
}

func depUnusedLit(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.GetWithUnusedAPIKey(r)
	w.WriteHeader(http.StatusUnauthorized)
}

func depShadowScalar(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.ShadowScalar(r)
	w.WriteHeader(http.StatusOK)
}

func listParallelSwap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := []string{"swapA"}
	b := []string{"swapB"}
	a, b = b, a
	_ = q.Get(a[0])
	_ = q.Get(b[0])
	w.WriteHeader(http.StatusOK)
}

func listAliasMutate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"aliasStale"}
	alias := names
	alias[0] = "aliasLive"
	_ = q.Get(names[0])
	for _, n := range names {
		_ = q.Get(n)
	}
	w.WriteHeader(http.StatusOK)
}

func listArrayCopy(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := [1]string{"arrayKeep"}
	alias := names
	alias[0] = "arrayChanged"
	_ = q.Get(names[0])
	w.WriteHeader(http.StatusOK)
}

func listKeyed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{1: "keyedOne", 0: "keyedZero"}
	_ = q.Get(names[0])
	_ = q.Get(names[1])
	mixed := []string{"mixedZero", 2: "mixedTwo"}
	_ = q.Get(mixed[0])
	_ = q.Get(mixed[2])
	w.WriteHeader(http.StatusOK)
}

func rangeReuseScalar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := "reuseScalar"
	for _, name = range []string{"reuseRangeA", "reuseRangeB"} {
		_ = q.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeReuseHeader(w http.ResponseWriter, r *http.Request) {
	name := "reuseHdrScalar"
	for _, name = range []string{"X-Reuse-A", "X-Reuse-B"} {
		_ = r.Header.Get(name)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeClosure(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"closureA", "closureB"}
	for _, name := range names {
		qq := r.URL.Query()
		runClosure(func() {
			_ = q.Get(name)
			_ = qq.Get(name)
			_ = qq.Get("closureLit")
			_ = r.URL.Query().Get(name)
			_ = r.URL.Query().Get("closureDirect")
		})
	}
	w.WriteHeader(http.StatusOK)
}

func rangeNestedAssign(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var k string
	unknown := lookupNames()
	for _, k = range []string{"nestedOuterA", "nestedOuterB"} {
		for _, k = range unknown {
			_ = k
		}
		_ = q.Get(k)
	}
	w.WriteHeader(http.StatusOK)
}

func closurePlain(w http.ResponseWriter, r *http.Request) {
	runClosure(func() {
		_ = r.URL.Query().Get("plainClosure")
	})
	f := func() {
		_ = r.URL.Query().Get("varClosure")
	}
	f()
	w.WriteHeader(http.StatusOK)
}

func runClosure(f func()) { f() }

func lookupNames() []string { return nil }

func rangeNestedResolved(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var k string
	for _, k = range []string{"nestedResOuterA", "nestedResOuterB"} {
		for _, k = range []string{"nestedResInner"} {
			_ = k
		}
		_ = q.Get(k)
	}
	w.WriteHeader(http.StatusOK)
}

func rangeAfterAssign(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var k string
	for _, k = range []string{"afterA", "afterB"} {
		_ = k
	}
	_ = q.Get(k)
	w.WriteHeader(http.StatusOK)
}

func listAliasBranch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"branchStale"}
	alias := names
	if r.Method == "GET" {
		alias[0] = "branchLive"
	}
	_ = q.Get(names[0])
	w.WriteHeader(http.StatusOK)
}

func depMethodIdent(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.CallGhostID(r)
	w.WriteHeader(http.StatusOK)
}

func depFieldRead(w http.ResponseWriter, r *http.Request) {
	moovhttp.CallFieldRead(r)
	w.WriteHeader(http.StatusOK)
}

func depLocalCanonical(w http.ResponseWriter, r *http.Request) {
	_ = moovhttp.GetLocalCanonical(r)
	w.WriteHeader(http.StatusOK)
}

func listAliasJoinWrite(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	names := []string{"joinStale"}
	other := []string{"joinOther"}
	alias := names
	switchOn := r.Header.Get("X-Switch") != ""
	if switchOn {
		alias = other
	}
	alias[0] = "joinLive"
	if !switchOn {
		for _, name := range names {
			_ = q.Get(name)
		}
	}
	w.WriteHeader(http.StatusOK)
}
