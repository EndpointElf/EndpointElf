package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GinIssue83RateLimitGinH(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	limited := got["GET /albums"]
	tooMany := responseByStatus(limited, http.StatusTooManyRequests)
	require.NotNil(t, tooMany)
	require.NotNil(t, tooMany.Body)
	require.Equal(t, "application/json", tooMany.Body.ContentType)
	requireUnconstrainedMapSchema(t, tooMany.Body.Schema)
	require.Equal(t, map[string]any{
		"error": "rate limit exceeded",
		"code":  http.StatusTooManyRequests,
	}, tooMany.Body.Example)

	mixed := responseByStatus(got["GET /mixed"], http.StatusOK)
	require.NotNil(t, mixed)
	require.NotNil(t, mixed.Body)
	requireUnconstrainedMapSchema(t, mixed.Body.Schema)
	require.Equal(t, map[string]any{
		"msg":    "ok",
		"n":      1,
		"ok":     true,
		"off":    false,
		"nested": map[string]any{"k": "v"},
		"tags":   []any{"a", 2},
		"delta":  -3,
	}, mixed.Body.Example)

	assertOpenAPIValid(t, spec)
}

func TestExtract_StdlibIssue83MapAnyAndExamples(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	anyLit := responseByStatus(got["GET /any-map"], http.StatusOK)
	require.NotNil(t, anyLit)
	require.NotNil(t, anyLit.Body)
	requireUnconstrainedMapSchema(t, anyLit.Body.Schema)
	require.Equal(t, map[string]any{
		"error": "x",
		"code":  http.StatusTeapot,
		"n":     -1,
	}, anyLit.Body.Example)

	ifaceLit := responseByStatus(got["GET /iface-map"], http.StatusOK)
	require.NotNil(t, ifaceLit)
	require.NotNil(t, ifaceLit.Body)
	requireUnconstrainedMapSchema(t, ifaceLit.Body.Schema)
	require.Equal(t, map[string]any{"error": "x", "code": 42}, ifaceLit.Body.Example)

	named := responseByStatus(got["GET /named"], http.StatusOK)
	require.NotNil(t, named)
	require.NotNil(t, named.Body)
	requireUnconstrainedMapSchema(t, named.Body.Schema)
	require.Equal(t, map[string]any{"error": "x", "code": 1}, named.Body.Example)

	strings := responseByStatus(got["GET /strings"], http.StatusOK)
	require.NotNil(t, strings)
	require.NotNil(t, strings.Body)
	require.NotNil(t, strings.Body.Schema)
	require.Equal(t, "object", strings.Body.Schema.Type)
	require.NotNil(t, strings.Body.Schema.Additional)
	require.Equal(t, "string", strings.Body.Schema.Additional.Type)
	require.Equal(t, map[string]any{"error": "x"}, strings.Body.Example)

	ints := responseByStatus(got["GET /ints"], http.StatusOK)
	require.NotNil(t, ints)
	require.NotNil(t, ints.Body)
	require.NotNil(t, ints.Body.Schema)
	require.Equal(t, "object", ints.Body.Schema.Type)
	require.NotNil(t, ints.Body.Schema.Additional)
	require.Equal(t, "integer", ints.Body.Schema.Additional.Type)
	require.Equal(t, map[string]any{"n": 1}, ints.Body.Example)

	varMap := responseByStatus(got["GET /var"], http.StatusOK)
	require.NotNil(t, varMap)
	require.NotNil(t, varMap.Body)
	requireUnconstrainedMapSchema(t, varMap.Body.Schema)
	require.Nil(t, varMap.Body.Example)

	pt := responseByStatus(got["GET /point"], http.StatusOK)
	require.NotNil(t, pt)
	require.NotNil(t, pt.Body)
	require.Equal(t, "Point", pt.Body.Schema.Ref)
	require.Equal(t, map[string]any{
		"x":      -1,
		"y":      2,
		"method": http.MethodGet,
		"code":   http.StatusTooManyRequests,
	}, pt.Body.Example)

	dropped := responseByStatus(got["GET /drop-var"], http.StatusOK)
	require.NotNil(t, dropped)
	require.NotNil(t, dropped.Body)
	requireUnconstrainedMapSchema(t, dropped.Body.Schema)
	require.Equal(t, map[string]any{"ok": true}, dropped.Body.Example)

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound1(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	nullAny := responseByStatus(got["GET /null-any"], http.StatusOK)
	require.NotNil(t, nullAny)
	require.NotNil(t, nullAny.Body)
	requireUnconstrainedMapSchema(t, nullAny.Body.Schema)
	require.Equal(t, map[string]any{"error": "x", "data": nil}, nullAny.Body.Example)

	nullSlice := responseByStatus(got["GET /null-slice"], http.StatusOK)
	require.NotNil(t, nullSlice)
	require.NotNil(t, nullSlice.Body)
	require.Equal(t, map[string]any{"ok": []any{"a"}}, nullSlice.Body.Example)

	nullPtr := responseByStatus(got["GET /null-ptr"], http.StatusOK)
	require.NotNil(t, nullPtr)
	require.NotNil(t, nullPtr.Body)
	require.Equal(t, "NullBox", nullPtr.Body.Schema.Ref)
	require.Equal(t, map[string]any{"data": nil, "name": "x"}, nullPtr.Body.Example)

	bigUint := responseByStatus(got["GET /big-uint"], http.StatusOK)
	require.NotNil(t, bigUint)
	require.NotNil(t, bigUint.Body)
	require.Equal(t, map[string]any{
		"n":   uint64(18446744073709551615),
		"big": uint64(1 << 63),
	}, bigUint.Body.Example)

	bigUintMap := responseByStatus(got["GET /big-uint-map"], http.StatusOK)
	require.NotNil(t, bigUintMap)
	require.NotNil(t, bigUintMap.Body)
	require.Equal(t, map[string]any{"m": uint64(9223372036854775808)}, bigUintMap.Body.Example)

	float32s := responseByStatus(got["GET /float32"], http.StatusOK)
	require.NotNil(t, float32s)
	require.NotNil(t, float32s.Body)
	require.Equal(t, map[string]any{
		"x": float32(0.1),
		"y": float32(0.1),
		"z": float32(0.1),
	}, float32s.Body.Example)

	float32Map := responseByStatus(got["GET /float32-map"], http.StatusOK)
	require.NotNil(t, float32Map)
	require.NotNil(t, float32Map.Body)
	require.Equal(t, map[string]any{"x": float32(0.1)}, float32Map.Body.Example)

	negUint8 := responseByStatus(got["GET /neg-uint8"], http.StatusOK)
	require.NotNil(t, negUint8)
	require.NotNil(t, negUint8.Body)
	require.Equal(t, map[string]any{"n": 255}, negUint8.Body.Example)

	negInt8 := responseByStatus(got["GET /neg-int8"], http.StatusOK)
	require.NotNil(t, negInt8)
	require.NotNil(t, negInt8.Body)
	require.Equal(t, map[string]any{"n": -1}, negInt8.Body.Example)

	negFloat := responseByStatus(got["GET /neg-float"], http.StatusOK)
	require.NotNil(t, negFloat)
	require.NotNil(t, negFloat.Body)
	require.Equal(t, map[string]any{"half": -1.5, "n": -3}, negFloat.Body.Example)

	yaml := marshalSpecYAML(t, spec)
	require.Contains(t, yaml, "0.1")
	require.NotContains(t, yaml, "0.10000000149011612")
	require.NotContains(t, yaml, `"9223372036854775808"`)
	require.Contains(t, yaml, "18446744073709551615")
	require.Contains(t, yaml, "data: null")

	assertOpenAPIValid(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound1(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	nullAny := responseByStatus(got["GET /null-any"], http.StatusOK)
	require.NotNil(t, nullAny)
	require.NotNil(t, nullAny.Body)
	requireUnconstrainedMapSchema(t, nullAny.Body.Schema)
	require.Equal(t, map[string]any{"error": "x", "data": nil}, nullAny.Body.Example)

	nullSlice := responseByStatus(got["GET /null-slice"], http.StatusOK)
	require.NotNil(t, nullSlice)
	require.NotNil(t, nullSlice.Body)
	require.Equal(t, map[string]any{"ok": []any{"a"}}, nullSlice.Body.Example)

	nullPtr := responseByStatus(got["GET /null-ptr"], http.StatusOK)
	require.NotNil(t, nullPtr)
	require.NotNil(t, nullPtr.Body)
	require.Equal(t, "NullBox", nullPtr.Body.Schema.Ref)
	require.Equal(t, map[string]any{"data": nil, "name": "x"}, nullPtr.Body.Example)

	bigUint := responseByStatus(got["GET /big-uint"], http.StatusOK)
	require.NotNil(t, bigUint)
	require.NotNil(t, bigUint.Body)
	require.Equal(t, map[string]any{
		"n":   uint64(18446744073709551615),
		"big": uint64(1 << 63),
	}, bigUint.Body.Example)

	bigUintMap := responseByStatus(got["GET /big-uint-map"], http.StatusOK)
	require.NotNil(t, bigUintMap)
	require.NotNil(t, bigUintMap.Body)
	require.Equal(t, map[string]any{"m": uint64(9223372036854775808)}, bigUintMap.Body.Example)

	float32s := responseByStatus(got["GET /float32"], http.StatusOK)
	require.NotNil(t, float32s)
	require.NotNil(t, float32s.Body)
	require.Equal(t, map[string]any{
		"x": float32(0.1),
		"y": float32(0.1),
		"z": float32(0.1),
	}, float32s.Body.Example)

	float32Map := responseByStatus(got["GET /float32-map"], http.StatusOK)
	require.NotNil(t, float32Map)
	require.NotNil(t, float32Map.Body)
	require.Equal(t, map[string]any{"x": float32(0.1)}, float32Map.Body.Example)

	negUint8 := responseByStatus(got["GET /neg-uint8"], http.StatusOK)
	require.NotNil(t, negUint8)
	require.NotNil(t, negUint8.Body)
	require.Equal(t, map[string]any{"n": 255}, negUint8.Body.Example)

	negInt8 := responseByStatus(got["GET /neg-int8"], http.StatusOK)
	require.NotNil(t, negInt8)
	require.NotNil(t, negInt8.Body)
	require.Equal(t, map[string]any{"n": -1}, negInt8.Body.Example)

	yaml := marshalSpecYAML(t, spec)
	require.Contains(t, yaml, "0.1")
	require.NotContains(t, yaml, "0.10000000149011612")
	require.Contains(t, yaml, "18446744073709551615")
	require.Contains(t, yaml, "data: null")

	assertOpenAPIValid(t, spec)
}

func requireUnconstrainedMapSchema(t *testing.T, s *extract.Schema) {
	t.Helper()
	require.NotNil(t, s)
	require.Equal(t, "object", s.Type)
	require.Empty(t, s.Ref)
	require.NotNil(t, s.Additional, "map[string]any should set additionalProperties")
	require.Empty(t, s.Additional.Type, "empty interface values must not be {type: object}")
	require.Empty(t, s.Additional.Ref)
	require.Nil(t, s.Additional.Items)
	require.Empty(t, s.Additional.Properties)
	require.Nil(t, s.Additional.Additional)
	require.True(t, s.Additional.Nullable, "any values must accept JSON null")
}
