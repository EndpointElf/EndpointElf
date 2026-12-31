package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GinYAMLBSONInlineEmbed(t *testing.T) {
	spec := mustExtract(t, "gin/inlineembed", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	for _, key := range []string{"POST /yaml-inline", "POST /bson-inline"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.True(t, hasProp(sch, "code"), "%s must flatten the inline Stamp field", key)
		require.False(t, hasProp(sch, "stamp"), "%s must not nest under stamp", key)
		require.False(t, hasProp(sch, "Stamp"), "%s must not nest under Stamp", key)
		require.Contains(t, sch.Required, "code", key)
	}

	for _, key := range []string{"POST /yaml-nested", "POST /bson-nested"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.True(t, hasProp(sch, "stamp"), "%s without inline nests under the lowercase name", key)
		require.False(t, hasProp(sch, "code"), "%s without inline must not flatten", key)
		require.False(t, hasProp(sch, "Stamp"), key)
	}
}
