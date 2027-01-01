package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue135GinRenderHelpers(t *testing.T) {
	spec := mustExtract(t, "gin/issue135", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	cases := []struct {
		route       string
		status      int
		contentType string
	}{
		{"GET /cc.xml", http.StatusOK, "application/xml"},
		{"GET /cc.json", http.StatusOK, "application/json"},
		{"POST /created.xml", http.StatusCreated, "application/xml"},
		{"GET /yaml", http.StatusOK, "application/yaml"},
		{"GET /toml", http.StatusOK, "application/toml"},
		{"GET /protobuf", http.StatusOK, "application/x-protobuf"},
		{"GET /indented", http.StatusOK, "application/json"},
		{"GET /secure", http.StatusOK, "application/json"},
		{"GET /jsonp", http.StatusOK, "application/json"},
		{"GET /pure", http.StatusOK, "application/json"},
		{"GET /ascii", http.StatusOK, "application/json"},
	}
	for _, tc := range cases {
		t.Run(tc.route, func(t *testing.T) {
			require.Contains(t, got, tc.route)
			r := got[tc.route]
			resp := responseByStatus(r, tc.status)
			require.NotNil(t, resp, "missing status %d", tc.status)
			require.NotNil(t, resp.Body)
			require.Equal(t, tc.contentType, resp.Body.ContentType)
			require.Equal(t, "Project", schemaRef(resp.Body))
			require.Contains(t, spec.Schemas, "Project")
		})
	}

	jsonp := responseByStatus(got["GET /jsonp"], http.StatusOK)
	require.NotNil(t, jsonp)
	require.NotNil(t, jsonp.Body)
	require.Equal(t, "application/json", jsonp.Body.ContentType)
	require.Equal(t, "Project", schemaRef(jsonp.Body))
	require.Len(t, jsonp.Body.Alternates, 1)
	require.Equal(t, "application/javascript", jsonp.Body.Alternates[0].ContentType)
	require.Equal(t, "Project", schemaRef(jsonp.Body.Alternates[0]))

	user := got["GET /user-xml"]
	require.Contains(t, got, "GET /user-xml")
	require.True(t, hasStatus(user, http.StatusNoContent))
	require.False(t, hasStatus(user, http.StatusTeapot), "user-defined XML must not be treated as gin")
	empty := responseByStatus(user, http.StatusNoContent)
	require.NotNil(t, empty)
	if empty.Body != nil {
		require.NotEqual(t, "application/xml", empty.Body.ContentType, "user-defined XML must not set gin's XML media type")
		require.NotEqual(t, "Project", schemaRef(empty.Body))
	}

	yaml := marshalSpecYAML(t, spec)
	require.Contains(t, yaml, "/cc.xml:")
	require.Contains(t, yaml, "application/xml:")
	require.Contains(t, yaml, "#/components/schemas/Project")
	assertOpenAPIValid(t, spec)
}
