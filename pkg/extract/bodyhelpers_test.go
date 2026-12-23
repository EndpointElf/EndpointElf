package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const bodyHelpersSrc = `package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
)

type Item struct {
	Name string ` + "`json:\"name\"`" + `
}

type Opts struct {
	Skip bool ` + "`json:\"skip\"`" + `
}

type TypeA struct {
	A string ` + "`json:\"a\"`" + `
}

type TypeB struct {
	B string ` + "`json:\"b\"`" + `
}

type File struct {
	ID string ` + "`json:\"id\"`" + `
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /unmarshal", unmarshalBody)
	mux.HandleFunc("POST /readbody", readBodyHandler)
	mux.HandleFunc("POST /unrelated", unrelatedUnmarshal)
	mux.HandleFunc("POST /helper-a", helperA)
	mux.HandleFunc("POST /helper-b", helperB)
	mux.HandleFunc("POST /chained", chainedHelper)
	mux.HandleFunc("POST /dual", dualJSONAndText)
	mux.HandleFunc("POST /dual-read", dualChainedRead)
	mux.HandleFunc("POST /twice-readbody", twiceReadBody)
	mux.HandleFunc("POST /xml-unmarshal", xmlUnmarshal)
	mux.HandleFunc("POST /filejson", fileFromJSON)
	mux.HandleFunc("POST /filejson-fmt", fileFromJSONFmt)
	mux.HandleFunc("POST /copy", drainCopy)
	mux.HandleFunc("POST /close", closeBody)
	mux.HandleFunc("POST /discard-read", discardReadAll)
	mux.HandleFunc("POST /textonly", textOnly)
	mux.HandleFunc("POST /limit-decode", limitDecode)
}

func unmarshalBody(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = json.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func readBody(body io.ReadCloser) ([]byte, error) {
	r := io.LimitReader(body, 1024)
	return io.ReadAll(r)
}

func readBodyHandler(w http.ResponseWriter, r *http.Request) {
	bs, _ := readBody(r.Body)
	var opts Opts
	_ = json.Unmarshal(bs, &opts)
	_, _ = w.Write(nil)
}

func unrelatedUnmarshal(w http.ResponseWriter, r *http.Request) {
	data := []byte(` + "`{\"skip\":true}`" + `)
	var opts Opts
	_ = json.Unmarshal(data, &opts)
	_, _ = w.Write(nil)
}

func decodeJSONBody(body io.ReadCloser, v any) error {
	bs, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	return json.NewDecoder(bytes.NewReader(bs)).Decode(v)
}

func helperA(w http.ResponseWriter, r *http.Request) {
	var it Item
	_ = decodeJSONBody(r.Body, &it)
	_, _ = w.Write(nil)
}

func helperB(w http.ResponseWriter, r *http.Request) {
	var a TypeA
	_ = decodeJSONBody(r.Body, &a)
	_, _ = w.Write(nil)
}

func decodeInto(body io.ReadCloser, v any) error {
	bs, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	return json.Unmarshal(bs, v)
}

func decodeJSONBodyChain(body io.ReadCloser, v any) error {
	return decodeInto(body, v)
}

func chainedHelper(w http.ResponseWriter, r *http.Request) {
	var b TypeB
	_ = decodeJSONBodyChain(r.Body, &b)
	_, _ = w.Write(nil)
}

type achReader struct{}

func NewReader(r io.Reader) *achReader { return &achReader{} }

func (a *achReader) Read() (File, error) { return File{}, nil }

func dualJSONAndText(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if json.Valid(bs) {
		var it Item
		_ = json.NewDecoder(bytes.NewReader(bs)).Decode(&it)
	} else {
		_ = NewReader(bytes.NewReader(bs))
	}
	_, _ = w.Write(nil)
}

func dualChainedRead(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if json.Valid(bs) {
		kv := make(map[string]json.RawMessage)
		_ = json.NewDecoder(bytes.NewReader(bs)).Decode(&kv)
	} else {
		_, _ = NewReader(bytes.NewReader(bs)).Read()
	}
	_, _ = w.Write(nil)
}

func twiceReadBody(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Mode") == "discard" {
		_, _ = readBody(r.Body)
	} else {
		bs, _ := readBody(r.Body)
		var opts Opts
		_ = json.Unmarshal(bs, &opts)
	}
	_, _ = w.Write(nil)
}

func xmlUnmarshal(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	var it Item
	_ = xml.Unmarshal(bs, &it)
	_, _ = w.Write(nil)
}

func FileFromJSON(bs []byte) (*File, error) {
	var f File
	err := json.Unmarshal([]byte("{}"), &f)
	return &f, err
}

func fileFromJSON(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	_, _ = FileFromJSON(bs)
	_, _ = w.Write(nil)
}

func fileFromJSONFmt(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	_, _ = FileFromJSON([]byte(fmt.Sprintf(` + "`{\"id\":%q}`" + `, string(bs))))
	_, _ = w.Write(nil)
}

func drainCopy(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	_, _ = w.Write(nil)
}

func closeBody(w http.ResponseWriter, r *http.Request) {
	_ = r.Body.Close()
	_, _ = w.Write(nil)
}

func discardReadAll(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	_, _ = w.Write(nil)
}

func textOnly(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	_ = NewReader(bytes.NewReader(bs))
	_, _ = w.Write(nil)
}

func limitDecode(w http.ResponseWriter, r *http.Request) {
	var it Item
	_ = json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&it)
	_, _ = w.Write(nil)
}
`

func TestExtract_BodyHelpers(t *testing.T) {
	spec := extractStdlibSrc(t, bodyHelpersSrc)
	got := indexRoutes(spec)

	unmarshal := got["POST /unmarshal"]
	require.NotNil(t, unmarshal.RequestBody)
	require.Equal(t, "application/json", unmarshal.RequestBody.ContentType)
	require.Equal(t, "Item", unmarshal.RequestBody.Schema.Ref)

	readBody := got["POST /readbody"]
	require.NotNil(t, readBody.RequestBody)
	require.Equal(t, "application/json", readBody.RequestBody.ContentType)
	require.Equal(t, "Opts", readBody.RequestBody.Schema.Ref)

	unrelated := got["POST /unrelated"]
	require.Nil(t, unrelated.RequestBody)

	helperA := got["POST /helper-a"]
	require.NotNil(t, helperA.RequestBody)
	require.Equal(t, "application/json", helperA.RequestBody.ContentType)
	require.Equal(t, "Item", helperA.RequestBody.Schema.Ref)
	require.NotEqual(t, "object", helperA.RequestBody.Schema.Type)

	helperB := got["POST /helper-b"]
	require.NotNil(t, helperB.RequestBody)
	require.Equal(t, "application/json", helperB.RequestBody.ContentType)
	require.Equal(t, "TypeA", helperB.RequestBody.Schema.Ref)

	chained := got["POST /chained"]
	require.NotNil(t, chained.RequestBody)
	require.Equal(t, "application/json", chained.RequestBody.ContentType)
	require.Equal(t, "TypeB", chained.RequestBody.Schema.Ref)

	dual := got["POST /dual"]
	require.NotNil(t, dual.RequestBody)
	require.Equal(t, "application/json", dual.RequestBody.ContentType)
	require.Equal(t, "Item", dual.RequestBody.Schema.Ref)
	require.True(t, hasBodyContentType(dual.RequestBody, "text/plain"))

	dualRead := got["POST /dual-read"]
	require.NotNil(t, dualRead.RequestBody)
	require.True(t, hasBodyContentType(dualRead.RequestBody, "application/json"))
	require.True(t, hasBodyContentType(dualRead.RequestBody, "text/plain"))

	twice := got["POST /twice-readbody"]
	require.NotNil(t, twice.RequestBody)
	require.Equal(t, "application/json", twice.RequestBody.ContentType)
	require.Equal(t, "Opts", twice.RequestBody.Schema.Ref)

	xmlBody := got["POST /xml-unmarshal"]
	require.NotNil(t, xmlBody.RequestBody)
	require.Equal(t, "application/xml", xmlBody.RequestBody.ContentType)
	// XML targets are converted with xml tags and stay inline, so the
	// property uses the Go field name rather than the json tag.
	require.Empty(t, xmlBody.RequestBody.Schema.Ref)
	require.Equal(t, []string{"Name"}, bodyPropNames(xmlBody.RequestBody.Schema))

	fileJSON := got["POST /filejson"]
	require.NotNil(t, fileJSON.RequestBody)
	require.Equal(t, "application/json", fileJSON.RequestBody.ContentType)

	fileJSONFmt := got["POST /filejson-fmt"]
	require.NotNil(t, fileJSONFmt.RequestBody)
	require.Equal(t, "application/json", fileJSONFmt.RequestBody.ContentType)

	require.Nil(t, got["POST /copy"].RequestBody)
	require.Nil(t, got["POST /close"].RequestBody)
	require.Nil(t, got["POST /discard-read"].RequestBody)

	textOnly := got["POST /textonly"]
	require.NotNil(t, textOnly.RequestBody)
	require.Equal(t, "text/plain", textOnly.RequestBody.ContentType)
	require.Equal(t, "string", textOnly.RequestBody.Schema.Type)

	limit := got["POST /limit-decode"]
	require.NotNil(t, limit.RequestBody)
	require.Equal(t, "application/json", limit.RequestBody.ContentType)
	require.Equal(t, "Item", limit.RequestBody.Schema.Ref)
}

func hasBodyContentType(body *extract.Body, ct string) bool {
	if body == nil {
		return false
	}
	if body.ContentType == ct {
		return true
	}
	for _, alt := range body.Alternates {
		if alt != nil && alt.ContentType == ct {
			return true
		}
	}
	return false
}

func bodyPropNames(s *extract.Schema) []string {
	var out []string
	if s == nil {
		return out
	}
	for _, p := range s.Properties {
		out = append(out, p.Name)
	}
	return out
}
