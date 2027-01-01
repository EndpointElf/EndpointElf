package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue146ReturnedPayload(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue146", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	widgets := got["GET /widgets"]
	require.True(t, hasStatus(widgets, http.StatusOK), "type-switch wrapper encodes Widget")
	require.True(t, hasStatus(widgets, http.StatusInternalServerError), "error branch writes 500")
	ok := responseByStatus(widgets, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Widget", schemaRef(ok.Body), "GET /widgets must keep the concrete Widget type")
	err500 := responseByStatus(widgets, http.StatusInternalServerError)
	require.NotNil(t, err500)
	require.NotNil(t, err500.Body)
	require.Equal(t, "text/plain", err500.Body.ContentType)

	other := got["GET /other"]
	otherOK := responseByStatus(other, http.StatusOK)
	require.NotNil(t, otherOK)
	require.NotNil(t, otherOK.Body)
	require.Equal(t, "Widget", schemaRef(otherOK.Body), "direct Encode of the returned any must stay Widget")

	gadgets := got["GET /gadgets"]
	gadgetOK := responseByStatus(gadgets, http.StatusOK)
	require.NotNil(t, gadgetOK)
	require.NotNil(t, gadgetOK.Body)
	require.Equal(t, "Gadget", schemaRef(gadgetOK.Body), "the same wrapper must not leak Widget onto /gadgets")
	require.NotEqual(t, "Widget", schemaRef(gadgetOK.Body))

	raw := got["GET /raw"]
	rawOK := responseByStatus(raw, http.StatusOK)
	require.NotNil(t, rawOK)
	require.NotEqual(t, "Widget", schemaRef(rawOK.Body), "[]byte written raw must not become Widget JSON")
	require.False(t, schemaIncludesRef(bodySchemaOf(rawOK), "Widget"))

	rawJSON := got["GET /raw-json"]
	rawJSONOK := responseByStatus(rawJSON, http.StatusOK)
	require.NotNil(t, rawJSONOK)
	require.NotNil(t, rawJSONOK.Body)
	require.NotEqual(t, "Widget", schemaRef(rawJSONOK.Body))

	unknown := got["GET /unknown"]
	unknownOK := responseByStatus(unknown, http.StatusOK)
	require.NotNil(t, unknownOK)
	require.NotEqual(t, "Widget", schemaRef(bodyOf(unknownOK)), "unresolved any stays untyped")
	require.NotEqual(t, "Gadget", schemaRef(bodyOf(unknownOK)))

	mixed := got["GET /mixed"]
	mixedOK := responseByStatus(mixed, http.StatusOK)
	require.NotNil(t, mixedOK)
	require.NotNil(t, mixedOK.Body)
	require.True(t, schemaIncludesRef(mixedOK.Body.Schema, "Widget") || schemaIncludesRef(mixedOK.Body.Schema, "Gadget"),
		"multiple concrete returns should keep a union when possible")
	if mixedOK.Body.Schema != nil && mixedOK.Body.Schema.Ref != "" {
		t.Fatalf("mixed returns must not collapse to a single ref %q", mixedOK.Body.Schema.Ref)
	}

	method := got["GET /method"]
	methodOK := responseByStatus(method, http.StatusOK)
	require.NotNil(t, methodOK)
	require.Equal(t, "Widget", schemaRef(bodyOf(methodOK)), "method values must keep Widget")

	lit := got["GET /lit"]
	litOK := responseByStatus(lit, http.StatusOK)
	require.NotNil(t, litOK)
	require.Equal(t, "Widget", schemaRef(bodyOf(litOK)), "function literals must keep Widget")
}

func bodyOf(resp *extract.Response) *extract.Body {
	if resp == nil {
		return nil
	}
	return resp.Body
}

func bodySchemaOf(resp *extract.Response) *extract.Schema {
	if resp == nil || resp.Body == nil {
		return nil
	}
	return resp.Body.Schema
}

func TestExtract_Issue146WriteJSONHelper(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"encoding/json"
	"net/http"
)

type Widget struct{ Name string }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func wrap(h func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := h(r)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, res)
	}
}

func get(r *http.Request) (any, error) { return Widget{Name: "n"}, nil }

func main() {
	http.HandleFunc("GET /widgets", wrap(get))
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	ok := responseByStatus(got["GET /widgets"], http.StatusOK)
	require.NotNil(t, ok)
	require.Equal(t, "Widget", schemaRef(bodyOf(ok)), "payload passed through a writeJSON helper must stay Widget")
}
