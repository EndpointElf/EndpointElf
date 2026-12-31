package extract_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// PR #154 CodeRabbit round 2: generic reproductions of each finding.
const pr154Round2Src = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

func FileFromJSON(bs []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(bs, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func OptionsFromJSON(b []byte) (Options, error) {
	var o Options
	err := json.Unmarshal(b, &o)
	return o, err
}

func parseJSONOpts(b []byte) Options {
	var o Options
	_ = json.Unmarshal(b, &o)
	return o
}

func maybeWrap(b []byte, wrap bool) []byte {
	if wrap {
		return []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
	}
	return b
}

func splitBody(b []byte) ([]byte, []byte) {
	return b, []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
}

func optionalJSON(b []byte, allowEmpty bool) error {
	if allowEmpty && len(b) == 0 {
		return nil
	}
	var o Options
	return json.Unmarshal(b, &o)
}

func respondJSON(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool) {
	_ = r
	_ = allowEmpty
	json.NewEncoder(w).Encode(v)
}

func discardedOptsThenWidget(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	o, _ := OptionsFromJSON(b)
	_ = o
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func widgetThenDiscardedOpts(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	o, _ := OptionsFromJSON(b)
	_ = o
	json.NewEncoder(w).Encode(v)
}

func checkedOptsOnly(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	o, err := OptionsFromJSON(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(o)
}

func jsonOptsThenWidget(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	_ = parseJSONOpts(b)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func widgetThenJSONOpts(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = parseJSONOpts(b)
	json.NewEncoder(w).Encode(v)
}

func mixedReturnDirect(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	wrapped := r.URL.Query().Get("wrap") != ""
	f, err := FileFromJSON(maybeWrap(b, wrapped))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func tupleShim(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, shim := splitBody(b)
	f, err := FileFromJSON(shim)
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func widgetThenOptionalJSON(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = optionalJSON(b, true)
	json.NewEncoder(w).Encode(v)
}

func widgetThenRespondJSON(w http.ResponseWriter, r *http.Request) {
	var v Widget
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	respondJSON(w, r, v, true)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /discarded-opts-then-widget", discardedOptsThenWidget)
	m.HandleFunc("POST /widget-then-discarded-opts", widgetThenDiscardedOpts)
	m.HandleFunc("POST /checked-opts", checkedOptsOnly)
	m.HandleFunc("POST /json-opts-then-widget", jsonOptsThenWidget)
	m.HandleFunc("POST /widget-then-json-opts", widgetThenJSONOpts)
	m.HandleFunc("POST /mixed-return", mixedReturnDirect)
	m.HandleFunc("POST /tuple-shim", tupleShim)
	m.HandleFunc("POST /widget-then-optional-json", widgetThenOptionalJSON)
	m.HandleFunc("POST /widget-then-respond-json", widgetThenRespondJSON)
}
`

func TestExtract_PR154ReviewRound2(t *testing.T) {
	spec := extractStdlibSrc(t, pr154Round2Src)
	got := indexRoutes(spec)

	first := got["POST /discarded-opts-then-widget"]
	require.NotNil(t, first.RequestBody)
	require.Equal(t, "Widget", schemaRef(first.RequestBody),
		"opts, _ := OptionsFromJSON must not replace a later checked Widget")
	require.True(t, first.RequestBody.Required)

	second := got["POST /widget-then-discarded-opts"]
	require.NotNil(t, second.RequestBody)
	require.Equal(t, "Widget", schemaRef(second.RequestBody),
		"opts, _ := OptionsFromJSON after a checked Widget must not replace it")
	require.True(t, second.RequestBody.Required)

	only := got["POST /checked-opts"]
	require.NotNil(t, only.RequestBody)
	require.Equal(t, "Options", schemaRef(only.RequestBody),
		"a caller that checks OptionsFromJSON still describes Options")
	require.True(t, only.RequestBody.Required)

	jsonFirst := got["POST /json-opts-then-widget"]
	require.NotNil(t, jsonFirst.RequestBody)
	require.Equal(t, "Widget", schemaRef(jsonFirst.RequestBody),
		"JSON-named best-effort helper before a checked decode must not promote Options")
	require.True(t, jsonFirst.RequestBody.Required)

	jsonAfter := got["POST /widget-then-json-opts"]
	require.NotNil(t, jsonAfter.RequestBody)
	require.Equal(t, "Widget", schemaRef(jsonAfter.RequestBody),
		"JSON-named best-effort helper after a checked decode must not promote Options")
	require.True(t, jsonAfter.RequestBody.Required)

	mixed := got["POST /mixed-return"]
	require.NotNil(t, mixed.RequestBody)
	require.Equal(t, "Batch", schemaRef(mixed.RequestBody),
		"a helper that returns wrapped bytes on one path is not uniformly original")

	tuple := got["POST /tuple-shim"]
	require.NotNil(t, tuple.RequestBody)
	require.Equal(t, "Batch", schemaRef(tuple.RequestBody),
		"_, shim := splitBody must not copy the original body's direct flag onto shim")

	opt := got["POST /widget-then-optional-json"]
	require.NotNil(t, opt.RequestBody)
	require.Equal(t, "Widget", schemaRef(opt.RequestBody))
	require.True(t, opt.RequestBody.Required,
		"optionalJSON(b, true) must not clear an earlier checked payload's requiredness")

	respond := got["POST /widget-then-respond-json"]
	require.NotNil(t, respond.RequestBody)
	require.Equal(t, "Widget", schemaRef(respond.RequestBody))
	require.True(t, respond.RequestBody.Required,
		"a response helper that takes *http.Request must not clear request-body requiredness")
}
