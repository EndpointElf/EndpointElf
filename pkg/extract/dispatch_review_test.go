package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func extractStdlibSrc(t *testing.T, src string) *extract.Spec {
	t.Helper()
	dir := writeTempModule(t, map[string]string{"main.go": src})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	require.NotNil(t, spec)
	return spec
}

func TestExtract_DispatchMergeRepeatedMethodPath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Alt") == "yes" && r.URL.Path == "/x" {
		_ = r.Header.Get("X-Alt")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if r.URL.Path == "/x" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	x := got["GET /x"]
	require.True(t, hasStatus(x, http.StatusCreated))
	require.True(t, hasStatus(x, http.StatusAccepted))
	require.True(t, hasParam(x, extract.InHeader, "X-Alt"))
}

func TestExtract_DispatchCollectAllDelegatedDispatchers(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Version") == "v1" {
		v1(w, r)
		return
	}
	v2(w, r)
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
func v2(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v2" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.Contains(t, got, "GET /v2")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
	require.True(t, hasStatus(got["GET /v2"], http.StatusCreated))
}

func TestExtract_DispatchFollowPreservesMethodConstraint(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.NotContains(t, got, "GET /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowPreservesMethodSwitchConstraint(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.NotContains(t, got, "GET /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowPreservesMethodExclusion(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	for _, m := range []string{
		http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodTrace, http.MethodConnect,
	} {
		key := m + " /v1"
		require.Contains(t, got, key)
		require.True(t, hasStatus(got[key], http.StatusOK))
	}
}

func TestExtract_DispatchFollowPreservesMethodElse(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		return
	} else {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.Contains(t, got, "POST /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowPreservesMethodSwitchDefault(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		return
	default:
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.Contains(t, got, "POST /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchPreservePreludeContext(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	_ = r.Header.Get("X-Trace")
	method := r.Method
	path := r.URL.Path
	if method == http.MethodGet && path == "/x" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusCreated))
	require.True(t, hasParam(got["GET /x"], extract.InHeader, "X-Trace"))
	require.False(t, hasStatus(got["GET /x"], http.StatusNotFound))
}

func TestExtract_DispatchUnknownStatusFallbackKept(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
var state = struct{ StatusCode int }{StatusCode: 503}
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(state.StatusCode)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
	require.False(t, hasStatus(got["GET /ping"], http.StatusNotFound))
}

func TestExtract_DispatchContinuationBeforePathNeqGuard(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"encoding/json"
	"net/http"
)
type Payload struct{ OK bool }
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	payload := Payload{OK: true}
	if r.URL.Path == "/x" {
		w.WriteHeader(http.StatusCreated)
	}
	json.NewEncoder(w).Encode(payload)
	if r.URL.Path != "/y" {
		return
	}
	return
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	x := got["GET /x"]
	require.True(t, hasStatus(x, http.StatusCreated))
	created := responseByStatus(x, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.Equal(t, "application/json", created.Body.ContentType)

	require.Contains(t, got, "GET /")
	fb := got["GET /"]
	require.True(t, hasStatus(fb, http.StatusOK))
	ok := responseByStatus(fb, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)

	require.Contains(t, got, "GET /y")
	y := got["GET /y"]
	require.True(t, hasStatus(y, http.StatusOK))
	yok := responseByStatus(y, http.StatusOK)
	require.NotNil(t, yok)
	require.NotNil(t, yok.Body)
	require.Equal(t, "application/json", yok.Body.ContentType)
}

func TestExtract_DispatchContinuationOnNonReturningArm(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"encoding/json"
	"net/http"
)
type Payload struct{ OK bool }
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	payload := Payload{OK: true}
	if r.URL.Path == "/x" {
		w.WriteHeader(http.StatusCreated)
	}
	json.NewEncoder(w).Encode(payload)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	x := got["GET /x"]
	require.True(t, hasStatus(x, http.StatusCreated))
	created := responseByStatus(x, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.Equal(t, "application/json", created.Body.ContentType)
}

func TestExtract_DispatchMethodExclusionUntilRegistration(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /", dispatch)
	http.ListenAndServe(":8080", mux)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.URL.Path == "/x" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "POST /x")
	require.NotContains(t, got, "GET /x")
	require.Contains(t, got, "POST /")
	require.True(t, hasStatus(got["POST /"], http.StatusCreated))
}

func TestExtract_DispatchTaglessMethodExclusionUntilRegistration(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /", dispatch)
	http.ListenAndServe(":8080", mux)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method != http.MethodPost && r.URL.Path == "/x":
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "POST /x")
	require.NotContains(t, got, "GET /x")
	require.Contains(t, got, "POST /")
	require.True(t, hasStatus(got["POST /"], http.StatusCreated))
}

func TestExtract_DispatchMethodBranchWithoutNestedPath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if r.URL.Path == "/ping" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "POST /")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
	require.True(t, hasStatus(got["POST /"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /"], http.StatusOK))
}

func TestExtract_DispatchMethodIfWithoutNestedPath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "POST /")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
	require.True(t, hasStatus(got["POST /"], http.StatusCreated))
}

func TestExtract_JoinReturnStateAtSwitch(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	switch r.Header.Get("X-Mode") {
	case "skip":
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusBadRequest))
	require.True(t, hasStatus(got["GET /x"], http.StatusOK))
	require.False(t, hasStatus(got["GET /x"], http.StatusCreated))
}

func TestExtract_JoinReturnStateAtLoop(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	for i := 0; i < len(r.Header.Get("X-Mode")); i++ {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusBadRequest))
	require.True(t, hasStatus(got["GET /x"], http.StatusOK))
	require.False(t, hasStatus(got["GET /x"], http.StatusCreated))
}

func TestExtract_MethodSwitchUsesReassignedMethod(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = http.MethodGet
	switch r.Method {
	case http.MethodGet:
		w.WriteHeader(http.StatusOK)
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK))
	require.False(t, hasStatus(got["POST /x"], http.StatusCreated))
}

func TestExtract_MethodSwitchJoinsWhenMethodUnknown(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
var override string
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = override
	switch r.Method {
	case http.MethodGet:
		w.WriteHeader(http.StatusOK)
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK))
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /x"], http.StatusAccepted))
}

func TestExtract_ConditionSideEffectsWhenBranchFalse(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	if denied(w, r) && r.Method == http.MethodPost {
		return
	}
	w.WriteHeader(http.StatusOK)
}
func denied(w http.ResponseWriter, r *http.Request) bool {
	w.WriteHeader(http.StatusUnauthorized)
	return true
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusUnauthorized))
	require.True(t, hasStatus(got["GET /x"], http.StatusOK))
}

func TestExtract_SwitchFallthrough(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		fallthrough
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		w.WriteHeader(http.StatusAccepted)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusCreated))
	require.False(t, hasStatus(got["GET /x"], http.StatusAccepted))
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
}

func TestExtract_TaglessSwitchUnmatchedPath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost:
		w.WriteHeader(http.StatusCreated)
		return
	case r.Header.Get("X-Validate") == "fail":
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /x"], http.StatusBadRequest))
	require.False(t, hasStatus(got["GET /x"], http.StatusCreated))
}

func TestExtract_PossibleMethodAliasDoesNotPrune(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	if q := r.URL.Query().Get("q"); q != "" {
		method = http.MethodGet
	}
	if method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK))
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
}

func TestExtract_ParallelAssignClassifiesAliasRHSFirst(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	other := http.MethodGet
	other, method = method, other
	if method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK), "method is no longer an r.Method alias after the swap, so the GET comparison is not pruned")
}

func TestExtract_InvalidateMethodKnowledgeAfterWrite(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = http.MethodGet
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK))
	require.False(t, hasStatus(got["POST /x"], http.StatusCreated))
}

func TestExtract_StripPrefixDispatchPaths(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	parent := http.NewServeMux()
	child := http.NewServeMux()
	child.HandleFunc("/", dispatch)
	parent.Handle("/api/", http.StripPrefix("/api", child))
	http.ListenAndServe(":8080", parent)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/health")
	require.NotContains(t, got, "GET /health")
	require.True(t, hasStatus(got["GET /api/health"], http.StatusOK))
}

func TestExtract_RawMountDispatchKeepsAbsolutePath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	parent := http.NewServeMux()
	child := http.NewServeMux()
	child.HandleFunc("/", dispatch)
	parent.Handle("/api/", child)
	http.ListenAndServe(":8080", parent)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/health" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/health")
	require.NotContains(t, got, "GET /api/api/health")
	require.True(t, hasStatus(got["GET /api/health"], http.StatusOK))
}

func TestExtract_DispatchSharedCalleeDistinctMethodPaths(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", w) }
func w(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		a(rw, r)
	}
	if r.Method == http.MethodGet {
		b(rw, r)
	}
}
func a(rw http.ResponseWriter, r *http.Request) { d(rw, r) }
func b(rw http.ResponseWriter, r *http.Request) { d(rw, r) }
func d(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/x" {
		rw.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(rw, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusOK))
	require.True(t, hasStatus(got["GET /x"], http.StatusOK))
}

func TestExtract_DispatchDelegateFallbackKeepsMethodConstraint(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", w) }
func w(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		v1(rw, r)
	}
}
func v1(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		rw.WriteHeader(http.StatusOK)
		return
	}
	rw.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.Contains(t, got, "POST /")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "GET /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
	require.True(t, hasStatus(got["POST /"], http.StatusNoContent))
}

func TestExtract_DispatchDelegateFallbackUsesOwnPackage(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import (
	"net/http"
	"example.com/app/other"
)
func main() { http.HandleFunc("/", w) }
func w(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		v1(rw, r)
		return
	}
	other.V2(rw, r)
}
func v1(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		rw.WriteHeader(http.StatusOK)
		return
	}
	rw.WriteHeader(http.StatusNoContent)
}
`,
		"other/other.go": `package other
import (
	"encoding/json"
	"net/http"
)
const StatusAcceptedAlt = 202
type Payload struct{ OK bool }
func V2(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v2" {
		rw.WriteHeader(http.StatusCreated)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(StatusAcceptedAlt)
	_ = json.NewEncoder(rw).Encode(Payload{OK: true})
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.Contains(t, got, "GET /v2")
	require.Contains(t, got, "GET /")
	require.True(t, hasStatus(got["GET /"], http.StatusAccepted))
	fb := responseByStatus(got["GET /"], http.StatusAccepted)
	require.NotNil(t, fb)
	require.NotNil(t, fb.Body)
	require.Equal(t, "application/json", fb.Body.ContentType)
}

func TestExtract_DispatchDropsUnreachableHandleFuncPrefix(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/api/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/api/inside" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/inside")
	require.NotContains(t, got, "GET /outside")
	require.NotContains(t, got, "GET /api/outside")
	require.True(t, hasStatus(got["GET /api/inside"], http.StatusCreated))
}

func TestExtract_DispatchDropsUnreachableRawMount(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	parent := http.NewServeMux()
	child := http.NewServeMux()
	child.HandleFunc("/", dispatch)
	parent.Handle("/api/", child)
	http.ListenAndServe(":8080", parent)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/api/inside" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/inside")
	require.NotContains(t, got, "GET /outside")
	require.True(t, hasStatus(got["GET /api/inside"], http.StatusCreated))
}

func TestExtract_DispatchDropsUnreachableGorillaPathPrefix(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchprefix", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/inside")
	require.NotContains(t, got, "GET /outside")
	require.True(t, hasStatus(got["GET /api/inside"], http.StatusCreated))
}

func TestExtract_GorillaPathPrefixMatchesWithoutSlashBoundary(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchprefix", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /apix")
	require.True(t, hasStatus(got["GET /apix"], http.StatusAccepted))
	require.NotContains(t, got, "GET /outside")
}

func TestExtract_DispatchFollowORTautology(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.Method != http.MethodPost {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.Contains(t, got, "POST /v1")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowORMixed(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method != http.MethodPost {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.Contains(t, got, "PUT /v1")
	require.NotContains(t, got, "POST /v1")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
	require.True(t, hasStatus(got["PUT /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowANDConjunction(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
	require.Contains(t, got, "PUT /v1")
	require.True(t, hasStatus(got["PUT /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowORTautologyTagless(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method != http.MethodGet || r.Method != http.MethodPost:
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.Contains(t, got, "POST /v1")
}

func TestExtract_DispatchFollowORMixedTagless(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet || r.Method != http.MethodPost:
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.Contains(t, got, "PUT /v1")
	require.NotContains(t, got, "POST /v1")
}

func TestExtract_DispatchFollowANDConjunctionTagless(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodPost:
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
	require.Contains(t, got, "PUT /v1")
}

func TestExtract_GorillaPathParamsCopiedBeforeMethodMerge(t *testing.T) {
	spec := mustExtract(t, "gorilla/paramcopy", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /{a}/{b}/{c}")
	require.Contains(t, got, "POST /{a}/{b}/{c}")
	get := got["GET /{a}/{b}/{c}"]
	post := got["POST /{a}/{b}/{c}"]
	require.True(t, hasParam(get, extract.InPath, "a"))
	require.True(t, hasParam(get, extract.InPath, "b"))
	require.True(t, hasParam(get, extract.InPath, "c"))
	require.True(t, hasParam(get, extract.InQuery, "fromGet"))
	require.False(t, hasParam(get, extract.InQuery, "fromPost"))
	require.True(t, hasParam(post, extract.InPath, "a"))
	require.True(t, hasParam(post, extract.InPath, "b"))
	require.True(t, hasParam(post, extract.InPath, "c"))
	require.True(t, hasParam(post, extract.InQuery, "fromPost"))
	require.False(t, hasParam(post, extract.InQuery, "fromGet"))
}

func TestExtract_TaglessSwitchRestoresMethodBeforeCaseReachability(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("X-Mode") == "change":
		r.Method = http.MethodGet
		w.WriteHeader(http.StatusCreated)
	case r.Method == http.MethodPost:
		w.WriteHeader(http.StatusAccepted)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /x"], http.StatusAccepted))
}

func TestExtract_MethodAssignmentKeepsExactString(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = "get"
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.False(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_MethodCompoundAssignConcatenates(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method += http.MethodGet
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.False(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_CapturedMethodAliasSwitchIgnoresLaterFieldWrite(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	r.Method = http.MethodGet
	switch method {
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_CapturedMethodAliasTaglessSwitchIgnoresLaterFieldWrite(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	r.Method = http.MethodGet
	switch {
	case method == http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_CapturedMethodAliasSwitchReassignment(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	method = http.MethodGet
	switch method {
	case http.MethodGet:
		w.WriteHeader(http.StatusCreated)
		return
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_CapturedMethodAliasIgnoresLaterFieldWrite(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	r.Method = http.MethodGet
	if method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_CapturedMethodAliasReassignment(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	method = http.MethodGet
	if method == http.MethodGet {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_DispatchFollowAfterTerminatingMethodGuard(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		return
	}
	v1(w, r)
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.NotContains(t, got, "GET /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowAfterPositiveMethodGuardElseReturn(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		v1(w, r)
	} else {
		return
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /v1")
	require.NotContains(t, got, "GET /v1")
	require.True(t, hasStatus(got["POST /v1"], http.StatusOK))
}

func TestExtract_GorillaParameterizedPathPrefixDispatch(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchparamprefix", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/{tenant}/ping")
	require.True(t, hasStatus(got["GET /api/{tenant}/ping"], http.StatusAccepted))
	require.True(t, hasParam(got["GET /api/{tenant}/ping"], extract.InPath, "tenant"))

	require.Contains(t, got, "GET /api/{tenant}/")
	require.True(t, hasStatus(got["GET /api/{tenant}/"], http.StatusNoContent))
	require.True(t, hasParam(got["GET /api/{tenant}/"], extract.InPath, "tenant"))

	require.Contains(t, got, "GET /ok/{tenant}/inside")
	require.True(t, hasStatus(got["GET /ok/{tenant}/inside"], http.StatusCreated))
	require.True(t, hasParam(got["GET /ok/{tenant}/inside"], extract.InPath, "tenant"))

	require.Contains(t, got, "GET /join/{tenant}/ping")
	require.True(t, hasStatus(got["GET /join/{tenant}/ping"], http.StatusNoContent))
	require.True(t, hasParam(got["GET /join/{tenant}/ping"], extract.InPath, "tenant"))

	require.NotContains(t, got, "GET /outside")
	require.NotContains(t, got, "GET /api/acme/ping")
}

func TestExtract_DispatchErrorOnlyFallbackPerMethod(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /", dispatch)
	http.ListenAndServe(":8080", mux)
}
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /ping")
	require.True(t, hasStatus(got["POST /ping"], http.StatusCreated))
	require.NotContains(t, got, "POST /")
	require.NotContains(t, got, "GET /")
}

func TestExtract_DispatchFollowSkipsContradictoryMethodGuards(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.Method != http.MethodGet {
		v1(w, r)
	}
	if r.Method == http.MethodGet {
		if r.Method == http.MethodPost {
			v2(w, r)
		}
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
func v2(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v2" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.NotContains(t, got, "GET /v2")
	require.NotContains(t, got, "POST /v1")
	require.NotContains(t, got, "POST /v2")
}

func TestExtract_ExactStringComparisonsInHandler(t *testing.T) {
	t.Run("assigned lowercase method compared with lowercase", func(t *testing.T) {
		spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = "get"
	if r.Method == "get" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
		got := indexRoutes(spec)
		require.Contains(t, got, "POST /x")
		require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
		require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
	})
	t.Run("tagged switch on assigned lowercase method", func(t *testing.T) {
		spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	r.Method = "get"
	switch r.Method {
	case "get":
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
		got := indexRoutes(spec)
		require.Contains(t, got, "POST /x")
		require.True(t, hasStatus(got["POST /x"], http.StatusCreated))
		require.False(t, hasStatus(got["POST /x"], http.StatusNoContent))
	})
	t.Run("string local switch after method guard", func(t *testing.T) {
		spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	mode := "json"
	switch mode {
	case "json":
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
`)
		got := indexRoutes(spec)
		require.Contains(t, got, "GET /x")
		require.True(t, hasStatus(got["GET /x"], http.StatusCreated))
		require.False(t, hasStatus(got["GET /x"], http.StatusNoContent))
		require.False(t, hasStatus(got["GET /x"], http.StatusForbidden))
	})
	t.Run("string local compared with same lowercase method word", func(t *testing.T) {
		spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	mode := "post"
	if mode == "post" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
		got := indexRoutes(spec)
		require.Contains(t, got, "GET /x")
		require.True(t, hasStatus(got["GET /x"], http.StatusCreated))
		require.False(t, hasStatus(got["GET /x"], http.StatusNoContent))
		require.False(t, hasStatus(got["GET /x"], http.StatusForbidden))
	})
}

func TestExtract_CapturedMethodAliasCompoundAssign(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /x", handler)
	http.ListenAndServe(":8080", mux)
}
func handler(w http.ResponseWriter, r *http.Request) {
	method := r.Method
	method += http.MethodGet
	if method == http.MethodGet {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /x")
	require.False(t, hasStatus(got["POST /x"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /x"], http.StatusNoContent))
}

func TestExtract_GorillaPathPrefixRegexConstraint(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchregexprefix", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/{tenant}/ping")
	require.True(t, hasStatus(got["GET /api/{tenant}/ping"], http.StatusAccepted))
	require.True(t, hasParam(got["GET /api/{tenant}/ping"], extract.InPath, "tenant"))
	require.False(t, hasStatus(got["GET /api/{tenant}/ping"], http.StatusOK))
	require.NotContains(t, got, "GET /api/123/ping")
	require.NotContains(t, got, "GET /api/acme/ping")
}

func TestExtract_DispatchFollowContradictoryPositiveAND(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.Method == http.MethodPost {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
}

func TestExtract_DispatchContradictoryPositiveANDBody(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.Method == http.MethodPost {
		if r.URL.Path == "/v1" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
}

func TestExtract_DispatchFollowContradictoryORReachableGET(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodGet && r.Method == http.MethodPost) || r.Method == http.MethodGet {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
}

func TestExtract_DispatchContradictoryORReachableGETBody(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodGet && r.Method == http.MethodPost) || r.Method == http.MethodGet {
		if r.URL.Path == "/v1" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowPositiveGETUnchanged(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		v1(w, r)
	}
}
func v1(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1")
	require.NotContains(t, got, "POST /v1")
	require.True(t, hasStatus(got["GET /v1"], http.StatusOK))
}

func TestExtract_DispatchFollowMethodReassignment(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"
func main() { http.HandleFunc("/", dispatch) }
func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		r.Method = http.MethodPost
		if r.Method == http.MethodPost {
			child(w, r)
		}
	}
}
func child(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "POST /ping")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
}
