package extract_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// Issue 155 CodeRabbit round 3: generic reproductions of remaining findings.

func TestExtract_Issue155Round3_ConditionalCollectionReassign(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	useB := false
	hs := []http.HandlerFunc{a}
	if useB {
		hs = []http.HandlerFunc{b}
	}
	http.HandleFunc("/", hs[0])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "ambiguous collection must not document a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "ambiguous collection must not document b (202)")
}

func TestExtract_Issue155Round3_WrapperFactoryConditionalReassign(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc) http.HandlerFunc {
	useB := false
	hs := []http.HandlerFunc{h}
	if useB {
		hs = []http.HandlerFunc{b}
	}
	return hs[0]
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "ambiguous wrapper collection must not document a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "ambiguous wrapper collection must not document b (202)")
}

func TestExtract_Issue155Round3_InterfaceMapKeyTypes(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	http.HandleFunc("/", map[any]http.HandlerFunc{"x": a, 1: b}[1])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusAccepted), "map[any][1] must select b (202)")
	require.False(t, hasStatus(r, http.StatusCreated), "map[any][1] must not keep a (201) from string key")
}

func TestExtract_Issue155Round3_InterfaceMapInt64Distinct(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	http.HandleFunc("/", map[any]http.HandlerFunc{int64(1): a, 1: b}[1])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusAccepted), "map[any][1] must select int key b (202)")
	require.False(t, hasStatus(r, http.StatusCreated), "map[any][1] must not match int64(1) a (201)")
}

func TestExtract_Issue155Round3_TypedIntMapUntypedIndex(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	http.HandleFunc("/", map[int32]http.HandlerFunc{1: a, 2: b}[1])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "map[int32][1] must still select a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "map[int32][1] must not keep b (202)")
}
