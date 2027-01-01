package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 198: a custom writer constructed around the live ResponseWriter
// must record the response body, and a custom reader that actually reads
// r.Body must document a non-JSON request representation beside JSON.
const issue198Src = `package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type Doc struct {
	ID string ` + "`json:\"id\"`" + `
}

type Reader struct{ r io.Reader }

func NewReader(r io.Reader) *Reader { return &Reader{r: r} }

func (x *Reader) Read() (Doc, error) {
	b, err := io.ReadAll(x.r)
	return Doc{ID: string(b)}, err
}

type Writer struct{ w io.Writer }

func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

func (x *Writer) Write(d *Doc) error {
	_, err := io.WriteString(x.w, d.ID+"\n")
	return err
}

type BufWriter struct{ w *bufio.Writer }

func NewBufWriter(w io.Writer) *BufWriter {
	return &BufWriter{w: bufio.NewWriter(w)}
}

func (x *BufWriter) Write(d *Doc) error {
	if _, err := x.w.WriteString(d.ID); err != nil {
		return err
	}
	return x.w.Flush()
}

func GetWriter(w http.ResponseWriter, r *http.Request) *Writer {
	return NewWriter(w)
}

type Sink struct{ buf *bytes.Buffer }

func NewSink(w io.Writer) *Sink {
	return &Sink{buf: bytes.NewBuffer(nil)}
}

func (s *Sink) Write(d *Doc) error {
	_, err := io.WriteString(s.buf, d.ID)
	return err
}

type OtherReader struct{ r io.Reader }

func NewOtherReader(r io.Reader) *OtherReader {
	return &OtherReader{r: strings.NewReader("fixed")}
}

func (x *OtherReader) Read() (Doc, error) {
	b, err := io.ReadAll(x.r)
	return Doc{ID: string(b)}, err
}

func create(w http.ResponseWriter, r *http.Request) {
	var doc Doc
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		d, err := NewReader(r.Body).Read()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		doc = d
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(doc)
}

func createAssigned(w http.ResponseWriter, r *http.Request) {
	var doc Doc
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		_ = json.NewDecoder(r.Body).Decode(&doc)
	} else {
		rd := NewReader(r.Body)
		d, err := rd.Read()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		doc = d
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(doc)
}

func createForeign(w http.ResponseWriter, r *http.Request) {
	var doc Doc
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		_ = json.NewDecoder(r.Body).Decode(&doc)
	} else {
		d, err := NewOtherReader(r.Body).Read()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		doc = d
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(doc)
}

func contents(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	if err := NewWriter(w).Write(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func contentsHeader(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	if err := NewWriter(w).Write(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func contentsAssigned(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	wr := NewWriter(w)
	if err := wr.Write(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func contentsHelper(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	wr := GetWriter(w, r)
	if err := wr.Write(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func contentsBuf(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	if err := NewBufWriter(w).Write(doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func contentsSink(w http.ResponseWriter, r *http.Request) {
	doc := &Doc{ID: "abc"}
	w.Header().Set("Content-Type", "text/plain")
	_ = NewSink(w).Write(doc)
}

func jsonOnly(w http.ResponseWriter, r *http.Request) {
	var doc Doc
	_ = json.NewDecoder(r.Body).Decode(&doc)
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(doc)
}

func main() {
	http.HandleFunc("POST /docs", create)
	http.HandleFunc("POST /docs/assigned", createAssigned)
	http.HandleFunc("POST /docs/foreign", createForeign)
	http.HandleFunc("POST /docs/json", jsonOnly)
	http.HandleFunc("GET /docs/contents", contents)
	http.HandleFunc("GET /docs/contents-header", contentsHeader)
	http.HandleFunc("GET /docs/contents-assigned", contentsAssigned)
	http.HandleFunc("GET /docs/contents-helper", contentsHelper)
	http.HandleFunc("GET /docs/contents-buf", contentsBuf)
	http.HandleFunc("GET /docs/contents-sink", contentsSink)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue198WrappedWriterAndReader(t *testing.T) {
	spec := extractStdlibSrc(t, issue198Src)
	got := indexRoutes(spec)

	assertPlainOK := func(t *testing.T, route extract.Route, name string) {
		t.Helper()
		require.True(t, hasStatus(route, http.StatusOK), "%s: missing 200", name)
		resp := responseByStatus(route, http.StatusOK)
		require.NotNil(t, resp, "%s: 200 response", name)
		require.NotNil(t, resp.Body, "%s: 200 body", name)
		require.Equal(t, "text/plain", resp.Body.ContentType, "%s: 200 content type", name)
		require.Equal(t, "text/plain", contentTypeHeaderDesc(resp), "%s: Content-Type header", name)
	}

	assertPlainOK(t, got["GET /docs/contents"], "chained NewWriter(w).Write")
	assertPlainOK(t, got["GET /docs/contents-header"], "write then WriteHeader(200)")
	assertPlainOK(t, got["GET /docs/contents-assigned"], "assigned wrapper")
	assertPlainOK(t, got["GET /docs/contents-helper"], "GetWriter helper")
	assertPlainOK(t, got["GET /docs/contents-buf"], "bufio wrapper")

	sink := got["GET /docs/contents-sink"]
	if hasStatus(sink, http.StatusOK) {
		resp := responseByStatus(sink, http.StatusOK)
		if resp != nil && resp.Body != nil {
			require.NotEqual(t, "text/plain", resp.Body.ContentType,
				"private-buffer Sink must not record a text/plain response")
		}
	}

	create := got["POST /docs"]
	require.NotNil(t, create.RequestBody, "POST /docs request body")
	require.True(t, hasBodyContentType(create.RequestBody, "application/json"),
		"JSON branch must stay documented")
	require.Equal(t, "Doc", schemaRef(create.RequestBody),
		"JSON schema must stay Doc")
	require.True(t, hasBodyContentType(create.RequestBody, "text/plain"),
		"custom reader of r.Body must add a non-JSON representation")

	assigned := got["POST /docs/assigned"]
	require.NotNil(t, assigned.RequestBody)
	require.True(t, hasBodyContentType(assigned.RequestBody, "application/json"))
	require.Equal(t, "Doc", schemaRef(assigned.RequestBody))
	require.True(t, hasBodyContentType(assigned.RequestBody, "text/plain"))

	foreign := got["POST /docs/foreign"]
	require.NotNil(t, foreign.RequestBody)
	require.True(t, hasBodyContentType(foreign.RequestBody, "application/json"))
	require.Equal(t, "Doc", schemaRef(foreign.RequestBody))
	require.False(t, hasBodyContentType(foreign.RequestBody, "text/plain"),
		"reader of a private source must not document the request body as text")

	jsonOnly := got["POST /docs/json"]
	require.NotNil(t, jsonOnly.RequestBody)
	require.Equal(t, "application/json", jsonOnly.RequestBody.ContentType)
	require.Equal(t, "Doc", schemaRef(jsonOnly.RequestBody))
	require.False(t, hasBodyContentType(jsonOnly.RequestBody, "text/plain"))
}

// A helper that wraps w and forwards WriteHeader must not stamp that status
// onto every caller. Body writes through a custom writer that stores w still
// count (see TestExtract_Issue198WrappedWriterAndReader).
const issue198WrapHeaderSrc = `package main

import (
	"io"
	"net/http"
)

type cacheWriter struct{ http.ResponseWriter }

func (cw *cacheWriter) WriteHeader(code int) {
	cw.ResponseWriter.WriteHeader(code)
}

func gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Go") == "1" {
			cw := &cacheWriter{ResponseWriter: w}
			cw.Header().Set("Location", "/other")
			cw.WriteHeader(http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hello(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "ok")
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
	io.WriteString(w, "made")
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /hello", gate(http.HandlerFunc(hello)))
	mux.Handle("POST /created", gate(http.HandlerFunc(created)))
	http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue198WrapperWriteHeaderNotGlobal(t *testing.T) {
	spec := extractStdlibSrc(t, issue198WrapHeaderSrc)
	got := indexRoutes(spec)

	hello := got["GET /hello"]
	require.True(t, hasStatus(hello, http.StatusOK), "implicit 200 from the handler write")
	require.False(t, hasStatus(hello, http.StatusFound),
		"forwarded WriteHeader on an embedded ResponseWriter must not become this operation's 302")

	created := got["POST /created"]
	require.True(t, hasStatus(created, http.StatusCreated))
	require.False(t, hasStatus(created, http.StatusFound),
		"unrelated operations must not inherit a wrapper's forwarded 302")
}
