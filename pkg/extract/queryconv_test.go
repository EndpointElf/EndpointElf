package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMergeQueryParamSchema(t *testing.T) {
	str := &Schema{Type: "string"}
	boolean := &Schema{Type: "boolean"}
	integer := &Schema{Type: "integer"}
	number := &Schema{Type: "number"}
	arr := &Schema{Type: "array", Items: &Schema{Type: "string"}}

	require.Equal(t, "boolean", mergeQueryParamSchema(str, boolean).Type)
	require.Equal(t, "boolean", mergeQueryParamSchema(boolean, str).Type)
	require.Equal(t, "integer", mergeQueryParamSchema(str, integer).Type)
	require.Equal(t, "integer", mergeQueryParamSchema(integer, str).Type)
	require.Equal(t, "number", mergeQueryParamSchema(str, number).Type)
	require.Equal(t, "string", mergeQueryParamSchema(integer, boolean).Type)
	require.Equal(t, "string", mergeQueryParamSchema(boolean, integer).Type)
	require.Equal(t, "integer", mergeQueryParamSchema(integer, integer).Type)
	gotArr := mergeQueryParamSchema(arr, str)
	require.Equal(t, "array", gotArr.Type)
	require.Equal(t, arr.Items, gotArr.Items)
	require.Equal(t, "string", mergeQueryParamSchema(str, arr).Type)
	require.Nil(t, mergeQueryParamSchema(nil, nil))
	require.Equal(t, integer, mergeQueryParamSchema(nil, integer))
	require.Equal(t, integer, mergeQueryParamSchema(integer, nil))
}

func TestMergeQueryParamSchema_PreservesPatternBothOrders(t *testing.T) {
	const pat = `^[A-Za-z0-9]+$`

	got := mergeQueryParamSchema(&Schema{Type: "string"}, &Schema{Type: "string", Pattern: pat})
	require.Equal(t, "string", got.Type)
	require.Equal(t, pat, got.Pattern)

	kept := mergeQueryParamSchema(&Schema{Type: "string", Pattern: `^x$`}, &Schema{Type: "string", Pattern: pat})
	require.Equal(t, "string", kept.Type)
	require.Equal(t, `^x$`, kept.Pattern)

	destPat := mergeQueryParamSchema(&Schema{Type: "string", Pattern: pat, Description: "page size"}, &Schema{Type: "integer"})
	require.Equal(t, "integer", destPat.Type)
	require.Equal(t, pat, destPat.Pattern)
	require.Equal(t, "page size", destPat.Description)

	srcPat := mergeQueryParamSchema(&Schema{Type: "integer"}, &Schema{Type: "string", Pattern: pat})
	require.Equal(t, "integer", srcPat.Type)
	require.Equal(t, pat, srcPat.Pattern)

	destBool := mergeQueryParamSchema(&Schema{Type: "string", Pattern: pat}, &Schema{Type: "boolean"})
	require.Equal(t, "boolean", destBool.Type)
	require.Equal(t, pat, destBool.Pattern)

	srcBool := mergeQueryParamSchema(&Schema{Type: "boolean"}, &Schema{Type: "string", Pattern: pat})
	require.Equal(t, "boolean", srcBool.Type)
	require.Equal(t, pat, srcBool.Pattern)

	conflictDest := mergeQueryParamSchema(&Schema{Type: "integer", Pattern: pat}, &Schema{Type: "boolean"})
	require.Equal(t, "string", conflictDest.Type)
	require.Equal(t, pat, conflictDest.Pattern)
	require.True(t, conflictDest.queryConvConflict)

	conflictSrc := mergeQueryParamSchema(&Schema{Type: "integer"}, &Schema{Type: "boolean", Pattern: pat})
	require.Equal(t, "string", conflictSrc.Type)
	require.Equal(t, pat, conflictSrc.Pattern)
	require.True(t, conflictSrc.queryConvConflict)
}

func TestMergeQueryParamSchema_ConflictNotOverridden(t *testing.T) {
	conflict := mergeQueryParamSchema(&Schema{Type: "integer"}, &Schema{Type: "boolean"})
	require.Equal(t, "string", conflict.Type)
	require.True(t, conflict.queryConvConflict)

	again := mergeQueryParamSchema(conflict, &Schema{Type: "integer"})
	require.Equal(t, "string", again.Type)
	require.True(t, again.queryConvConflict)

	fromSrc := mergeQueryParamSchema(&Schema{Type: "integer"}, conflict)
	require.Equal(t, "string", fromSrc.Type)
	require.True(t, fromSrc.queryConvConflict)

	plain := mergeQueryParamSchema(conflict, &Schema{Type: "string"})
	require.Equal(t, "string", plain.Type)
	require.True(t, plain.queryConvConflict)
}

func TestMergeQueryParamSchema_ConflictDoesNotOverrideArray(t *testing.T) {
	const pat = `^[A-Za-z]+$`
	items := &Schema{Type: "string"}
	arr := &Schema{Type: "array", Items: items}
	conflict := mergeQueryParamSchema(&Schema{Type: "integer"}, &Schema{Type: "boolean", Pattern: pat})
	require.True(t, conflict.queryConvConflict)

	got := mergeQueryParamSchema(arr, conflict)
	require.Equal(t, "array", got.Type)
	require.Equal(t, items, got.Items)
	require.False(t, got.queryConvConflict)
	require.Equal(t, pat, got.Pattern)

	got = mergeQueryParamSchema(conflict, arr)
	require.Equal(t, "string", got.Type)
	require.True(t, got.queryConvConflict)
	require.Equal(t, pat, got.Pattern)
	require.Nil(t, got.Items)

	arrPat := &Schema{Type: "array", Items: items, Pattern: pat}
	conflictPlain := mergeQueryParamSchema(&Schema{Type: "integer"}, &Schema{Type: "boolean"})
	got = mergeQueryParamSchema(conflictPlain, arrPat)
	require.Equal(t, "string", got.Type)
	require.True(t, got.queryConvConflict)
	require.Equal(t, pat, got.Pattern)
}

func TestMergeParams_PreservesQuerySchemaPatternBothOrders(t *testing.T) {
	const pat = `^[0-9]+$`
	dst := []Param{{Name: "page", In: InQuery, Schema: &Schema{Type: "string"}}}
	src := []Param{{Name: "page", In: InQuery, Schema: &Schema{Type: "string", Pattern: pat}}}
	got := mergeParams(dst, src)
	require.Len(t, got, 1)
	require.Equal(t, "string", got[0].Schema.Type)
	require.Equal(t, pat, got[0].Schema.Pattern)

	dstInt := []Param{{Name: "page", In: InQuery, Schema: &Schema{Type: "integer"}}}
	got = mergeParams(dstInt, src)
	require.Len(t, got, 1)
	require.Equal(t, "integer", got[0].Schema.Type)
	require.Equal(t, pat, got[0].Schema.Pattern)

	dstPat := []Param{{Name: "page", In: InQuery, Schema: &Schema{Type: "string", Pattern: pat}}}
	srcInt := []Param{{Name: "page", In: InQuery, Schema: &Schema{Type: "integer"}}}
	got = mergeParams(dstPat, srcInt)
	require.Len(t, got, 1)
	require.Equal(t, "integer", got[0].Schema.Type)
	require.Equal(t, pat, got[0].Schema.Pattern)

	got = mergeParams(srcInt, dstPat)
	require.Len(t, got, 1)
	require.Equal(t, "integer", got[0].Schema.Type)
	require.Equal(t, pat, got[0].Schema.Pattern)
}

func TestMergeParamsPrefersConvertedQueryType(t *testing.T) {
	stringLimit := []Param{{Name: "limit", In: InQuery, Schema: &Schema{Type: "string"}}}
	intLimit := []Param{{Name: "limit", In: InQuery, Schema: &Schema{Type: "integer"}}}
	got := mergeParams(stringLimit, intLimit)
	require.Len(t, got, 1)
	require.Equal(t, "integer", got[0].Schema.Type)

	got = mergeParams(intLimit, stringLimit)
	require.Len(t, got, 1)
	require.Equal(t, "integer", got[0].Schema.Type)

	boolLimit := []Param{{Name: "limit", In: InQuery, Schema: &Schema{Type: "boolean"}}}
	got = mergeParams(intLimit, boolLimit)
	require.Len(t, got, 1)
	require.Equal(t, "string", got[0].Schema.Type)
	require.True(t, got[0].Schema.queryConvConflict)

	got = mergeParams(got, intLimit)
	require.Len(t, got, 1)
	require.Equal(t, "string", got[0].Schema.Type, "later integer conversion must not override a conflict")
	require.True(t, got[0].Schema.queryConvConflict)

	hdr := []Param{{Name: "X-Count", In: InHeader, Schema: &Schema{Type: "string"}}}
	hdrInt := []Param{{Name: "X-Count", In: InHeader, Schema: &Schema{Type: "integer"}}}
	got = mergeParams(hdr, hdrInt)
	require.Len(t, got, 1)
	require.Equal(t, "string", got[0].Schema.Type, "header merge keeps first schema")
}
