package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const bodyReviewSrc = `package main

import (
	"bytes"
	encjson "encoding/json"
	"encoding/xml"
	"io"
	"net/http"
)

type Item struct {
	Name string ` + "`json:\"jsonName\" xml:\"xmlName\"`" + `
}

type Other struct {
	Other string ` + "`json:\"other\"`" + `
}

type fakeCodec struct{}

func (fakeCodec) Unmarshal(b []byte, v any) error { return nil }

var json fakeCodec

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /fake-unmarshal", fakeUnmarshal)
	mux.HandleFunc("POST /alias-unmarshal", aliasUnmarshal)
	mux.HandleFunc("POST /xml-tags", xmlTags)
	mux.HandleFunc("POST /xml-decode", xmlDecode)
	mux.HandleFunc("POST /named-return", namedReturn)
	mux.HandleFunc("POST /early-return", earlyReturn)
	mux.HandleFunc("POST /rebind-any", rebindAny)
	mux.HandleFunc("POST /json-only-reader", jsonOnlyReader)
	mux.HandleFunc("POST /reassign-after-parse", reassignAfterParse)
	mux.HandleFunc("POST /xml-and-dual", xmlAndDual)
	mux.HandleFunc("POST /with-context", withContext)
	mux.HandleFunc("POST /with-context-direct", withContextDirect)
	mux.HandleFunc("POST /parallel-rebind", parallelRebind)
	mux.HandleFunc("POST /incomplete-types", incompleteTypes)
	mux.HandleFunc("POST /incomplete-local-json", incompleteLocalJSON)
}

func decodeParallel(body io.Reader, v any, other any) error {
	bs, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	v, other = &Other{}, v
	return encjson.Unmarshal(bs, other)
}

func parallelRebind(w http.ResponseWriter, r *http.Request) {
	var it Item
	var o Item
	_ = decodeParallel(r.Body, &it, &o)
	_, _ = w.Write(nil)
}

// incompleteTypes calls the real encoding/json.Unmarshal in a package whose
// type information is incomplete because of an unrelated undefined identifier.
func incompleteTypes(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = encjson.Unmarshal(bs, &it)
	_ = undefinedThing
	_, _ = w.Write(nil)
}

// incompleteLocalJSON declares a local value named json from an undefined
// identifier, so type information for json.Unmarshal is incomplete.
func incompleteLocalJSON(w http.ResponseWriter, r *http.Request) {
	var json missingCodec
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = json.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func fakeUnmarshal(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = json.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func aliasUnmarshal(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = encjson.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func xmlTags(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = xml.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func xmlDecode(w http.ResponseWriter, r *http.Request) {
	var it Item
	_ = xml.NewDecoder(r.Body).Decode(&it)
	_, _ = w.Write(nil)
}

func readNamed(body io.Reader) (data []byte, err error) {
	data, err = io.ReadAll(body)
	return
}

func namedReturn(w http.ResponseWriter, r *http.Request) {
	data, _ := readNamed(r.Body)
	var it Item
	_ = encjson.Unmarshal(data, &it)
	_, _ = w.Write(nil)
}

func readEarly(body io.Reader, fail bool) ([]byte, error) {
	data, err := io.ReadAll(body)
	if fail {
		return data, err
	}
	data = []byte("{}")
	return data, nil
}

func earlyReturn(w http.ResponseWriter, r *http.Request) {
	data, _ := readEarly(r.Body, false)
	var it Item
	_ = encjson.Unmarshal(data, &it)
	_, _ = w.Write(nil)
}

func decodeAny(body io.Reader, v any) error {
	bs, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	v = &Other{}
	return encjson.Unmarshal(bs, v)
}

func rebindAny(w http.ResponseWriter, r *http.Request) {
	var it Item
	_ = decodeAny(r.Body, &it)
	_, _ = w.Write(nil)
}

func jsonOnlyReader(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if !encjson.Valid(bs) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var it Item
	_ = encjson.NewDecoder(bytes.NewReader(bs)).Decode(&it)
	_, _ = w.Write(nil)
}

func parseJSONBytes(bs []byte) Item {
	var it Item
	_ = encjson.Unmarshal(bs, &it)
	return it
}

func reassignAfterParse(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if encjson.Valid(bs) {
		_ = parseJSONBytes(bs)
	}
	bs = []byte("{}")
	_ = bs
	_, _ = w.Write(nil)
}



func xmlAndDual(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if r.Header.Get("X-Format") == "xml" {
		var it Item
		_ = xml.Unmarshal(bs, &it)
		_, _ = w.Write(nil)
		return
	}
	if encjson.Valid(bs) {
		var it Item
		_ = encjson.NewDecoder(bytes.NewReader(bs)).Decode(&it)
	} else {
		_ = NewReader(bytes.NewReader(bs))
	}
	_, _ = w.Write(nil)
}

func withContext(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(r.Context())
	var it Item
	_ = encjson.NewDecoder(r.Body).Decode(&it)
	_, _ = w.Write(nil)
}

func withContextDirect(w http.ResponseWriter, r *http.Request) {
	var it Item
	_ = encjson.NewDecoder(r.WithContext(r.Context()).Body).Decode(&it)
	_, _ = w.Write(nil)
}
`

func TestExtract_BodyHelpersReview(t *testing.T) {
	spec := extractStdlibSrc(t, bodyReviewSrc)
	got := indexRoutes(spec)
	schemas := spec.Schemas

	resolve := func(s *extract.Schema) *extract.Schema {
		if s != nil && s.Ref != "" {
			if r, ok := schemas[s.Ref]; ok {
				return r
			}
		}
		return s
	}

	fake := got["POST /fake-unmarshal"]
	require.Nil(t, fake.RequestBody, "user-defined json.Unmarshal must not count as encoding/json")

	alias := got["POST /alias-unmarshal"]
	require.NotNil(t, alias.RequestBody)
	require.Equal(t, "application/json", alias.RequestBody.ContentType)
	require.Equal(t, "Item", alias.RequestBody.Schema.Ref)

	for _, key := range []string{"POST /xml-tags", "POST /xml-decode"} {
		xb := got[key]
		require.NotNil(t, xb.RequestBody, key)
		require.Equal(t, "application/xml", xb.RequestBody.ContentType, key)
		require.Equal(t, []string{"xmlName"}, bodyPropNames(resolve(xb.RequestBody.Schema)), key)
	}

	named := got["POST /named-return"]
	require.NotNil(t, named.RequestBody, "bare return of named []byte result keeps body provenance")
	require.Equal(t, "Item", named.RequestBody.Schema.Ref)

	early := got["POST /early-return"]
	require.NotNil(t, early.RequestBody, "later reassignment must not erase an earlier return's kind")
	require.Equal(t, "Item", early.RequestBody.Schema.Ref)

	rebind := got["POST /rebind-any"]
	require.NotNil(t, rebind.RequestBody)
	require.Equal(t, "Other", rebind.RequestBody.Schema.Ref, "reassigned any parameter uses its new type")

	jsonOnly := got["POST /json-only-reader"]
	require.NotNil(t, jsonOnly.RequestBody)
	require.Equal(t, "application/json", jsonOnly.RequestBody.ContentType)
	require.False(t, hasBodyContentType(jsonOnly.RequestBody, "text/plain"), "bytes.NewReader is not text parsing")

	reassign := got["POST /reassign-after-parse"]
	require.NotNil(t, reassign.RequestBody, "reassigning bytes after parsing keeps the parsed body")
	require.Equal(t, "application/json", reassign.RequestBody.ContentType)

	dual := got["POST /xml-and-dual"]
	require.NotNil(t, dual.RequestBody)
	require.True(t, hasBodyContentType(dual.RequestBody, "application/xml"), "xml media type retained")
	require.True(t, hasBodyContentType(dual.RequestBody, "application/json"))
	require.True(t, hasBodyContentType(dual.RequestBody, "text/plain"))

	parallel := got["POST /parallel-rebind"]
	require.NotNil(t, parallel.RequestBody)
	require.Equal(t, "Item", parallel.RequestBody.Schema.Ref, "parallel assignment resolves all RHS types before rebinding")

	incomplete := got["POST /incomplete-types"]
	require.NotNil(t, incomplete.RequestBody, "types.Info-resolved encoding/json.Unmarshal still counts with incomplete type info")
	require.Equal(t, "application/json", incomplete.RequestBody.ContentType)
	require.Equal(t, "Item", incomplete.RequestBody.Schema.Ref)

	localJSON := got["POST /incomplete-local-json"]
	require.Nil(t, localJSON.RequestBody, "unresolved json.Unmarshal on a local value must not count as encoding/json")

	for _, key := range []string{"POST /with-context", "POST /with-context-direct"} {
		wc := got[key]
		require.NotNil(t, wc.RequestBody, key)
		require.Equal(t, "application/json", wc.RequestBody.ContentType, key)
		require.Equal(t, "Item", wc.RequestBody.Schema.Ref, key)
	}
}

func TestExtract_BodyHelperUnusedNestedHeaderNotOnPath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"encoding/json"
	"io"
	"net/http"
)
type Item struct {
	Name string `+"`json:\"name\"`"+`
}
func main() {
	http.HandleFunc("POST /helper-unused-hdr", handler)
}
func readBody(body io.ReadCloser, r *http.Request) []byte {
	unused := func() {
		_ = r.Header.Get("X-API-Key")
	}
	_ = unused
	b, _ := io.ReadAll(body)
	return b
}
func handler(w http.ResponseWriter, r *http.Request) {
	bs := readBody(r.Body, r)
	var it Item
	_ = json.Unmarshal(bs, &it)
	w.WriteHeader(http.StatusUnauthorized)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /helper-unused-hdr")
	r := got["POST /helper-unused-hdr"]
	require.True(t, hasParam(r, extract.InHeader, "X-API-Key"), "documented helper nested-closure header stays")
	require.True(t, hasStatus(r, http.StatusUnauthorized))
	require.False(t, hasSecurityScheme(r, "apiKeyAuth"), "uncalled nested header in a body helper must not infer apiKeyAuth")
	require.Empty(t, r.Security)
	require.NotNil(t, r.RequestBody)
}
