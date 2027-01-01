package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 158: a response header set in one early-return branch must not
// appear on unrelated statuses written on other paths.
const issue158Src = `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "legacy" {
		w.Header().Set("Location", "/widgets/current")
		w.WriteHeader(http.StatusMovedPermanently)
		return
	}
	if slug == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	http.HandleFunc("GET /widgets/{slug}", get)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue158BranchResponseHeaders(t *testing.T) {
	spec := extractStdlibSrc(t, issue158Src)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /widgets/{slug}")
	r := got["GET /widgets/{slug}"]

	moved := responseByStatus(r, http.StatusMovedPermanently)
	missing := responseByStatus(r, http.StatusNotFound)
	empty := responseByStatus(r, http.StatusNoContent)
	require.NotNil(t, moved)
	require.NotNil(t, missing)
	require.NotNil(t, empty)

	require.True(t, hasRespHeader(moved, "Location"))
	require.Equal(t, "/widgets/current", respHeaderDesc(moved, "Location"))
	require.False(t, hasRespHeader(missing, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
}

func TestExtract_Issue158SharedHeaderBeforeBranches(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Trace", "shared")
	name := r.PathValue("name")
	if name == "moved" {
		w.Header().Set("Location", "/catalog/now")
		w.WriteHeader(http.StatusMovedPermanently)
		return
	}
	if name == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	http.HandleFunc("GET /catalog/{name}", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /catalog/{name}")
	r := got["GET /catalog/{name}"]

	moved := responseByStatus(r, http.StatusMovedPermanently)
	missing := responseByStatus(r, http.StatusNotFound)
	empty := responseByStatus(r, http.StatusNoContent)
	require.True(t, hasRespHeader(moved, "X-Trace"))
	require.True(t, hasRespHeader(missing, "X-Trace"))
	require.True(t, hasRespHeader(empty, "X-Trace"))
	require.True(t, hasRespHeader(moved, "Location"))
	require.False(t, hasRespHeader(missing, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
}

func TestExtract_Issue158ContinuingBranchHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("flag") == "1" {
		w.Header().Set("X-Flag", "yes")
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	http.HandleFunc("GET /flagged", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /flagged")
	r := got["GET /flagged"]
	empty := responseByStatus(r, http.StatusNoContent)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Flag"))
}

func TestExtract_Issue158HeaderAfterWrite(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
	w.Header().Set("X-Late", "too-late")
}

func main() {
	http.HandleFunc("GET /late", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /late")
	r := got["GET /late"]
	empty := responseByStatus(r, http.StatusNoContent)
	require.NotNil(t, empty)
	require.False(t, hasRespHeader(empty, "X-Late"))
}

func TestExtract_Issue158SwitchBranchHeaders(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	switch r.PathValue("kind") {
	case "legacy":
		w.Header().Set("Location", "/parts/current")
		w.WriteHeader(http.StatusMovedPermanently)
	case "gone":
		w.WriteHeader(http.StatusGone)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func main() {
	http.HandleFunc("GET /parts/{kind}", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /parts/{kind}")
	r := got["GET /parts/{kind}"]

	moved := responseByStatus(r, http.StatusMovedPermanently)
	gone := responseByStatus(r, http.StatusGone)
	empty := responseByStatus(r, http.StatusNoContent)
	require.True(t, hasRespHeader(moved, "Location"))
	require.False(t, hasRespHeader(gone, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
}

func TestExtract_Issue158RedirectHelper(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "old" {
		http.Redirect(w, r, "/notes/now", http.StatusMovedPermanently)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	http.HandleFunc("GET /notes/{id}", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /notes/{id}")
	r := got["GET /notes/{id}"]

	moved := responseByStatus(r, http.StatusMovedPermanently)
	empty := responseByStatus(r, http.StatusNoContent)
	require.True(t, hasRespHeader(moved, "Location"))
	require.Equal(t, "/notes/now", respHeaderDesc(moved, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
}

func TestExtract_Issue158SwitchFallthroughDoesNotReachAfterSwitch(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("q") {
	case "set":
		w.Header().Set("X-Probe", "v")
		fallthrough
	case "write":
		w.WriteHeader(204)
		return
	}
	w.WriteHeader(404)
}

func main() {
	http.HandleFunc("GET /probe-fallthrough-after", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-fallthrough-after")
	r := got["GET /probe-fallthrough-after"]
	empty := responseByStatus(r, http.StatusNoContent)
	missing := responseByStatus(r, http.StatusNotFound)
	require.NotNil(t, empty)
	require.NotNil(t, missing)
	require.True(t, hasRespHeader(empty, "X-Probe"))
	require.False(t, hasRespHeader(missing, "X-Probe"))
}

func TestExtract_Issue158SwitchFallthroughHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("q") {
	case "set":
		w.Header().Set("X-Probe", "v")
		fallthrough
	case "write":
		w.WriteHeader(204)
	}
}

func main() {
	http.HandleFunc("GET /probe-fallthrough", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-fallthrough")
	empty := responseByStatus(got["GET /probe-fallthrough"], http.StatusNoContent)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Probe"))
}

func TestExtract_Issue158SwitchBreakHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("q") {
	case "set":
		if r.URL.Query().Get("b") == "1" {
			w.Header().Set("X-Probe", "v")
			break
		}
		return
	default:
	}
	w.WriteHeader(204)
}

func main() {
	http.HandleFunc("GET /probe-break", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-break")
	empty := responseByStatus(got["GET /probe-break"], http.StatusNoContent)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Probe"))
}

func TestExtract_Issue158LoopBackedgeHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	for _, value := range r.URL.Query()["q"] {
		if value == "set" {
			w.Header().Set("X-Probe", "v")
		} else {
			w.WriteHeader(204)
			return
		}
	}
	w.WriteHeader(200)
}

func main() {
	http.HandleFunc("GET /probe-backedge", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-backedge")
	r := got["GET /probe-backedge"]
	empty := responseByStatus(r, http.StatusNoContent)
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, empty)
	require.NotNil(t, ok)
	require.True(t, hasRespHeader(empty, "X-Probe"))
	require.True(t, hasRespHeader(ok, "X-Probe"))
}

func TestExtract_Issue158ForLoopBackedgeHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["q"]
	for i := 0; i < len(values); i++ {
		if values[i] == "set" {
			w.Header().Set("X-Probe", "v")
		} else {
			w.WriteHeader(204)
			return
		}
	}
	w.WriteHeader(200)
}

func main() {
	http.HandleFunc("GET /probe-for-backedge", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-for-backedge")
	r := got["GET /probe-for-backedge"]
	empty := responseByStatus(r, http.StatusNoContent)
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, empty)
	require.NotNil(t, ok)
	require.True(t, hasRespHeader(empty, "X-Probe"))
	require.True(t, hasRespHeader(ok, "X-Probe"))
}

func TestExtract_Issue158LoopContinueHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	for _, value := range r.URL.Query()["q"] {
		if value == "set" {
			w.Header().Set("X-Probe", "v")
			continue
		}
		return
	}
	w.WriteHeader(204)
}

func main() {
	http.HandleFunc("GET /probe-continue", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-continue")
	empty := responseByStatus(got["GET /probe-continue"], http.StatusNoContent)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Probe"))
}

func TestExtract_Issue158LoopBackedgeHeaderWithEarlierStatus(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("early") == "1" {
		w.WriteHeader(204)
		return
	}
	for _, value := range r.URL.Query()["q"] {
		if value == "set" {
			w.Header().Set("X-Probe", "v")
		} else {
			w.WriteHeader(204)
			return
		}
	}
	w.WriteHeader(200)
}

func main() {
	http.HandleFunc("GET /probe-backedge-early", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-backedge-early")
	r := got["GET /probe-backedge-early"]
	empty := responseByStatus(r, http.StatusNoContent)
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, empty)
	require.NotNil(t, ok)
	require.True(t, hasRespHeader(empty, "X-Probe"))
	require.True(t, hasRespHeader(ok, "X-Probe"))
}

func TestExtract_Issue158LoopReturningHeaderStaysOnArm(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	for _, value := range r.URL.Query()["q"] {
		if value == "legacy" {
			w.Header().Set("Location", "/widgets/now")
			w.WriteHeader(http.StatusMovedPermanently)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	http.HandleFunc("GET /probe-loop-isolate", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-loop-isolate")
	r := got["GET /probe-loop-isolate"]
	moved := responseByStatus(r, http.StatusMovedPermanently)
	empty := responseByStatus(r, http.StatusNoContent)
	ok := responseByStatus(r, http.StatusOK)
	require.True(t, hasRespHeader(moved, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
	require.False(t, hasRespHeader(ok, "Location"))
}

func TestExtract_Issue158ConditionlessForBreakHeader(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["q"]
	for i := 0; ; i++ {
		if i >= len(values) {
			break
		}
		w.Header().Set("X-Probe", "v")
	}
	w.WriteHeader(204)
}

func main() {
	http.HandleFunc("GET /probe-for-condless-break", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-for-condless-break")
	empty := responseByStatus(got["GET /probe-for-condless-break"], http.StatusNoContent)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Probe"))
}

func TestExtract_Issue158ConditionlessForReturningHeaderStaysOnArm(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func get(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["q"]
	for i := 0; ; i++ {
		if i >= len(values) {
			break
		}
		w.Header().Set("Location", "/widgets/now")
		w.WriteHeader(http.StatusMovedPermanently)
		return
	}
	w.WriteHeader(204)
}

func main() {
	http.HandleFunc("GET /probe-for-condless-isolate", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-for-condless-isolate")
	r := got["GET /probe-for-condless-isolate"]
	moved := responseByStatus(r, http.StatusMovedPermanently)
	empty := responseByStatus(r, http.StatusNoContent)
	require.NotNil(t, moved)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(moved, "Location"))
	require.False(t, hasRespHeader(empty, "Location"))
}

func respHeaderDesc(resp *extract.Response, name string) string {
	if resp == nil {
		return ""
	}
	for _, h := range resp.Headers {
		if http.CanonicalHeaderKey(h.Name) == http.CanonicalHeaderKey(name) {
			return h.Description
		}
	}
	return ""
}

func TestExtract_Issue158LoopBackedgeHelperHeaders(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func failProbe(w http.ResponseWriter) {
	w.WriteHeader(http.StatusInternalServerError)
}

func get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Shared", "shared")
	for _, value := range r.URL.Query()["q"] {
		if value == "set" {
			w.Header().Set("X-Probe", "v")
		} else {
			failProbe(w)
			return
		}
	}
	w.WriteHeader(200)
}

func main() {
	http.HandleFunc("GET /probe-helper-loop", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-helper-loop")
	r := got["GET /probe-helper-loop"]
	empty := responseByStatus(r, http.StatusInternalServerError)
	require.NotNil(t, empty)
	require.True(t, hasRespHeader(empty, "X-Probe"))
	require.True(t, hasRespHeader(empty, "X-Shared"))
}

func TestExtract_Issue158FallthroughPreservesLaterBodyStatus(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import (
	"fmt"
	"net/http"
)

func get(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("q") {
	case "conflict":
		w.Header().Set("X-Conflict", "v")
		w.WriteHeader(http.StatusConflict)
		fallthrough
	default:
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	fmt.Fprint(w, "failure")
}

func main() {
	http.HandleFunc("GET /probe-fallthrough-body", get)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /probe-fallthrough-body")
	r := got["GET /probe-fallthrough-body"]
	conflict := responseByStatus(r, http.StatusConflict)
	invalid := responseByStatus(r, http.StatusUnprocessableEntity)
	require.NotNil(t, conflict)
	require.NotNil(t, invalid)
	require.True(t, hasRespHeader(conflict, "X-Conflict"))
	require.NotNil(t, conflict.Body)
	require.NotNil(t, invalid.Body)
}
