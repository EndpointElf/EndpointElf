package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/EndpointElf/EndpointElf/pkg/typespec"
	"github.com/stretchr/testify/require"
)

// Issue 155: a wrapper factory stores the supplied handler in a local slice
// (or map) and the returned handler selects one at runtime. Extraction must
// keep the stored handler's request body, success schema, and error status.
const issue155Src = `package main

import (
	"encoding/json"
	"net/http"
)

type Note struct {
	Title string ` + "`json:\"title\"`" + `
}

func wrapSlice(h http.HandlerFunc) http.HandlerFunc {
	selected := []http.HandlerFunc{h}
	return func(w http.ResponseWriter, r *http.Request) {
		chosen := selected[0]
		if r.Header.Get("X-Client-Revision") == "2" {
			chosen = selected[len(selected)-1]
		}
		chosen(w, r)
	}
}

func wrapMap(h http.HandlerFunc) http.HandlerFunc {
	selected := map[string]http.HandlerFunc{"v1": h}
	return func(w http.ResponseWriter, r *http.Request) {
		chosen := selected["v1"]
		if r.Header.Get("X-Map-Revision") == "2" {
			chosen = selected["v1"]
		}
		chosen(w, r)
	}
}

func create(w http.ResponseWriter, r *http.Request) {
	var note Note
	if err := json.NewDecoder(r.Body).Decode(&note); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(note)
}

func main() {
	selected := []http.HandlerFunc{create}
	keyed := map[string]http.HandlerFunc{"make": create}
	m := http.NewServeMux()
	m.HandleFunc("POST /wrapped", wrapSlice(create))
	m.HandleFunc("POST /mapped", wrapMap(create))
	m.HandleFunc("POST /indexed", selected[0])
	m.HandleFunc("POST /keyed", keyed["make"])
	m.HandleFunc("POST /direct", create)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue155SliceAndMapHandlerLookup(t *testing.T) {
	spec := extractStdlibSrc(t, issue155Src)
	got := indexRoutes(spec)

	for _, key := range []string{
		"POST /wrapped",
		"POST /mapped",
		"POST /indexed",
		"POST /keyed",
		"POST /direct",
	} {
		r := got[key]
		require.NotNil(t, r.RequestBody, "%s must keep the JSON request body", key)
		require.Equal(t, "application/json", r.RequestBody.ContentType, key)
		require.Equal(t, "Note", schemaRef(r.RequestBody), key)
		require.True(t, r.RequestBody.Required, key)

		ok := responseByStatus(r, http.StatusOK)
		require.NotNil(t, ok, "%s 200", key)
		require.NotNil(t, ok.Body, "%s 200 body", key)
		require.Equal(t, "application/json", ok.Body.ContentType, key)
		require.Equal(t, "Note", schemaRef(ok.Body), key)
		require.True(t, hasStatus(r, http.StatusBadRequest), "%s 400", key)
	}

	require.True(t, hasParam(got["POST /wrapped"], extract.InHeader, "X-Client-Revision"))
	require.True(t, hasParam(got["POST /mapped"], extract.InHeader, "X-Map-Revision"))

	tsp := typespecFromSpec(t, spec)
	require.Contains(t, tsp, "model Note")
	for _, path := range []string{"/wrapped", "/mapped", "/indexed", "/keyed", "/direct"} {
		block := typespecRouteSection(tsp, path)
		require.NotEmpty(t, block, "TypeSpec operation for %s", path)
		require.GreaterOrEqual(t, strings.Count(block, "@body body: Note"), 2,
			"%s must keep Note on request and response", path)
		require.Contains(t, block, "@statusCode statusCode: 400", path)
	}
}

func typespecRouteSection(tsp, path string) string {
	marker := `@route("` + path + `")`
	start := strings.Index(tsp, marker)
	if start < 0 {
		return ""
	}
	rest := tsp[start:]
	rel := strings.Index(rest[len(marker):], `@route("`)
	if rel < 0 {
		return rest
	}
	return rest[:len(marker)+rel]
}

func typespecFromSpec(t *testing.T, spec *extract.Spec) string {
	t.Helper()
	doc := openapi.FromSpec(spec)
	got, err := typespec.Marshal(doc)
	require.NoError(t, err)
	return string(got)
}
