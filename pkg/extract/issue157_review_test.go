package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 157 CodeRabbit: generic reproductions of each body-write join finding.
const issue157ReviewSrc = `package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
)

type Reply struct {
	Result string
}

func writeJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Reply{Result: "ok"})
}

func writeXML(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml")
	xml.NewEncoder(w).Encode(Reply{Result: "ok"})
}

func optionalThenXML(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Accept") == "application/json" {
		writeJSON(w)
	}
	writeXML(w)
}

func switchThenXML(w http.ResponseWriter, r *http.Request) {
	switch r.Header.Get("Accept") {
	case "application/json":
		writeJSON(w)
	}
	writeXML(w)
}

func elseReturnThenXML(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Accept") == "application/xml" {
	} else {
		writeJSON(w)
		return
	}
	writeXML(w)
}

func forReturnThenXML(w http.ResponseWriter, r *http.Request) {
	for r.Header.Get("Accept") == "application/json" {
		writeJSON(w)
		return
	}
	writeXML(w)
}

func rangeReturnThenXML(w http.ResponseWriter, r *http.Request) {
	for range r.Header["Accept"] {
		writeJSON(w)
		return
	}
	writeXML(w)
}

func forBreakThenXML(w http.ResponseWriter, r *http.Request) {
	for r.Header.Get("Accept") == "application/json" {
		if r.Header.Get("X-Break") == "yes" {
			writeJSON(w)
			break
		}
		return
	}
	writeXML(w)
}

func htmlThenTwoJSON(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Accept") == "text/html" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>hello</p>"))
		return
	}
	writeJSON(w)
	writeJSON(w)
}

func storedThenXML(w http.ResponseWriter, r *http.Request) {
	cb := func() {
		writeJSON(w)
	}
	_ = cb
	writeXML(w)
}

func main() {
	http.HandleFunc("GET /optional", optionalThenXML)
	http.HandleFunc("GET /switch", switchThenXML)
	http.HandleFunc("GET /else-return", elseReturnThenXML)
	http.HandleFunc("GET /for-return", forReturnThenXML)
	http.HandleFunc("GET /range-return", rangeReturnThenXML)
	http.HandleFunc("GET /for-break", forBreakThenXML)
	http.HandleFunc("GET /html-twice", htmlThenTwoJSON)
	http.HandleFunc("GET /stored", storedThenXML)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue157Review_OptionalBranchThenXML(t *testing.T) {
	spec := extractStdlibSrc(t, issue157ReviewSrc)
	got := indexRoutes(spec)
	requireExclusiveJSONAndXML(t, responseByStatus(got["GET /optional"], http.StatusOK))
	requireExclusiveJSONAndXML(t, responseByStatus(got["GET /switch"], http.StatusOK))
}

func TestExtract_Issue157Review_ReturningElseThenXML(t *testing.T) {
	spec := extractStdlibSrc(t, issue157ReviewSrc)
	got := indexRoutes(spec)
	requireExclusiveJSONAndXML(t, responseByStatus(got["GET /else-return"], http.StatusOK))
}

func TestExtract_Issue157Review_LoopReturnThenXML(t *testing.T) {
	spec := extractStdlibSrc(t, issue157ReviewSrc)
	got := indexRoutes(spec)
	for _, path := range []string{"GET /for-return", "GET /range-return", "GET /for-break"} {
		require.Contains(t, got, path)
		requireExclusiveJSONAndXML(t, responseByStatus(got[path], http.StatusOK))
	}
}

func TestExtract_Issue157Review_HTMLThenTwoJSONHelpers(t *testing.T) {
	spec := extractStdlibSrc(t, issue157ReviewSrc)
	got := indexRoutes(spec)
	requireExclusiveHTMLAndJSON(t, responseByStatus(got["GET /html-twice"], http.StatusOK))
}

func TestExtract_Issue157Review_StoredLiteralThenXML(t *testing.T) {
	spec := extractStdlibSrc(t, issue157ReviewSrc)
	got := indexRoutes(spec)
	ok := responseByStatus(got["GET /stored"], http.StatusOK)
	require.NotNil(t, ok)
	xmlBody := bodyForContentType(ok.Body, "application/xml")
	require.NotNil(t, xmlBody, "uncalled JSON literal must not swallow the XML write")
	require.Equal(t, "Reply", schemaRef(xmlBody))
}

func requireExclusiveJSONAndXML(t *testing.T, resp *extract.Response) {
	t.Helper()
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	js := bodyForContentType(resp.Body, "application/json")
	xm := bodyForContentType(resp.Body, "application/xml")
	require.NotNil(t, js, "missing application/json representation")
	require.NotNil(t, xm, "missing application/xml representation")
	require.Equal(t, "Reply", schemaRef(js))
	require.Equal(t, "Reply", schemaRef(xm))
}
