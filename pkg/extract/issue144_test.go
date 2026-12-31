package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 144: a helper peeks at the body with json.Unmarshal (error ignored)
// to collect optional settings, then the handler unmarshals the same bytes
// into the actual payload type. The peek must not replace the payload schema,
// and a GET whose empty body is silently accepted must be optional.
const issue144Src = `package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

type Widget struct {
	Name  string ` + "`json:\"name\"`" + `
	Count int    ` + "`json:\"count\"`" + `
}
type Options struct {
	Strict bool ` + "`json:\"strict\"`" + `
}

func readOpts(r *http.Request) ([]byte, Options) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	q := r.URL.Query()
	strict, err := strconv.ParseBool(q.Get("strict"))
	if err == nil {
		o.Strict = strict
	}
	return b, o
}
func create(w http.ResponseWriter, r *http.Request) {
	b, o := readOpts(r)
	_ = o
	var v Widget
	json.Unmarshal(b, &v)
	json.NewEncoder(w).Encode(v)
}
func check(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	json.NewEncoder(w).Encode(o)
}
func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /widgets", create)
	m.HandleFunc("GET /widgets/check", check)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue144PreliminaryUnmarshal(t *testing.T) {
	spec := extractStdlibSrc(t, issue144Src)
	got := indexRoutes(spec)

	create := got["POST /widgets"]
	require.NotNil(t, create.RequestBody, "POST /widgets must have a request body")
	require.Equal(t, "application/json", create.RequestBody.ContentType)
	require.Equal(t, "Widget", schemaRef(create.RequestBody),
		"preliminary Options unmarshal must not replace the Widget payload")
	require.True(t, hasParam(create, extract.InQuery, "strict"))

	check := got["GET /widgets/check"]
	require.NotNil(t, check.RequestBody, "GET /widgets/check silently accepts a JSON body")
	require.Equal(t, "application/json", check.RequestBody.ContentType)
	require.Equal(t, "Options", schemaRef(check.RequestBody))
	require.False(t, check.RequestBody.Required, "empty body is silently accepted")
}

const issue144VariantsSrc = `package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
)

type Widget struct {
	Name  string ` + "`json:\"name\" xml:\"name\"`" + `
	Count int    ` + "`json:\"count\" xml:\"count\"`" + `
}
type Options struct {
	Strict bool ` + "`json:\"strict\"`" + `
}
type File struct {
	ID string ` + "`json:\"id\"`" + `
}

type achReader struct{}

func NewReader(r io.Reader) *achReader { return &achReader{} }
func (a *achReader) Read() (File, error) { return File{}, nil }

func readOpts(r *http.Request) ([]byte, Options) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	return b, o
}

func readOptsChecked(r *http.Request) ([]byte, Options, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, Options{}, err
	}
	var o Options
	if err := json.Unmarshal(b, &o); err != nil {
		return b, o, err
	}
	return b, o, nil
}

func peekOnly(r *http.Request) Options {
	b, _ := io.ReadAll(r.Body)
	var o Options
	_ = json.Unmarshal(b, &o)
	return o
}

func createChecked(w http.ResponseWriter, r *http.Request) {
	b, o, err := readOptsChecked(r)
	_ = o
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func createInline(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	_ = o
	var v Widget
	json.Unmarshal(b, &v)
	json.NewEncoder(w).Encode(v)
}

func optsOnly(w http.ResponseWriter, r *http.Request) {
	o := peekOnly(r)
	json.NewEncoder(w).Encode(o)
}

func createFile(w http.ResponseWriter, r *http.Request) {
	b, o := readOpts(r)
	_ = o
	if json.Valid(b) {
		var f File
		if err := json.NewDecoder(bytes.NewReader(b)).Decode(&f); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(f)
		return
	}
	_, _ = NewReader(bytes.NewReader(b)).Read()
	w.WriteHeader(http.StatusOK)
}

func assignedBlank(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	_ = json.Unmarshal(b, &v)
	json.NewEncoder(w).Encode(v)
}

func decodeBlank(w http.ResponseWriter, r *http.Request) {
	var v Widget
	_ = json.NewDecoder(r.Body).Decode(&v)
	json.NewEncoder(w).Encode(v)
}

func decodeChecked(w http.ResponseWriter, r *http.Request) {
	var v Widget
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func xmlPeek(w http.ResponseWriter, r *http.Request) {
	b, o := readOpts(r)
	_ = o
	var v Widget
	_ = xml.Unmarshal(b, &v)
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /checked", createChecked)
	m.HandleFunc("POST /inline", createInline)
	m.HandleFunc("POST /opts-only", optsOnly)
	m.HandleFunc("POST /files", createFile)
	m.HandleFunc("POST /assigned-blank", assignedBlank)
	m.HandleFunc("POST /decode-blank", decodeBlank)
	m.HandleFunc("POST /decode-checked", decodeChecked)
	m.HandleFunc("POST /xml-peek", xmlPeek)
}
`

func TestExtract_Issue144Variants(t *testing.T) {
	spec := extractStdlibSrc(t, issue144VariantsSrc)
	got := indexRoutes(spec)

	checked := got["POST /checked"]
	require.NotNil(t, checked.RequestBody)
	require.Equal(t, "Widget", schemaRef(checked.RequestBody))
	require.True(t, checked.RequestBody.Required, "error-checked Unmarshal requires the body")

	inline := got["POST /inline"]
	require.NotNil(t, inline.RequestBody)
	require.Equal(t, "Widget", schemaRef(inline.RequestBody),
		"later discarded Unmarshal of the same bytes is the payload")

	optsOnly := got["POST /opts-only"]
	require.NotNil(t, optsOnly.RequestBody)
	require.Equal(t, "Options", schemaRef(optsOnly.RequestBody),
		"a helper that consumes the body still describes it")
	require.False(t, optsOnly.RequestBody.Required)

	createFile := got["POST /files"]
	require.NotNil(t, createFile.RequestBody)
	require.True(t, hasBodyContentType(createFile.RequestBody, "application/json"))
	require.True(t, hasBodyContentType(createFile.RequestBody, "text/plain"))
	require.Equal(t, "File", schemaRef(createFile.RequestBody),
		"peek Options must not replace the File JSON schema")

	assigned := got["POST /assigned-blank"]
	require.NotNil(t, assigned.RequestBody)
	require.Equal(t, "Widget", schemaRef(assigned.RequestBody))
	require.False(t, assigned.RequestBody.Required)

	decodeBlank := got["POST /decode-blank"]
	require.NotNil(t, decodeBlank.RequestBody)
	require.Equal(t, "Widget", schemaRef(decodeBlank.RequestBody))
	require.False(t, decodeBlank.RequestBody.Required)

	decodeChecked := got["POST /decode-checked"]
	require.NotNil(t, decodeChecked.RequestBody)
	require.Equal(t, "Widget", schemaRef(decodeChecked.RequestBody))
	require.True(t, decodeChecked.RequestBody.Required)

	xmlPeek := got["POST /xml-peek"]
	require.NotNil(t, xmlPeek.RequestBody)
	require.True(t, hasBodyContentType(xmlPeek.RequestBody, "application/xml"),
		"XML Unmarshal of the returned body bytes must be documented")
}

const issue144ParserReturnSrc = `package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type File struct {
	ID      string ` + "`json:\"id\"`" + `
	Payload string ` + "`json:\"payload\"`" + `
}
type Options struct {
	Skip bool ` + "`json:\"skip\"`" + `
}
type fileReader struct{}

func NewReader(r io.Reader) *fileReader { return &fileReader{} }
func (fileReader) Read() (File, error)  { return File{}, nil }

func readOpts(r *http.Request) (io.ReadCloser, *Options, error) {
	bs, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, err
	}
	opts := &Options{}
	json.Unmarshal(bs, opts)
	return io.NopCloser(bytes.NewReader(bs)), opts, nil
}

func FileFromJSONWith(bs []byte, opts *Options) (*File, error) {
	type Aux struct {
		ValidateOpts *Options ` + "`json:\"validateOpts\"`" + `
	}
	var aux Aux
	if err := json.Unmarshal(bs, &aux); err != nil {
		return nil, err
	}
	_ = opts
	var f File
	if err := json.NewDecoder(bytes.NewReader(bs)).Decode(&f); err != nil {
		return nil, err
	}
	header := struct {
		ID string ` + "`json:\"id\"`" + `
	}{}
	_ = json.NewDecoder(bytes.NewReader(bs)).Decode(&header)
	return &f, nil
}

func createFile(w http.ResponseWriter, r *http.Request) {
	body, opts, err := readOpts(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	bs, err := io.ReadAll(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if json.Valid(bs) {
		f, err := FileFromJSONWith(bs, opts)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(f)
		return
	}
	f, err := NewReader(bytes.NewReader(bs)).Read()
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func parseOnly(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	f, _ := FileFromJSONWith(bs, nil)
	json.NewEncoder(w).Encode(f)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /files/{fileID}", createFile)
	m.HandleFunc("POST /files/{fileID}/new", createFile)
	m.HandleFunc("POST /parse", parseOnly)
}
`

func TestExtract_Issue144ParserReturnType(t *testing.T) {
	spec := extractStdlibSrc(t, issue144ParserReturnSrc)
	got := indexRoutes(spec)

	for _, key := range []string{"POST /files/{fileID}", "POST /files/{fileID}/new"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		require.True(t, hasBodyContentType(r.RequestBody, "application/json"), key)
		require.True(t, hasBodyContentType(r.RequestBody, "text/plain"), key)
		require.Equal(t, "File", schemaRef(r.RequestBody),
			"%s JSON body must be the parser return type, not Aux/Options metadata", key)
		plain := bodyForContentType(r.RequestBody, "text/plain")
		require.NotNil(t, plain, key)
		require.Equal(t, "string", schemaType(plain),
			"%s text/plain must stay a raw string, not the reader constructor type", key)
	}

	parse := got["POST /parse"]
	require.NotNil(t, parse.RequestBody)
	require.Equal(t, "application/json", parse.RequestBody.ContentType)
	require.Equal(t, "File", schemaRef(parse.RequestBody))
}

const issue144RawReaderCtorSrc = `package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type File struct {
	ID string ` + "`json:\"id\"`" + `
}
type fileReader struct {
	inner io.Reader
}

func charsetNewReader(r io.Reader, contentType string) io.Reader { return r }

func (fileReader) NewReader(r io.Reader) io.Reader { return charsetNewReader(r, "text/plain") }

func NewReader(r io.Reader) *fileReader {
	var wrap fileReader
	return &fileReader{inner: wrap.NewReader(r)}
}

func (fileReader) Read() (File, error) { return File{}, nil }

func FileFromJSONWith(bs []byte) (*File, error) {
	type Aux struct {
		Skip bool ` + "`json:\"skip\"`" + `
	}
	var aux Aux
	if err := json.Unmarshal(bs, &aux); err != nil {
		return nil, err
	}
	var f File
	if err := json.NewDecoder(bytes.NewReader(bs)).Decode(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

func createFile(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if json.Valid(bs) {
		f, err := FileFromJSONWith(bs)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(f)
		return
	}
	f, err := NewReader(bytes.NewReader(bs)).Read()
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /files/{fileID}", createFile)
	m.HandleFunc("POST /files/{fileID}/new", createFile)
}
`

func TestExtract_Issue144RawReaderCtorKeepsTextPlain(t *testing.T) {
	spec := extractStdlibSrc(t, issue144RawReaderCtorSrc)
	got := indexRoutes(spec)

	for _, key := range []string{"POST /files/{fileID}", "POST /files/{fileID}/new"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		require.Equal(t, "File", schemaRef(r.RequestBody),
			"%s JSON body must be File, not Aux or fileReader", key)
		plain := bodyForContentType(r.RequestBody, "text/plain")
		require.NotNil(t, plain, key)
		require.Equal(t, "string", schemaType(plain),
			"%s raw NewReader must not become the constructor struct", key)
		require.Empty(t, schemaRef(plain), key)
	}
}

func bodyForContentType(body *extract.Body, ct string) *extract.Body {
	if body == nil {
		return nil
	}
	if body.ContentType == ct {
		return body
	}
	for _, alt := range body.Alternates {
		if alt != nil && alt.ContentType == ct {
			return alt
		}
	}
	return nil
}

func schemaType(body *extract.Body) string {
	if body == nil || body.Schema == nil {
		return ""
	}
	return body.Schema.Type
}

const issue144ShimParserSrc = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type File struct {
	ID      string  ` + "`json:\"id\"`" + `
	Batches []Batch ` + "`json:\"batches\"`" + `
}
type Batch struct {
	Name string ` + "`json:\"name\"`" + `
	SEC  string ` + "`json:\"sec\"`" + `
}
type Aux struct {
	Skip bool ` + "`json:\"skip\"`" + `
}

func FileFromJSON(bs []byte) (*File, error) {
	var aux Aux
	if err := json.Unmarshal(bs, &aux); err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(bs, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func createBatch(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(body, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	shim := fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, body)
	f, err := FileFromJSON([]byte(shim))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func createBatchShimOnly(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	shim := fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, body)
	f, err := FileFromJSON([]byte(shim))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /files/{fileID}/batches", createBatch)
	m.HandleFunc("POST /files/{fileID}/batches/shim", createBatchShimOnly)
}
`

func TestExtract_Issue144ShimParserKeepsBatch(t *testing.T) {
	spec := extractStdlibSrc(t, issue144ShimParserSrc)
	got := indexRoutes(spec)

	batch := got["POST /files/{fileID}/batches"]
	require.NotNil(t, batch.RequestBody)
	require.Equal(t, "Batch", schemaRef(batch.RequestBody),
		"FileFromJSON of a sprintf shim must not replace the Batch payload")

	shimOnly := got["POST /files/{fileID}/batches/shim"]
	require.NotNil(t, shimOnly.RequestBody)
	require.NotEqual(t, "File", schemaRef(shimOnly.RequestBody),
		"parser return type is not the request body when the bytes are wrapped")
}

const issue144EmptyFileSrc = `package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
)

type AssetReq struct {
	Source string ` + "`json:\"source\"`" + `
	Href   string ` + "`json:\"href\"`" + `
	Extra  bool   ` + "`json:\"extra\"`" + `
}

func openTempAsset(r *http.Request) (*os.File, bool, error) {
	var req AssetReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		return nil, false, err
	}
	f, err := os.CreateTemp("", "asset")
	return f, req.Extra, err
}

func stream(w http.ResponseWriter, r *http.Request) {
	f, _, err := openTempAsset(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f != nil {
		_ = f.Close()
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /assets/import", stream)
}
`

func TestExtract_Issue144HelperFileDoesNotReplaceJSON(t *testing.T) {
	spec := extractStdlibSrc(t, issue144EmptyFileSrc)
	got := indexRoutes(spec)

	stream := got["POST /assets/import"]
	require.NotNil(t, stream.RequestBody)
	require.Equal(t, "AssetReq", schemaRef(stream.RequestBody),
		"a helper returning *os.File must not replace the JSON request type")
	sch := bodySchema(spec, stream.RequestBody)
	require.NotNil(t, sch)
	require.ElementsMatch(t, []string{"source", "href", "extra"}, bodyPropNames(sch))
}

const issue144HeaderJSONSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Payload struct {
	Title string ` + "`json:\"title\"`" + `
	Body  string ` + "`json:\"body\"`" + `
}
type Action struct {
	Label string ` + "`json:\"label\"`" + `
}

func parseActionsFromJSON(s string) ([]Action, error) {
	var actions []Action
	if err := json.Unmarshal([]byte(s), &actions); err != nil {
		return nil, err
	}
	return actions, nil
}

func publish(w http.ResponseWriter, r *http.Request) {
	var req Payload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, _ = parseActionsFromJSON(r.Header.Get("X-Actions"))
	json.NewEncoder(w).Encode(req)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /{topic}", publish)
}
`

func TestExtract_Issue144HeaderJSONIsNotRequestBody(t *testing.T) {
	spec := extractStdlibSrc(t, issue144HeaderJSONSrc)
	got := indexRoutes(spec)

	pub := got["POST /{topic}"]
	require.NotNil(t, pub.RequestBody)
	require.Equal(t, "Payload", schemaRef(pub.RequestBody),
		"JSON unmarshaled from a header string is not the request body")
}

const issue144ShimHelperReturnSrc = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type File struct {
	ID      string  ` + "`json:\"id\"`" + `
	Batches []Batch ` + "`json:\"batches\"`" + `
}
type Batch struct {
	Name string ` + "`json:\"name\"`" + `
	SEC  string ` + "`json:\"sec\"`" + `
}

func FileFromJSON(bs []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(bs, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func wrapBatch(body []byte) []byte {
	return []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, body))
}

func createBatch(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(body, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f, err := FileFromJSON(wrapBatch(body))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /files/{fileID}/batches", createBatch)
}
`

func TestExtract_Issue144ShimHelperReturnKeepsBatch(t *testing.T) {
	spec := extractStdlibSrc(t, issue144ShimHelperReturnSrc)
	got := indexRoutes(spec)

	batch := got["POST /files/{fileID}/batches"]
	require.NotNil(t, batch.RequestBody)
	require.Equal(t, "Batch", schemaRef(batch.RequestBody),
		"FileFromJSON of helper-returned shim bytes must not replace the Batch payload")
}

const issue144UntaggedResultSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type RemoveReq struct {
	KeepAlpha bool ` + "`json:\"keepAlpha\"`" + `
	KeepBeta  bool ` + "`json:\"keepBeta\"`" + `
}
type FlagBits struct {
	Alpha bool
	Beta  bool
}

func parseRemoveFlags(r *http.Request) (FlagBits, error) {
	var req RemoveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return FlagBits{}, err
	}
	return FlagBits{Alpha: req.KeepAlpha, Beta: req.KeepBeta}, nil
}

func remove(w http.ResponseWriter, r *http.Request) {
	parts, err := parseRemoveFlags(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = parts
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("DELETE /items/{id}", remove)
}
`

func TestExtract_Issue144UntaggedResultDoesNotReplaceJSON(t *testing.T) {
	spec := extractStdlibSrc(t, issue144UntaggedResultSrc)
	got := indexRoutes(spec)

	del := got["DELETE /items/{id}"]
	require.NotNil(t, del.RequestBody)
	require.Equal(t, "RemoveReq", schemaRef(del.RequestBody),
		"an untagged helper result is not the JSON request type")
	sch := bodySchema(spec, del.RequestBody)
	require.NotNil(t, sch)
	require.ElementsMatch(t, []string{"keepAlpha", "keepBeta"}, bodyPropNames(sch))
}

const issue144PeekMetaSrc = `package main

import (
	"encoding/json"
	"io"
	"net/http"
)

type RPCRequest struct {
	ID     string          ` + "`json:\"id\"`" + `
	Method string          ` + "`json:\"method\"`" + `
	Params json.RawMessage ` + "`json:\"params\"`" + `
}
type RPCPeek struct {
	Method string
	ID     string
}

func PeekRPCRequest(r *http.Request) (RPCPeek, []byte, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return RPCPeek{}, nil, err
	}
	var peek RPCPeek
	_ = json.Unmarshal(b, &peek)
	return peek, b, nil
}

func rpc(w http.ResponseWriter, r *http.Request) {
	_, b, err := PeekRPCRequest(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var req RPCRequest
	if err := json.Unmarshal(b, &req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(req)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /rpc", rpc)
}
`

func TestExtract_Issue144PeekMetaDoesNotReplaceJSON(t *testing.T) {
	spec := extractStdlibSrc(t, issue144PeekMetaSrc)
	got := indexRoutes(spec)

	rpc := got["POST /rpc"]
	require.NotNil(t, rpc.RequestBody)
	require.Equal(t, "RPCRequest", schemaRef(rpc.RequestBody),
		"a peek metadata struct returned by a helper is not the request body")
}

const issue144JSONNamedGenericSrc = `package main

import (
	"encoding/json"
	"io"
	"net/http"
)

type PublishMsg struct {
	Topic   string ` + "`json:\"topic\"`" + `
	Message string ` + "`json:\"message\"`" + `
}

func ReadJSONWithLimit[T any](r io.ReadCloser, limit int) (*T, error) {
	_ = limit
	var v T
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func publish(w http.ResponseWriter, r *http.Request) {
	m, err := ReadJSONWithLimit[PublishMsg](r.Body, 4096)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(m)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /", publish)
}
`

func TestExtract_Issue144JSONNamedGenericUsesReturnType(t *testing.T) {
	spec := extractStdlibSrc(t, issue144JSONNamedGenericSrc)
	got := indexRoutes(spec)

	pub := got["POST /"]
	require.NotNil(t, pub.RequestBody)
	require.Equal(t, "PublishMsg", schemaRef(pub.RequestBody),
		"a JSON-named helper decoding r.Body should describe the instantiated type")
}

const issue144PeekedMatrixSrc = `package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

type Peeked struct {
	PeekedBytes  []byte
	LimitReached bool
}

func (p *Peeked) Read(b []byte) (int, error) { return 0, io.EOF }
func (p *Peeked) Close() error               { return nil }

func Peek(r io.ReadCloser, limit int) (*Peeked, error) {
	bs, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(bs) > limit {
		bs = bs[:limit]
	}
	return &Peeked{PeekedBytes: bs}, nil
}

type MatrixReq struct {
	PushKey string ` + "`json:\"pushkey\"`" + `
	Topic   string ` + "`json:\"topic\"`" + `
}

func newRequestFromMatrixJSON(r *http.Request, limit int) (*http.Request, error) {
	body, err := Peek(r.Body, limit)
	if err != nil {
		return nil, err
	}
	var m MatrixReq
	if err := json.Unmarshal(body.PeekedBytes, &m); err != nil {
		return nil, err
	}
	return http.NewRequest(http.MethodPost, "/", io.NopCloser(bytes.NewReader(body.PeekedBytes)))
}

func notify(w http.ResponseWriter, r *http.Request) {
	nr, err := newRequestFromMatrixJSON(r, 4096)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, _ = io.Copy(io.Discard, nr.Body)
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /_matrix/push/v1/notify", notify)
}
`

func TestExtract_Issue144PeekedBytesJSONIsRequestBody(t *testing.T) {
	spec := extractStdlibSrc(t, issue144PeekedMatrixSrc)
	got := indexRoutes(spec)

	notify := got["POST /_matrix/push/v1/notify"]
	require.NotNil(t, notify.RequestBody, "JSON unmarshaled from peeked body bytes is the request body")
	require.Equal(t, "MatrixReq", schemaRef(notify.RequestBody))
}

const issue144PeekedPublishSrc = `package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type Peeked struct {
	PeekedBytes  []byte
	LimitReached bool
}

func (p *Peeked) Read(b []byte) (int, error) { return 0, io.EOF }
func (p *Peeked) Close() error               { return nil }

func Peek(r io.ReadCloser, limit int) (*Peeked, error) {
	bs, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(bs) > limit {
		bs = bs[:limit]
	}
	return &Peeked{PeekedBytes: bs}, nil
}

type Action struct {
	Label string ` + "`json:\"label\"`" + `
}
type Message struct {
	Text string ` + "`json:\"text\"`" + `
}

func parseActionsFromJSON(s string) ([]Action, error) {
	var actions []Action
	if err := json.Unmarshal([]byte(s), &actions); err != nil {
		return nil, err
	}
	return actions, nil
}

func publish(w http.ResponseWriter, r *http.Request) {
	body, err := Peek(r.Body, 4096)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	msg := strings.TrimSpace(string(body.PeekedBytes))
	_, _ = parseActionsFromJSON(r.Header.Get("X-Actions"))
	json.NewEncoder(w).Encode(Message{Text: msg})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /{topic}", publish)
	m.HandleFunc("PUT /{topic}", publish)
	m.HandleFunc("POST /{topic}/{id}", publish)
	m.HandleFunc("PUT /{topic}/{id}", publish)
	m.HandleFunc("GET /{topic}/publish", publish)
	m.HandleFunc("GET /{topic}/send", publish)
	m.HandleFunc("GET /{topic}/trigger", publish)
}
`

func TestExtract_Issue144PeekedBodyKeepsRequestBody(t *testing.T) {
	spec := extractStdlibSrc(t, issue144PeekedPublishSrc)
	got := indexRoutes(spec)

	for _, key := range []string{
		"POST /{topic}",
		"PUT /{topic}",
		"POST /{topic}/{id}",
		"PUT /{topic}/{id}",
		"GET /{topic}/publish",
		"GET /{topic}/send",
		"GET /{topic}/trigger",
	} {
		r := got[key]
		require.NotNil(t, r.RequestBody, "%s must keep a request body after peeking r.Body", key)
		require.NotEqual(t, "Action", schemaRef(r.RequestBody),
			"%s header JSON is not the request body", key)
		require.NotEqual(t, "Message", schemaRef(r.RequestBody),
			"%s response/result type is not the request body", key)
	}
}

const issue144JSONAllowEmptySrc = `package main

import (
	"encoding/json"
	"io"
	"net/http"
)

type TokenReq struct {
	Label string ` + "`json:\"label\"`" + `
}

func ReadJSONWithLimit[T any](r io.ReadCloser, limit int, allowEmpty bool) (*T, error) {
	_ = limit
	var v T
	if allowEmpty {
		bs, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		if len(bs) == 0 {
			return &v, nil
		}
		if err := json.Unmarshal(bs, &v); err != nil {
			return nil, err
		}
		return &v, nil
	}
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func issue(w http.ResponseWriter, r *http.Request) {
	m, err := ReadJSONWithLimit[TokenReq](r.Body, 4096, true)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(m)
}

func required(w http.ResponseWriter, r *http.Request) {
	m, err := ReadJSONWithLimit[TokenReq](r.Body, 4096, false)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(m)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /tokens", issue)
	m.HandleFunc("PATCH /tokens", required)
}
`

func TestExtract_Issue144JSONAllowEmptyIsOptional(t *testing.T) {
	spec := extractStdlibSrc(t, issue144JSONAllowEmptySrc)
	got := indexRoutes(spec)

	issue := got["POST /tokens"]
	require.NotNil(t, issue.RequestBody)
	require.Equal(t, "TokenReq", schemaRef(issue.RequestBody))
	require.False(t, issue.RequestBody.Required, "allowEmpty=true accepts an empty body")

	req := got["PATCH /tokens"]
	require.NotNil(t, req.RequestBody)
	require.Equal(t, "TokenReq", schemaRef(req.RequestBody))
	require.True(t, req.RequestBody.Required, "allowEmpty=false still requires the body")
}
