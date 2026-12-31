package extract_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// PR #154 CodeRabbit round 4: generic reproductions of each finding.
const pr154Round4Src = `package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
)

type Widget struct {
	Title string ` + "`json:\"title\" xml:\"title\"`" + `
}
type Receipt struct {
	ID string ` + "`json:\"id\"`" + `
}
type Meta struct {
	Kind string ` + "`json:\"kind\"`" + `
}
type Options struct {
	Strict bool ` + "`json:\"strict\"`" + `
}
type File struct {
	ID string ` + "`json:\"id\"`" + `
}

func createWidget(b []byte) (*Receipt, error) {
	var w Widget
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, err
	}
	return &Receipt{ID: w.Title}, nil
}

func createWidgetReader(r io.Reader) (*Receipt, error) {
	var w Widget
	if err := json.NewDecoder(r).Decode(&w); err != nil {
		return nil, err
	}
	return &Receipt{ID: w.Title}, nil
}

func parseMeta(b []byte) (*Meta, error) {
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func decodeInto(b []byte, dst any) error {
	var opts Options
	if err := json.Unmarshal(b, &opts); err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func FileFromJSON(b []byte) (*File, error) {
	var f File
	if err := decodeInto(b, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func FileFromJSONInline(b []byte) (*File, error) {
	var opts Options
	if err := json.Unmarshal(b, &opts); err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func fromCreateWidget(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	out, err := createWidget(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(out)
}

func fromCreateWidgetReader(w http.ResponseWriter, r *http.Request) {
	out, err := createWidgetReader(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(out)
}

func widgetThenMeta(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	m, err := parseMeta(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_ = m
	json.NewEncoder(w).Encode(v)
}

func fromDelegatedFile(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f, err := FileFromJSON(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func fromInlineFile(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f, err := FileFromJSONInline(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func jsonThenXML(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var opts Options
	_ = json.Unmarshal(b, &opts)
	var v Widget
	if err := xml.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func xmlThenJSON(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var v Widget
	if err := xml.Unmarshal(b, &v); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var opts Options
	_ = json.Unmarshal(b, &opts)
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /create-widget", fromCreateWidget)
	m.HandleFunc("POST /create-widget-reader", fromCreateWidgetReader)
	m.HandleFunc("POST /widget-then-meta", widgetThenMeta)
	m.HandleFunc("POST /delegated-file", fromDelegatedFile)
	m.HandleFunc("POST /inline-file", fromInlineFile)
	m.HandleFunc("POST /json-then-xml", jsonThenXML)
	m.HandleFunc("POST /xml-then-json", xmlThenJSON)
}
`

func TestExtract_PR154ReviewRound4(t *testing.T) {
	spec := extractStdlibSrc(t, pr154Round4Src)
	got := indexRoutes(spec)

	create := got["POST /create-widget"]
	require.NotNil(t, create.RequestBody)
	require.Equal(t, "Widget", schemaRef(create.RequestBody),
		"createWidget unmarshals Widget; Receipt is the response value")
	require.True(t, create.RequestBody.Required)

	reader := got["POST /create-widget-reader"]
	require.NotNil(t, reader.RequestBody)
	require.Equal(t, "Widget", schemaRef(reader.RequestBody),
		"json.NewDecoder of r.Body still documents the decoded Widget")
	require.True(t, reader.RequestBody.Required)

	thenMeta := got["POST /widget-then-meta"]
	require.NotNil(t, thenMeta.RequestBody)
	require.Equal(t, "Widget", schemaRef(thenMeta.RequestBody),
		"a later parseMeta result must not replace a checked Widget decode")
	require.True(t, thenMeta.RequestBody.Required)

	delegated := got["POST /delegated-file"]
	require.NotNil(t, delegated.RequestBody)
	require.Equal(t, "File", schemaRef(delegated.RequestBody),
		"FileFromJSON that delegates to decodeInto must still promote File")
	require.True(t, delegated.RequestBody.Required)

	inline := got["POST /inline-file"]
	require.NotNil(t, inline.RequestBody)
	require.Equal(t, "File", schemaRef(inline.RequestBody),
		"an inline parser that returns File still describes File")
	require.True(t, inline.RequestBody.Required)

	jsonXML := got["POST /json-then-xml"]
	require.NotNil(t, jsonXML.RequestBody)
	require.True(t, jsonXML.RequestBody.Required,
		"a checked XML decode must keep the operation required after a discarded JSON decode")

	xmlJSON := got["POST /xml-then-json"]
	require.NotNil(t, xmlJSON.RequestBody)
	require.True(t, xmlJSON.RequestBody.Required,
		"a required XML decode stays required when a discarded JSON decode follows")
}
