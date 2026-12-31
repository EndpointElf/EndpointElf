package extract_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// PR #154 CodeRabbit round 3: generic reproductions of each finding.
const pr154Round3Src = `package main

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

func mustValidate(b []byte) {
	var v Widget
	if err := json.Unmarshal(b, &v); err != nil {
		return
	}
}

func parseJSON(b []byte, rejectEmpty bool) error {
	if rejectEmpty && len(b) == 0 {
		return fmt.Errorf("empty")
	}
	var v Widget
	return json.Unmarshal(b, &v)
}

func FileFromJSON(bs []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(bs, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func wrapAndParse(b []byte) (*File, error) {
	b = []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func voidThenOpts(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	mustValidate(b)
	var opts Options
	_ = json.Unmarshal(b, &opts)
	json.NewEncoder(w).Encode(opts)
}

func voidOnly(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	mustValidate(b)
	w.WriteHeader(http.StatusOK)
}

func rejectEmptyTrue(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if err := parseJSON(b, true); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func rejectEmptyFalse(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if err := parseJSON(b, false); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func helperWrapsThenFile(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f, err := wrapAndParse(b)
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func callerWrapsThenFile(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var batch Batch
	if err := json.Unmarshal(b, &batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	shim := []byte(fmt.Sprintf(` + "`" + `{"id":"shim","batches":[%s]}` + "`" + `, b))
	f, err := FileFromJSON(shim)
	if err != nil || f == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(batch)
}

func directFileFromJSON(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f, err := FileFromJSON(b)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	json.NewEncoder(w).Encode(f)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /void-then-opts", voidThenOpts)
	m.HandleFunc("POST /void-only", voidOnly)
	m.HandleFunc("POST /reject-empty-true", rejectEmptyTrue)
	m.HandleFunc("POST /reject-empty-false", rejectEmptyFalse)
	m.HandleFunc("POST /helper-wraps", helperWrapsThenFile)
	m.HandleFunc("POST /caller-wraps", callerWrapsThenFile)
	m.HandleFunc("POST /direct-file", directFileFromJSON)
}
`

func TestExtract_PR154ReviewRound3(t *testing.T) {
	spec := extractStdlibSrc(t, pr154Round3Src)
	got := indexRoutes(spec)

	voidThen := got["POST /void-then-opts"]
	require.NotNil(t, voidThen.RequestBody)
	require.Equal(t, "Widget", schemaRef(voidThen.RequestBody),
		"a void mustValidate helper must keep its checked Widget over a later discarded Options decode")
	require.True(t, voidThen.RequestBody.Required)

	voidOnly := got["POST /void-only"]
	require.NotNil(t, voidOnly.RequestBody)
	require.Equal(t, "Widget", schemaRef(voidOnly.RequestBody),
		"discarding a void helper's nonexistent results must not make its checked decode optional")
	require.True(t, voidOnly.RequestBody.Required)

	rejectTrue := got["POST /reject-empty-true"]
	require.NotNil(t, rejectTrue.RequestBody)
	require.Equal(t, "Widget", schemaRef(rejectTrue.RequestBody))
	require.True(t, rejectTrue.RequestBody.Required,
		"rejectEmpty=true is not permission to accept an empty body")

	rejectFalse := got["POST /reject-empty-false"]
	require.NotNil(t, rejectFalse.RequestBody)
	require.Equal(t, "Widget", schemaRef(rejectFalse.RequestBody))
	require.True(t, rejectFalse.RequestBody.Required,
		"a caller that checks parseJSON still requires the body when rejectEmpty=false")

	helperWraps := got["POST /helper-wraps"]
	require.NotNil(t, helperWraps.RequestBody)
	require.Equal(t, "Batch", schemaRef(helperWraps.RequestBody),
		"a helper that wraps the body then unmarshals File must not outrank a checked Batch decode")

	callerWraps := got["POST /caller-wraps"]
	require.NotNil(t, callerWraps.RequestBody)
	require.Equal(t, "Batch", schemaRef(callerWraps.RequestBody),
		"FileFromJSON of caller-wrapped bytes must not replace the Batch payload")

	direct := got["POST /direct-file"]
	require.NotNil(t, direct.RequestBody)
	require.Equal(t, "File", schemaRef(direct.RequestBody),
		"FileFromJSON of the original body still describes File")
	require.True(t, direct.RequestBody.Required)
}
