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
	w.WriteHeader(http.StatusBadRequest)
	switch r.Header.Get("X-Mode") {
	case "skip":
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
	w.WriteHeader(http.StatusBadRequest)
	n := 0
	for i := 0; i < n; i++ {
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
