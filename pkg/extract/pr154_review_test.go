package extract_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// PR #154 CodeRabbit round 1: generic reproductions of each finding.
const pr154ReviewSrc = `package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type Batch struct {
	Name string ` + "`json:\"name\"`" + `
}
type File struct {
	ID      string  ` + "`json:\"id\"`" + `
	Batches []Batch ` + "`json:\"batches\"`" + `
}
type Widget struct {
	Title string ` + "`json:\"title\"`" + `
}
type Options struct {
	Strict bool ` + "`json:\"strict\"`" + `
}
type Aux struct {
	Skip bool ` + "`json:\"skip\"`" + `
}

func FileFromJSON(bs []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(bs, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func FileFromJSONReader(r io.Reader) (*File, error) {
	var f File
	if err := json.NewDecoder(r).Decode(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

func identity(b []byte) []byte { return b }

func wrapReader(r io.Reader) io.Reader {
	b, _ := io.ReadAll(r)
	return strings.NewReader(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
}

func peekReader(r io.Reader) io.Reader {
	b, _ := io.ReadAll(r)
	return bytes.NewReader(b)
}

func parseFileMeta(b []byte) (File, string, error) {
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return File{}, "", err
	}
	return f, "ok", nil
}

func parseOpts(b []byte) Options {
	var o Options
	json.Unmarshal(b, &o)
	return o
}

type Parser struct{}

func (Parser) ReadJSON2(r io.Reader, allowEmpty bool, validate bool) (*Widget, error) {
	_ = allowEmpty
	_ = validate
	var v Widget
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func writeJSON(w http.ResponseWriter, v any, omitEmpty bool) {
	_ = omitEmpty
	json.NewEncoder(w).Encode(v)
}

func cacheDirect(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(body, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = identity(body)
	shim := []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, body))
	f, err := FileFromJSON(identity(shim))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func wrapReaderRoute(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(body, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f, err := FileFromJSONReader(wrapReader(bytes.NewReader(body)))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func peekReconstruct(w http.ResponseWriter, r *http.Request) {
	pr := peekReader(r.Body)
	var v Widget
	if err := json.NewDecoder(pr).Decode(&v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func swapAssign(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	c := b
	b = []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
	b, c = c, b
	f, err := FileFromJSON(c)
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = b
	json.NewEncoder(w).Encode(batch)
}

func losslessSelfAssign(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	b = []byte(string(b))
	f, err := FileFromJSON(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func stringMeta(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f, meta, err := parseFileMeta(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = meta
	var aux Aux
	_ = json.Unmarshal(b, &aux)
	json.NewEncoder(w).Encode(f)
}

func methodExprEmpty(w http.ResponseWriter, r *http.Request) {
	v, err := Parser.ReadJSON2(Parser{}, r.Body, false, true)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func boundMethodEmpty(w http.ResponseWriter, r *http.Request) {
	var p Parser
	v, err := p.ReadJSON2(r.Body, false, true)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func bestEffortOpts(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var widget Widget
	if err := json.Unmarshal(b, &widget); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = parseOpts(b)
	json.NewEncoder(w).Encode(widget)
}

func ignoredThenChecked(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	_ = json.Unmarshal(b, &o)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func branchDirect(w http.ResponseWriter, r *http.Request) {
	orig, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(orig, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b := []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, orig))
	if r.URL.Query().Get("orig") != "" {
		b = orig
	} else {
		f, err := FileFromJSON(b)
		if err != nil || f == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	json.NewEncoder(w).Encode(batch)
}

func writeOmitEmpty(w http.ResponseWriter, r *http.Request) {
	var v Widget
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	writeJSON(w, v, true)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /cache-direct", cacheDirect)
	m.HandleFunc("POST /wrap-reader", wrapReaderRoute)
	m.HandleFunc("POST /peek-reconstruct", peekReconstruct)
	m.HandleFunc("POST /swap-assign", swapAssign)
	m.HandleFunc("POST /lossless-self", losslessSelfAssign)
	m.HandleFunc("POST /string-meta", stringMeta)
	m.HandleFunc("POST /method-expr", methodExprEmpty)
	m.HandleFunc("POST /bound-method", boundMethodEmpty)
	m.HandleFunc("POST /best-effort", bestEffortOpts)
	m.HandleFunc("POST /ignored-then-checked", ignoredThenChecked)
	m.HandleFunc("POST /branch-direct", branchDirect)
	m.HandleFunc("POST /write-omit-empty", writeOmitEmpty)
}
`

func TestExtract_PR154ReviewRound1(t *testing.T) {
	spec := extractStdlibSrc(t, pr154ReviewSrc)
	got := indexRoutes(spec)

	cache := got["POST /cache-direct"]
	require.NotNil(t, cache.RequestBody)
	require.Equal(t, "Batch", schemaRef(cache.RequestBody),
		"unused identity(original) must not reuse its direct flag for wrapped bytes")

	wrap := got["POST /wrap-reader"]
	require.NotNil(t, wrap.RequestBody)
	require.Equal(t, "Batch", schemaRef(wrap.RequestBody),
		"a constructed wrapper reader is not original body content")

	peek := got["POST /peek-reconstruct"]
	require.NotNil(t, peek.RequestBody)
	require.Equal(t, "Widget", schemaRef(peek.RequestBody),
		"a reconstructed reader over the original document is still the payload")

	swap := got["POST /swap-assign"]
	require.NotNil(t, swap.RequestBody)
	require.Equal(t, "Batch", schemaRef(swap.RequestBody),
		"parallel swap must not mark the wrapped value direct")

	self := got["POST /lossless-self"]
	require.NotNil(t, self.RequestBody)
	require.Equal(t, "File", schemaRef(self.RequestBody),
		"lossless []byte(string(b)) must keep original-body provenance")

	meta := got["POST /string-meta"]
	require.NotNil(t, meta.RequestBody)
	require.Equal(t, "File", schemaRef(meta.RequestBody),
		"returning string metadata must not classify the helper as a peek")
	require.True(t, meta.RequestBody.Required)

	methodExpr := got["POST /method-expr"]
	require.NotNil(t, methodExpr.RequestBody)
	require.Equal(t, "Widget", schemaRef(methodExpr.RequestBody))
	require.True(t, methodExpr.RequestBody.Required,
		"method-expression allowEmpty=false must not read validate=true as empty-body")

	bound := got["POST /bound-method"]
	require.NotNil(t, bound.RequestBody)
	require.Equal(t, "Widget", schemaRef(bound.RequestBody))
	require.True(t, bound.RequestBody.Required)

	best := got["POST /best-effort"]
	require.NotNil(t, best.RequestBody)
	require.Equal(t, "Widget", schemaRef(best.RequestBody),
		"best-effort helper result must not replace a checked payload")
	require.True(t, best.RequestBody.Required)

	ignored := got["POST /ignored-then-checked"]
	require.NotNil(t, ignored.RequestBody)
	require.Equal(t, "Widget", schemaRef(ignored.RequestBody),
		"ignored Unmarshal then checked Unmarshal must keep the checked type")
	require.True(t, ignored.RequestBody.Required)

	branch := got["POST /branch-direct"]
	require.NotNil(t, branch.RequestBody)
	require.Equal(t, "Batch", schemaRef(branch.RequestBody),
		"a direct marker from one branch must not leak into the other")

	omit := got["POST /write-omit-empty"]
	require.NotNil(t, omit.RequestBody)
	require.Equal(t, "Widget", schemaRef(omit.RequestBody))
	require.True(t, omit.RequestBody.Required,
		"a response helper's omitEmpty flag must not clear request-body requiredness")
}
