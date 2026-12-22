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
