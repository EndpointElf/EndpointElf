package extract_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A dedicated parser can assemble its returned document from several decoded
// sections of the original body without unmarshaling into that result type.
const pr154Round5Src = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type Aux struct {
	Skip bool ` + "`json:\"skip\"`" + `
}
type file struct {
	ID string ` + "`json:\"id\"`" + `
}
type fileHeader struct {
	Origin string ` + "`json:\"origin\"`" + `
}
type File struct {
	ID     string ` + "`json:\"id\"`" + `
	Origin string ` + "`json:\"origin\"`" + `
}
type Widget struct {
	Title string ` + "`json:\"title\"`" + `
}
type Receipt struct {
	ID string ` + "`json:\"id\"`" + `
}

func FileFromJSONWith(bs []byte) (*File, error) {
	var aux Aux
	if err := json.Unmarshal(bs, &aux); err != nil {
		return nil, err
	}
	var raw file
	if err := json.Unmarshal(bs, &raw); err != nil {
		return nil, err
	}
	var header fileHeader
	if err := json.Unmarshal(bs, &header); err != nil {
		return nil, err
	}
	return &File{ID: raw.ID, Origin: header.Origin}, nil
}

func createWidget(b []byte) (*Receipt, error) {
	var w Widget
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, err
	}
	return &Receipt{ID: w.Title}, nil
}

func createFile(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	f, err := FileFromJSONWith(bs)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func createFileNew(w http.ResponseWriter, r *http.Request) {
	createFile(w, r)
}

func createBatch(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	shim := fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, body)
	f, err := FileFromJSONWith([]byte(shim))
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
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

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /files/{fileID}", createFile)
	m.HandleFunc("POST /files/{fileID}/new", createFileNew)
	m.HandleFunc("POST /files/{fileID}/batches", createBatch)
	m.HandleFunc("POST /create-widget", fromCreateWidget)
}
`

func TestExtract_PR154SectionAssemblingParser(t *testing.T) {
	spec := extractStdlibSrc(t, pr154Round5Src)
	got := indexRoutes(spec)

	for _, key := range []string{"POST /files/{fileID}", "POST /files/{fileID}/new"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		require.Equal(t, "File", schemaRef(r.RequestBody),
			"%s parser that assembles File from decoded sections must document File", key)
		require.True(t, r.RequestBody.Required, key)
	}

	batch := got["POST /files/{fileID}/batches"]
	require.NotNil(t, batch.RequestBody)
	require.Equal(t, "Aux", schemaRef(batch.RequestBody),
		"FileFromJSONWith of wrapped shim bytes must keep the first decoded section")

	widget := got["POST /create-widget"]
	require.NotNil(t, widget.RequestBody)
	require.Equal(t, "Widget", schemaRef(widget.RequestBody),
		"a helper that converts a decoded Widget into Receipt still documents Widget")
	require.True(t, widget.RequestBody.Required)
}
