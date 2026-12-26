package extract_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestExtract_GinIssue83ReviewRound2(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound2(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound2(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound2(t, spec)
}

func assertIssue83ReviewRound2(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("neg-local-status", func(t *testing.T) {
		// Finding 1: -http.StatusOK must not use the spelling-only status fallback
		// when http is a local struct with StatusOK = 7.
		negLocal := responseByStatus(got["GET /neg-local-status"], http.StatusOK)
		require.NotNil(t, negLocal)
		require.NotNil(t, negLocal.Body)
		require.Equal(t, map[string]any{"ok": true}, negLocal.Body.Example)
	})

	t.Run("shadow-nil", func(t *testing.T) {
		// Finding 2: const nil = "value" is a string, not JSON null.
		shadow := responseByStatus(got["GET /shadow-nil"], http.StatusOK)
		require.NotNil(t, shadow)
		require.NotNil(t, shadow.Body)
		require.Equal(t, map[string]any{"data": "value", "name": "x"}, shadow.Body.Example)

		shadowStruct := responseByStatus(got["GET /shadow-nil-struct"], http.StatusOK)
		require.NotNil(t, shadowStruct)
		require.NotNil(t, shadowStruct.Body)
		require.Equal(t, map[string]any{"data": "value", "name": "x"}, shadowStruct.Body.Example)
	})

	t.Run("null-list", func(t *testing.T) {
		// Finding 3: keep literal nil list elements at their positions.
		nullList := responseByStatus(got["GET /null-list"], http.StatusOK)
		require.NotNil(t, nullList)
		require.NotNil(t, nullList.Body)
		require.Equal(t, map[string]any{"tags": []any{1, nil, "a"}}, nullList.Body.Example)

		keyed := responseByStatus(got["GET /null-list-keyed"], http.StatusOK)
		require.NotNil(t, keyed)
		require.NotNil(t, keyed.Body)
		require.Equal(t, []any{nil, nil, nil}, keyed.Body.Example)
	})

	t.Run("omitempty", func(t *testing.T) {
		// Finding 4: omitempty / omitzero omit nil pointer fields.
		omit := responseByStatus(got["GET /null-omit"], http.StatusOK)
		require.NotNil(t, omit)
		require.NotNil(t, omit.Body)
		require.Equal(t, map[string]any{"name": "x"}, omit.Body.Example)

		omitzero := responseByStatus(got["GET /null-omitzero"], http.StatusOK)
		require.NotNil(t, omitzero)
		require.NotNil(t, omitzero.Body)
		require.Equal(t, map[string]any{"name": "x"}, omitzero.Body.Example)
	})

	t.Run("ptr-child", func(t *testing.T) {
		// Finding 5: omit null when the emitted schema is a non-nullable $ref.
		ptrMap := responseByStatus(got["GET /ptr-child-map"], http.StatusOK)
		require.NotNil(t, ptrMap)
		require.NotNil(t, ptrMap.Body)
		require.Nil(t, ptrMap.Body.Example)

		ptrMixed := responseByStatus(got["GET /ptr-child-map-mixed"], http.StatusOK)
		require.NotNil(t, ptrMixed)
		require.NotNil(t, ptrMixed.Body)
		require.Equal(t, map[string]any{"ok": map[string]any{"x": 1}}, ptrMixed.Body.Example)

		ptrField := responseByStatus(got["GET /ptr-child-field"], http.StatusOK)
		require.NotNil(t, ptrField)
		require.NotNil(t, ptrField.Body)
		require.Nil(t, ptrField.Body.Example, "nil *Child cannot be emitted as null against a non-nullable $ref; remaining fields miss required child")

		ptrSlice := responseByStatus(got["GET /ptr-child-slice"], http.StatusOK)
		require.NotNil(t, ptrSlice)
		require.NotNil(t, ptrSlice.Body)
		// nil *Child cannot be JSON null against a non-nullable $ref. Skipping
		// it would shift later positions, so the enclosing list is omitted
		// (same as the keyed []*Child{2: nil} path).
		requireAbsentExample(t, ptrSlice.Body)

		child := responseByStatus(got["GET /child"], http.StatusOK)
		require.NotNil(t, child)
		require.NotNil(t, child.Body)
		require.Equal(t, "Child", child.Body.Schema.Ref)
		require.Equal(t, map[string]any{"x": 1}, child.Body.Example)
		require.NotNil(t, spec.Schemas["Child"])
		require.False(t, spec.Schemas["Child"].Nullable, "non-pointer Child must stay non-nullable")
	})

	t.Run("named-any", func(t *testing.T) {
		// Finding 6: null against a $ref to a nullable component must keep the example.
		namedAny := responseByStatus(got["GET /named-any"], http.StatusOK)
		require.NotNil(t, namedAny)
		require.NotNil(t, namedAny.Body)
		require.Equal(t, map[string]any{"data": nil, "name": "x"}, namedAny.Body.Example)
		require.NotNil(t, spec.Schemas["Value"])
		require.True(t, spec.Schemas["Value"].Nullable)

		namedPtr := responseByStatus(got["GET /named-any-ptr"], http.StatusOK)
		require.NotNil(t, namedPtr)
		require.NotNil(t, namedPtr.Body)
		require.Equal(t, map[string]any{"data": nil}, namedPtr.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound3(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound3(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound3(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound3(t, spec)
}

func assertIssue83ReviewRound3(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("local-ident-status", func(t *testing.T) {
		// Finding 1: local identifiers must not use the spelling-only
		// httpStatusByName fallback. StatusOK := 7 is omitted; a true
		// const and -http.StatusOK still evaluate.
		local := responseByStatus(got["GET /local-ident"], http.StatusOK)
		require.NotNil(t, local)
		require.NotNil(t, local.Body)
		require.Equal(t, map[string]any{"ok": true}, local.Body.Example)

		negLocal := responseByStatus(got["GET /neg-local-ident"], http.StatusOK)
		require.NotNil(t, negLocal)
		require.NotNil(t, negLocal.Body)
		require.Equal(t, map[string]any{"ok": true}, negLocal.Body.Example)

		constLocal := responseByStatus(got["GET /const-local-ident"], http.StatusOK)
		require.NotNil(t, constLocal)
		require.NotNil(t, constLocal.Body)
		require.Equal(t, map[string]any{"n": 7, "ok": true}, constLocal.Body.Example)

		negHTTP := responseByStatus(got["GET /neg-http-status"], http.StatusOK)
		require.NotNil(t, negHTTP)
		require.NotNil(t, negHTTP.Body)
		require.Equal(t, map[string]any{"n": -http.StatusOK, "ok": true}, negHTTP.Body.Example)

		// Round 2: -http.StatusOK where http is a local struct is not a
		// compile-time constant, so the key stays omitted.
		negStruct := responseByStatus(got["GET /neg-local-status"], http.StatusOK)
		require.NotNil(t, negStruct)
		require.NotNil(t, negStruct.Body)
		require.Equal(t, map[string]any{"ok": true}, negStruct.Body.Example)

		negUint8 := responseByStatus(got["GET /neg-uint8"], http.StatusOK)
		require.NotNil(t, negUint8)
		require.NotNil(t, negUint8.Body)
		require.Equal(t, map[string]any{"n": 255}, negUint8.Body.Example)
	})

	t.Run("nested-ptr-null", func(t *testing.T) {
		// Finding 2: unwrap unnamed pointers so nil **Child is omitted
		// like nil *Child. Nested pointers to a named empty interface
		// stay null because that component is nullable.
		ptrPtr := responseByStatus(got["GET /ptr-ptr-child-map"], http.StatusOK)
		require.NotNil(t, ptrPtr)
		require.NotNil(t, ptrPtr.Body)
		require.Nil(t, ptrPtr.Body.Example)

		namedPtr := responseByStatus(got["GET /ptr-ptr-named-any"], http.StatusOK)
		require.NotNil(t, namedPtr)
		require.NotNil(t, namedPtr.Body)
		require.Equal(t, map[string]any{"data": nil}, namedPtr.Body.Example)
		require.NotNil(t, spec.Schemas["Value"])
		require.True(t, spec.Schemas["Value"].Nullable)
	})

	t.Run("keyed-list", func(t *testing.T) {
		// Finding 3: keyed composite literals keep implicit positions.
		keyed := responseByStatus(got["GET /null-list-keyed"], http.StatusOK)
		require.NotNil(t, keyed)
		require.NotNil(t, keyed.Body)
		require.Equal(t, []any{nil, nil, nil}, keyed.Body.Example)

		arr := responseByStatus(got["GET /keyed-array"], http.StatusOK)
		require.NotNil(t, arr)
		require.NotNil(t, arr.Body)
		require.Equal(t, []any{"", "", "c", ""}, arr.Body.Example)

		structs := responseByStatus(got["GET /keyed-struct-slice"], http.StatusOK)
		require.NotNil(t, structs)
		require.NotNil(t, structs.Body)
		require.Equal(t, []any{
			map[string]any{"x": 1},
			map[string]any{"x": 0},
			map[string]any{"x": 0},
			map[string]any{"x": 4},
		}, structs.Body.Example)

		order := responseByStatus(got["GET /keyed-out-of-order"], http.StatusOK)
		require.NotNil(t, order)
		require.NotNil(t, order.Body)
		require.Equal(t, []any{0, 2, 0, 5}, order.Body.Example)

		// []*Child{2: nil} cannot emit null against a non-nullable $ref
		// and cannot fill gaps with a non-null zero, so the example is
		// omitted rather than truncated.
		ptrChild := responseByStatus(got["GET /keyed-ptr-child"], http.StatusOK)
		require.NotNil(t, ptrChild)
		requireAbsentExample(t, ptrChild.Body)

		inMap := responseByStatus(got["GET /keyed-in-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"tags": []any{nil, nil, nil}}, inMap.Body.Example)

		constIdx := responseByStatus(got["GET /keyed-const-index"], http.StatusOK)
		require.NotNil(t, constIdx)
		require.NotNil(t, constIdx.Body)
		require.Equal(t, []any{nil, nil, nil}, constIdx.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound4(t *testing.T) {
	spec := mustExtractWithin(t, "gin/issue83", extract.Options{Engine: "gin"}, 10*time.Second, "huge sparse/array examples must be omitted without expanding")
	assertIssue83ReviewRound4(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound4(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/issue83", extract.Options{Engine: "stdlib"}, 10*time.Second, "huge sparse/array examples must be omitted without expanding")
	assertIssue83ReviewRound4(t, spec)
}

func assertIssue83ReviewRound4(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("huge-examples", func(t *testing.T) {
		// Finding 1: sparse literals and large/nested fixed arrays must not
		// allocate; the example is omitted (untyped nil, not example: []).
		yaml := marshalSpecYAML(t, spec)
		for _, path := range []string{"/huge-sparse", "/huge-array", "/huge-nested", "/huge-in-map", "/keyed-ptr-child"} {
			resp := responseByStatus(got["GET "+path], http.StatusOK)
			require.NotNil(t, resp, path)
			requireAbsentExample(t, resp.Body)
			requireYAMLPathOmitsEmptyArrayExample(t, yaml, path)
		}

		// Sparse indexes beyond maxExampleNodes fail the shared budget, so
		// the enclosing map is omitted rather than emitting {"ok": true}.
		mixed := responseByStatus(got["GET /huge-in-map-mixed"], http.StatusOK)
		require.NotNil(t, mixed)
		require.NotNil(t, mixed.Body)
		requireAbsentExample(t, mixed.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/huge-in-map-mixed")

		empty := responseByStatus(got["GET /empty-list"], http.StatusOK)
		require.NotNil(t, empty)
		require.NotNil(t, empty.Body)
		require.Equal(t, []any{}, empty.Body.Example)
		require.Contains(t, openAPIPathYAML(yaml, "/empty-list"), "example: []")

		// Small keyed literals still expand implicit zeros.
		keyed := responseByStatus(got["GET /null-list-keyed"], http.StatusOK)
		require.NotNil(t, keyed)
		require.NotNil(t, keyed.Body)
		require.Equal(t, []any{nil, nil, nil}, keyed.Body.Example)
	})

	t.Run("unsigned-local", func(t *testing.T) {
		// Finding 2: unsigned evaluation must not use evalInt's spelling
		// fallback. -uint8(StatusOK) with StatusOK := 7 is omitted, not 56.
		local := responseByStatus(got["GET /neg-local-uint8"], http.StatusOK)
		require.NotNil(t, local)
		require.NotNil(t, local.Body)
		require.Equal(t, map[string]any{"ok": true}, local.Body.Example)

		constLocal := responseByStatus(got["GET /neg-const-uint8"], http.StatusOK)
		require.NotNil(t, constLocal)
		require.NotNil(t, constLocal.Body)
		require.Equal(t, map[string]any{"n": 7, "ok": true}, constLocal.Body.Example)

		negHTTP := responseByStatus(got["GET /neg-http-uint8"], http.StatusOK)
		require.NotNil(t, negHTTP)
		require.NotNil(t, negHTTP.Body)
		require.Equal(t, map[string]any{"n": 200, "ok": true}, negHTTP.Body.Example)

		negUint8 := responseByStatus(got["GET /neg-uint8"], http.StatusOK)
		require.NotNil(t, negUint8)
		require.NotNil(t, negUint8.Body)
		require.Equal(t, map[string]any{"n": 255}, negUint8.Body.Example)
	})

	t.Run("omitempty-type", func(t *testing.T) {
		// Finding 3: omitempty follows encoding/json emptiness, so zero
		// structs and non-zero-length arrays stay. omitzero still drops any
		// zero, including arrays.
		omitArr := responseByStatus(got["GET /keyed-omit-arr"], http.StatusOK)
		require.NotNil(t, omitArr)
		require.NotNil(t, omitArr.Body)
		require.Equal(t, []any{
			map[string]any{"n": 0, "a": []any{0}},
			map[string]any{"n": 1, "a": []any{7}},
		}, omitArr.Body.Example)

		omitStruct := responseByStatus(got["GET /keyed-omit-struct"], http.StatusOK)
		require.NotNil(t, omitStruct)
		require.NotNil(t, omitStruct.Body)
		require.Equal(t, []any{
			map[string]any{"n": 0, "inner": map[string]any{"x": 0}},
			map[string]any{"n": 1, "inner": map[string]any{"x": 2}},
		}, omitStruct.Body.Example)

		omitZero := responseByStatus(got["GET /keyed-omit-zero-arr"], http.StatusOK)
		require.NotNil(t, omitZero)
		require.NotNil(t, omitZero.Body)
		require.Equal(t, []any{
			map[string]any{"n": 0},
			map[string]any{"n": 1, "a": []any{7}},
		}, omitZero.Body.Example)

		omitSlice := responseByStatus(got["GET /keyed-omit-slice"], http.StatusOK)
		require.NotNil(t, omitSlice)
		require.NotNil(t, omitSlice.Body)
		require.Equal(t, []any{
			map[string]any{"n": 0},
			map[string]any{"n": 1, "s": []any{7}},
		}, omitSlice.Body.Example)

		namedArr := responseByStatus(got["GET /keyed-omit-named-arr"], http.StatusOK)
		require.NotNil(t, namedArr)
		require.NotNil(t, namedArr.Body)
		require.Equal(t, []any{
			map[string]any{"n": 0, "a": []any{0}},
			map[string]any{"n": 1, "a": []any{7}},
		}, namedArr.Body.Example)

		namedInt := responseByStatus(got["GET /keyed-omit-named-int"], http.StatusOK)
		require.NotNil(t, namedInt)
		require.NotNil(t, namedInt.Body)
		require.Equal(t, []any{
			map[string]any{"x": 0},
			map[string]any{"x": 1},
		}, namedInt.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound5(t *testing.T) {
	spec := mustExtractWithin(t, "gin/issue83", extract.Options{Engine: "gin"}, 10*time.Second, "container-only nested empty structs must be omitted without expanding")
	assertIssue83ReviewRound5(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound5(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/issue83", extract.Options{Engine: "stdlib"}, 10*time.Second, "container-only nested empty structs must be omitted without expanding")
	assertIssue83ReviewRound5(t, spec)
}

func assertIssue83ReviewRound5(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	yaml := marshalSpecYAML(t, spec)

	t.Run("container-budget", func(t *testing.T) {
		// Finding 1: nested arrays of empty structs count against the node
		// budget. A gap-filled [][16]^4 Empty exceeds 1024 nodes and is
		// omitted (untyped nil, not example: []). A small nested type stays.
		huge := responseByStatus(got["GET /huge-empty-structs"], http.StatusOK)
		require.NotNil(t, huge)
		requireAbsentExample(t, huge.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/huge-empty-structs")

		small := responseByStatus(got["GET /small-empty-structs"], http.StatusOK)
		require.NotNil(t, small)
		require.NotNil(t, small.Body)
		require.Equal(t, []any{
			[]any{map[string]any{}, map[string]any{}},
			[]any{map[string]any{}, map[string]any{}},
		}, small.Body.Example)
	})

	t.Run("empty-array-literal", func(t *testing.T) {
		// Finding 2: [4]int{} JSON-encodes as [0,0,0,0], including when nested
		// in a map. []int{} and [0]int{} stay []. A huge empty fixed array is
		// omitted rather than allocated.
		arr := responseByStatus(got["GET /empty-array"], http.StatusOK)
		require.NotNil(t, arr)
		require.NotNil(t, arr.Body)
		require.Equal(t, []any{0, 0, 0, 0}, arr.Body.Example)

		inMap := responseByStatus(got["GET /empty-array-in-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"a": []any{0, 0, 0, 0}}, inMap.Body.Example)

		empty := responseByStatus(got["GET /empty-list"], http.StatusOK)
		require.NotNil(t, empty)
		require.NotNil(t, empty.Body)
		require.Equal(t, []any{}, empty.Body.Example)
		require.Contains(t, openAPIPathYAML(yaml, "/empty-list"), "example: []")

		zero := responseByStatus(got["GET /zero-array"], http.StatusOK)
		require.NotNil(t, zero)
		require.NotNil(t, zero.Body)
		require.Equal(t, []any{}, zero.Body.Example)
		require.Contains(t, openAPIPathYAML(yaml, "/zero-array"), "example: []")

		huge := responseByStatus(got["GET /huge-empty-array"], http.StatusOK)
		require.NotNil(t, huge)
		requireAbsentExample(t, huge.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/huge-empty-array")
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound6(t *testing.T) {
	spec := mustExtractWithin(t, "gin/issue83", extract.Options{Engine: "gin"}, 10*time.Second, "shared example budget must omit oversized nested arrays without expanding")
	assertIssue83ReviewRound6(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound6(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/issue83", extract.Options{Engine: "stdlib"}, 10*time.Second, "shared example budget must omit oversized nested arrays without expanding")
	assertIssue83ReviewRound6(t, spec)
}

func assertIssue83ReviewRound6(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	yaml := marshalSpecYAML(t, spec)

	t.Run("array-budget", func(t *testing.T) {
		// Finding 1: a scalar array charges one node for the container, then
		// each element. Standalone [N]int{} costs N+1, so [1023]int{} is
		// emitted and [1024]int{} is omitted.
		//
		// A gap-filled []OmitArrN{1:{}} fills the omitempty non-zero-length
		// array in both the gap and the explicit {} (2N+5 nodes), so both
		// [1020]int and [1021]int exceed the 1024 budget and omit. [600]int
		// in both elements is also over budget and omits.
		arr1023 := responseByStatus(got["GET /zero-arr-1023"], http.StatusOK)
		require.NotNil(t, arr1023)
		requireZeroIntArrayExample(t, arr1023.Body, 1023)

		arr1024 := responseByStatus(got["GET /zero-arr-1024"], http.StatusOK)
		require.NotNil(t, arr1024)
		requireAbsentExample(t, arr1024.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/zero-arr-1024")

		omit1020 := responseByStatus(got["GET /omit-arr-1020"], http.StatusOK)
		require.NotNil(t, omit1020)
		requireAbsentExample(t, omit1020.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/omit-arr-1020")

		omit1021 := responseByStatus(got["GET /omit-arr-1021"], http.StatusOK)
		require.NotNil(t, omit1021)
		requireAbsentExample(t, omit1021.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/omit-arr-1021")

		omit600 := responseByStatus(got["GET /omit-arr-600"], http.StatusOK)
		require.NotNil(t, omit600)
		requireAbsentExample(t, omit600.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/omit-arr-600")
	})

	t.Run("list-shift", func(t *testing.T) {
		// Finding 2: an unrepresentable unkeyed element omits the enclosing
		// list rather than skipping and shifting later positions. Explicit
		// nil stays at its index.
		shift := responseByStatus(got["GET /list-shift"], http.StatusOK)
		require.NotNil(t, shift)
		requireAbsentExample(t, shift.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/list-shift")

		shiftNil := responseByStatus(got["GET /list-shift-nil"], http.StatusOK)
		require.NotNil(t, shiftNil)
		require.NotNil(t, shiftNil.Body)
		require.Equal(t, []any{nil, "tail"}, shiftNil.Body.Example)

		shiftSmall := responseByStatus(got["GET /list-shift-small"], http.StatusOK)
		require.NotNil(t, shiftSmall)
		require.NotNil(t, shiftSmall.Body)
		require.Equal(t, []any{[]any{0, 0, 0, 0}, "tail"}, shiftSmall.Body.Example)
	})

	t.Run("shared-budget", func(t *testing.T) {
		// Finding 3: nested empty array literals share one budget. Two
		// [600]int{} elements are 1+601+601=1203 nodes with sharing, but
		// each array alone (601) fits in 1024, so this omits only if the
		// budget is shared. Two [500]int{} elements are 1003 and stay.
		shared := responseByStatus(got["GET /shared-array-budget"], http.StatusOK)
		require.NotNil(t, shared)
		requireAbsentExample(t, shared.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/shared-array-budget")

		ok500 := responseByStatus(got["GET /shared-array-budget-ok"], http.StatusOK)
		require.NotNil(t, ok500)
		require.NotNil(t, ok500.Body)
		got500, ok := ok500.Body.Example.([]any)
		require.True(t, ok)
		require.Len(t, got500, 2)
		for i := 0; i < 2; i++ {
			arr, ok := got500[i].([]any)
			require.True(t, ok)
			require.Len(t, arr, 500)
			require.Equal(t, 0, arr[0])
			require.Equal(t, 0, arr[499])
		}
	})

	t.Run("zero-time", func(t *testing.T) {
		// Finding 4: zero time.Time is the RFC 3339 zero string, including
		// when filled by zeroJSONExampleN. time.Duration stays 0. An
		// explicit {} also keeps omitempty time.Time because it is a struct.
		zeroTime := "0001-01-01T00:00:00Z"
		arr := responseByStatus(got["GET /zero-time-array"], http.StatusOK)
		require.NotNil(t, arr)
		require.NotNil(t, arr.Body)
		require.Equal(t, []any{zeroTime, zeroTime}, arr.Body.Example)

		inMap := responseByStatus(got["GET /zero-time-in-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"t": []any{zeroTime, zeroTime}}, inMap.Body.Example)

		dur := responseByStatus(got["GET /zero-duration-in-map"], http.StatusOK)
		require.NotNil(t, dur)
		require.NotNil(t, dur.Body)
		require.Equal(t, map[string]any{"d": []any{0, 0}}, dur.Body.Example)

		gap := responseByStatus(got["GET /zero-time-gap"], http.StatusOK)
		require.NotNil(t, gap)
		require.NotNil(t, gap.Body)
		require.Equal(t, []any{
			map[string]any{"t": zeroTime},
			map[string]any{"t": zeroTime},
		}, gap.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound7(t *testing.T) {
	spec := mustExtractWithin(t, "gin/issue83", extract.Options{Engine: "gin"}, 10*time.Second, "round 7 examples must stay bounded by the shared node budget")
	assertIssue83ReviewRound7(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound7(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/issue83", extract.Options{Engine: "stdlib"}, 10*time.Second, "round 7 examples must stay bounded by the shared node budget")
	assertIssue83ReviewRound7(t, spec)
}

func assertIssue83ReviewRound7(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	yaml := marshalSpecYAML(t, spec)

	t.Run("budget-propagation", func(t *testing.T) {
		// Finding 1: converting a later map/struct field that exhausts the
		// shared budget omits the enclosing example. Skipping that field
		// would publish a partial object. An unresolved variable is still
		// dropped. Exactly 1024 nodes must still be emitted.
		skip := responseByStatus(got["GET /map-budget-skip"], http.StatusOK)
		require.NotNil(t, skip)
		requireAbsentExample(t, skip.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/map-budget-skip")

		exact := responseByStatus(got["GET /map-budget-exact"], http.StatusOK)
		require.NotNil(t, exact)
		require.NotNil(t, exact.Body)
		gotExact, ok := exact.Body.Example.(map[string]any)
		require.True(t, ok)
		a, ok := gotExact["a"].([]any)
		require.True(t, ok)
		require.Len(t, a, 1022)
		require.Equal(t, 0, a[0])
		require.Equal(t, 0, a[1021])

		unresolved := responseByStatus(got["GET /map-budget-unresolved"], http.StatusOK)
		require.NotNil(t, unresolved)
		require.NotNil(t, unresolved.Body)
		require.Equal(t, map[string]any{"ok": true, "big": []any{0, 0, 0, 0}}, unresolved.Body.Example)

		empty := responseByStatus(got["GET /struct-budget-empty"], http.StatusOK)
		require.NotNil(t, empty)
		requireAbsentExample(t, empty.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/struct-budget-empty")

		fields := responseByStatus(got["GET /struct-budget-fields"], http.StatusOK)
		require.NotNil(t, fields)
		requireAbsentExample(t, fields.Body)

		omit := responseByStatus(got["GET /struct-budget-omit"], http.StatusOK)
		require.NotNil(t, omit)
		requireAbsentExample(t, omit.Body)
	})

	t.Run("partial-array", func(t *testing.T) {
		// Finding 2: [4]int{1, 2} JSON-encodes as [1,2,0,0], including
		// nested in a map. []int{1, 2} stays [1, 2].
		arr := responseByStatus(got["GET /partial-array"], http.StatusOK)
		require.NotNil(t, arr)
		require.NotNil(t, arr.Body)
		require.Equal(t, []any{1, 2, 0, 0}, arr.Body.Example)

		inMap := responseByStatus(got["GET /partial-array-in-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"a": []any{1, 2, 0, 0}}, inMap.Body.Example)

		sl := responseByStatus(got["GET /partial-slice"], http.StatusOK)
		require.NotNil(t, sl)
		require.NotNil(t, sl.Body)
		require.Equal(t, []any{1, 2}, sl.Body.Example)
	})

	t.Run("zero-required-ptr", func(t *testing.T) {
		// Finding 3: a zero struct whose required pointer field cannot be
		// JSON null against a non-nullable $ref omits the enclosing example.
		// omitempty pointer fields stay skipped.
		ptr := responseByStatus(got["GET /zero-ptr-child-arr"], http.StatusOK)
		require.NotNil(t, ptr)
		requireAbsentExample(t, ptr.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/zero-ptr-child-arr")

		omit := responseByStatus(got["GET /zero-omit-ptr-arr"], http.StatusOK)
		require.NotNil(t, omit)
		require.NotNil(t, omit.Body)
		require.Equal(t, map[string]any{
			"p": []any{
				map[string]any{"name": ""},
				map[string]any{"name": ""},
			},
		}, omit.Body.Example)
	})

	t.Run("zero-embed", func(t *testing.T) {
		// Finding 4: untagged embedded structs flatten in zero-filled
		// elements. json:"name" embeddings stay nested.
		flat := responseByStatus(got["GET /zero-embed"], http.StatusOK)
		require.NotNil(t, flat)
		require.NotNil(t, flat.Body)
		elem := map[string]any{"x": 0, "y": "", "z": false}
		require.Equal(t, map[string]any{"o": []any{elem, elem}}, flat.Body.Example)

		tagged := responseByStatus(got["GET /zero-embed-tagged"], http.StatusOK)
		require.NotNil(t, tagged)
		require.NotNil(t, tagged.Body)
		nested := map[string]any{"inner": map[string]any{"x": 0, "y": ""}, "z": false}
		require.Equal(t, map[string]any{"o": []any{nested, nested}}, tagged.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound8(t *testing.T) {
	spec := mustExtractWithin(t, "gin/issue83", extract.Options{Engine: "gin"}, 10*time.Second, "round 8 nil-pointer and diamond embeddings must stay bounded")
	assertIssue83ReviewRound8(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound8(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/issue83", extract.Options{Engine: "stdlib"}, 10*time.Second, "round 8 nil-pointer and diamond embeddings must stay bounded")
	assertIssue83ReviewRound8(t, spec)
}

func assertIssue83ReviewRound8(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	yaml := marshalSpecYAML(t, spec)

	t.Run("nil-embed-ptr", func(t *testing.T) {
		// Finding 1: a nil embedded pointer does not promote fields.
		// type R3Node struct{ *R3Node } must not recurse; encoding/json
		// of [1]R3Node{} is [{}].
		node := responseByStatus(got["GET /r3-nil-embed-ptr"], http.StatusOK)
		require.NotNil(t, node)
		require.NotNil(t, node.Body)
		require.Equal(t, []any{map[string]any{}}, node.Body.Example)

		// Wrapped in map[string]any so finishBody does not drop the
		// example: schema flattening still treats *R3InnerP fields as
		// required, while encoding/json omits them when the pointer is nil.
		fields := responseByStatus(got["GET /r3-nil-embed-ptr-fields"], http.StatusOK)
		require.NotNil(t, fields)
		require.NotNil(t, fields.Body)
		require.Equal(t, map[string]any{"o": []any{map[string]any{"z": false}}}, fields.Body.Example)
	})

	t.Run("diamond-embed", func(t *testing.T) {
		// Finding 2: diamond embeddings visit O(2^levels) structs without
		// charging JSON field nodes. E16 must finish quickly and omit
		// rather than stack-overflow or emit a partial object.
		diamond := responseByStatus(got["GET /r3-diamond"], http.StatusOK)
		require.NotNil(t, diamond)
		requireAbsentExample(t, diamond.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/r3-diamond")
	})

	t.Run("oversized-array", func(t *testing.T) {
		// Finding 3: an oversized fixed array in a map or struct literal
		// fails the example budget so siblings are not emitted alone.
		inMap := responseByStatus(got["GET /r3-huge-arr-map"], http.StatusOK)
		require.NotNil(t, inMap)
		requireAbsentExample(t, inMap.Body)
		requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/r3-huge-arr-map")

		inStruct := responseByStatus(got["GET /r3-huge-arr-struct"], http.StatusOK)
		require.NotNil(t, inStruct)
		requireAbsentExample(t, inStruct.Body)
	})

	t.Run("embed-dominance", func(t *testing.T) {
		// Finding 4: absent-field filling flattens untagged embeddings
		// with encoding/json dominance (outer X wins).
		dom := responseByStatus(got["GET /r3-dominance"], http.StatusOK)
		require.NotNil(t, dom)
		require.NotNil(t, dom.Body)
		require.Equal(t, map[string]any{"o": map[string]any{"x": "set"}}, dom.Body.Example)
	})

	t.Run("embed-gap", func(t *testing.T) {
		// Finding 4: an explicit {} element fills promoted fields the
		// same way as a zero-value gap. Tagged embeddings stay nested.
		gap := responseByStatus(got["GET /r3-embed-gap"], http.StatusOK)
		require.NotNil(t, gap)
		require.NotNil(t, gap.Body)
		elem := map[string]any{"x": 0, "y": "", "z": false}
		require.Equal(t, []any{elem, elem}, gap.Body.Example)

		tagged := responseByStatus(got["GET /r3-embed-gap-tagged"], http.StatusOK)
		require.NotNil(t, tagged)
		require.NotNil(t, tagged.Body)
		nested := map[string]any{"inner": map[string]any{"x": 0, "y": ""}, "z": false}
		require.Equal(t, []any{nested, nested}, tagged.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound9(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound9(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound9(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound9(t, spec)
}

func assertIssue83ReviewRound9(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	yaml := marshalSpecYAML(t, spec)

	t.Run("nil-ptr-dominance", func(t *testing.T) {
		// Finding 1: nil *A still contributes promoted X at the same depth
		// as B.X, so encoding/json of [1]O{} is [{}]. The example may be
		// omitted (same-depth conflict) or [{}].
		dom := responseByStatus(got["GET /r4-nil-ptr-dom"], http.StatusOK)
		require.NotNil(t, dom)
		requireEmptyObjectListOrAbsent(t, dom.Body, 1)
		if dom.Body.Example == nil {
			requireYAMLPathOmitsEmptyArrayExample(t, yaml, "/r4-nil-ptr-dom")
		}

		inMap := responseByStatus(got["GET /r4-nil-ptr-dom-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		if inMap.Body.Example != nil {
			require.Equal(t, map[string]any{"o": []any{map[string]any{}}}, inMap.Body.Example)
		} else {
			requireAbsentExample(t, inMap.Body)
		}

		gap := responseByStatus(got["GET /r4-nil-ptr-dom-gap"], http.StatusOK)
		require.NotNil(t, gap)
		require.NotNil(t, gap.Body)
		if gap.Body.Example != nil {
			empty := map[string]any{}
			require.Equal(t, map[string]any{"o": []any{empty, empty}}, gap.Body.Example)
		} else {
			requireAbsentExample(t, gap.Body)
		}
	})

	t.Run("omitempty-literal", func(t *testing.T) {
		// Finding 2: omitempty structs and non-zero-length arrays are kept
		// in explicit {} literals, matching encoding/json.
		lit := responseByStatus(got["GET /r4-omit-struct-lit"], http.StatusOK)
		require.NotNil(t, lit)
		require.NotNil(t, lit.Body)
		require.Equal(t, map[string]any{"f": map[string]any{"s": map[string]any{"x": 0}}}, lit.Body.Example)

		stGap := responseByStatus(got["GET /r4-omit-struct-gap"], http.StatusOK)
		require.NotNil(t, stGap)
		require.NotNil(t, stGap.Body)
		elem := map[string]any{"s": map[string]any{"x": 0}}
		require.Equal(t, []any{elem, elem}, stGap.Body.Example)

		arrGap := responseByStatus(got["GET /r4-omit-arr-gap"], http.StatusOK)
		require.NotNil(t, arrGap)
		require.NotNil(t, arrGap.Body)
		arrElem := map[string]any{"a": []any{0}}
		require.Equal(t, []any{arrElem, arrElem}, arrGap.Body.Example)
	})

	t.Run("tagged-embed", func(t *testing.T) {
		// Finding 3: json:"TaggedInner" is an explicit name and stays nested.
		// The map wrapper keeps the example even if it disagreed with the schema.
		wrapped := responseByStatus(got["GET /r4-tagged-embed"], http.StatusOK)
		require.NotNil(t, wrapped)
		require.NotNil(t, wrapped.Body)
		nested := map[string]any{"TaggedInner": map[string]any{"x": 0}, "y": ""}
		require.Equal(t, map[string]any{"o": []any{nested}}, wrapped.Body.Example)

		raw := responseByStatus(got["GET /r4-tagged-embed-schema"], http.StatusOK)
		require.NotNil(t, raw)
		require.NotNil(t, raw.Body)
		require.NotNil(t, raw.Body.Schema)
		sch := raw.Body.Schema
		if sch.Type == "array" && sch.Items != nil {
			sch = sch.Items
		}
		if sch.Ref != "" {
			sch = spec.Schemas[sch.Ref]
		}
		require.NotNil(t, sch)
		names := make([]string, 0, len(sch.Properties))
		for _, p := range sch.Properties {
			names = append(names, p.Name)
		}
		require.ElementsMatch(t, []string{"TaggedInner", "y"}, names)
		require.Equal(t, []any{nested}, raw.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound10(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound10(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound10(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound10(t, spec)
}

func assertIssue83ReviewRound10(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("xml-named-embed", func(t *testing.T) {
		// Finding 1: xml:"R5Inner" on an embedded R5Inner flattens. encoding/xml
		// of R5XMLNamed{} is <R5XMLNamed></R5XMLNamed>, so the example is {}
		// rather than {"R5Inner":{}}.
		xmlNamed := responseByStatus(got["GET /r5-xml-named"], http.StatusOK)
		require.NotNil(t, xmlNamed)
		require.NotNil(t, xmlNamed.Body)
		require.Equal(t, "application/xml", xmlNamed.Body.ContentType)
		require.Equal(t, map[string]any{}, xmlNamed.Body.Example)

		// JSON control: json:"R5Inner" is an explicit name and stays nested.
		jsonNamed := responseByStatus(got["GET /r5-json-named"], http.StatusOK)
		require.NotNil(t, jsonNamed)
		require.NotNil(t, jsonNamed.Body)
		require.Equal(t, map[string]any{"R5Inner": map[string]any{"x": 0}}, jsonNamed.Body.Example)
	})

	t.Run("nil-ptr-shadow", func(t *testing.T) {
		// Finding 2: B.X at depth 1 dominates Deep.X at depth 2, and nil *B
		// makes x absent. encoding/json of [1]R5ShadowOuter{} is [{}].
		shadow := responseByStatus(got["GET /r5-nil-ptr-shadow"], http.StatusOK)
		require.NotNil(t, shadow)
		requireEmptyObjectListOrAbsent(t, shadow.Body, 1)

		inMap := responseByStatus(got["GET /r5-nil-ptr-shadow-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, inMap.Body.Example)

		rev := responseByStatus(got["GET /r5-nil-ptr-shadow-rev"], http.StatusOK)
		require.NotNil(t, rev)
		require.NotNil(t, rev.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, rev.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound11(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound11(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound11(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound11(t, spec)
}

func assertIssue83ReviewRound11(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("xml-json-rename-flatten", func(t *testing.T) {
		// Finding 1: Inner has only json:"renamed,omitempty" (no xml tag).
		// encoding/xml of R6XMLJsonRename{} is <R6XMLJsonRename><n>0</n></R6XMLJsonRename>,
		// so the XML example is {"n":0} rather than {"renamed":{},"n":0}.
		xmlNamed := responseByStatus(got["GET /r6-xml-json-rename"], http.StatusOK)
		require.NotNil(t, xmlNamed)
		require.NotNil(t, xmlNamed.Body)
		require.Equal(t, "application/xml", xmlNamed.Body.ContentType)
		require.Equal(t, map[string]any{"n": 0}, xmlNamed.Body.Example)

		// JSON control: json:"renamed,omitempty" is an explicit name and stays nested.
		jsonNamed := responseByStatus(got["GET /r6-json-rename"], http.StatusOK)
		require.NotNil(t, jsonNamed)
		require.NotNil(t, jsonNamed.Body)
		require.Equal(t, map[string]any{"renamed": map[string]any{}}, jsonNamed.Body.Example)
	})

	t.Run("omitempty-named-dominance", func(t *testing.T) {
		// Finding 2: Shallow.X json:"x,omitempty" wins over Deep.X json:"x"
		// and writes nothing. encoding/json of [1]R6OmitOuter{} is [{}].
		empty := responseByStatus(got["GET /r6-omit-empty-dom"], http.StatusOK)
		require.NotNil(t, empty)
		requireEmptyObjectListOrAbsent(t, empty.Body, 1)

		inMap := responseByStatus(got["GET /r6-omit-empty-dom-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, inMap.Body.Example)

		rev := responseByStatus(got["GET /r6-omit-empty-dom-rev"], http.StatusOK)
		require.NotNil(t, rev)
		require.NotNil(t, rev.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, rev.Body.Example)

		val := responseByStatus(got["GET /r6-omit-empty-val"], http.StatusOK)
		require.NotNil(t, val)
		require.NotNil(t, val.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, val.Body.Example)
	})

	t.Run("omitzero-named-dominance", func(t *testing.T) {
		empty := responseByStatus(got["GET /r6-omit-zero-dom"], http.StatusOK)
		require.NotNil(t, empty)
		requireEmptyObjectListOrAbsent(t, empty.Body, 1)

		inMap := responseByStatus(got["GET /r6-omit-zero-dom-map"], http.StatusOK)
		require.NotNil(t, inMap)
		require.NotNil(t, inMap.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, inMap.Body.Example)

		rev := responseByStatus(got["GET /r6-omit-zero-dom-rev"], http.StatusOK)
		require.NotNil(t, rev)
		require.NotNil(t, rev.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, rev.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound12(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound12(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound12(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound12(t, spec)
}

func assertIssue83ReviewRound12(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("xml-json-tag-fallback", func(t *testing.T) {
		// json:"renamed,omitempty" and json:"-" must not apply in XML.
		// encoding/xml of R7JSONTagOnly{} includes Renamed, Skip, and Plain.
		xmlBody := responseByStatus(got["GET /r7-xml-json-tag-fallback"], http.StatusOK)
		require.NotNil(t, xmlBody)
		require.NotNil(t, xmlBody.Body)
		require.Equal(t, "application/xml", xmlBody.Body.ContentType)
		require.Equal(t, map[string]any{"Renamed": 0, "Skip": 0, "Plain": 0}, xmlBody.Body.Example)

		// Composite-literal path: S{} inside named wrapper R7XMLWrap
		// (encoding/xml cannot marshal map[string]any).
		lit := responseByStatus(got["GET /r7-xml-json-tag-lit"], http.StatusOK)
		require.NotNil(t, lit)
		require.NotNil(t, lit.Body)
		require.Equal(t, "application/xml", lit.Body.ContentType)
		require.Equal(t, map[string]any{
			"s": map[string]any{"Renamed": 0, "Skip": 0, "Plain": 0},
		}, lit.Body.Example)

		// JSON control: omitempty drops renamed; json:"-" drops Skip.
		jsonBody := responseByStatus(got["GET /r7-json-tag-fallback"], http.StatusOK)
		require.NotNil(t, jsonBody)
		require.NotNil(t, jsonBody.Body)
		require.Equal(t, map[string]any{"Plain": 0}, jsonBody.Body.Example)
	})

	t.Run("xml-json-omit-dominance", func(t *testing.T) {
		// json:"x,omitempty" on nil *Shallow must not suppress Deep.X xml:"x".
		xmlDom := responseByStatus(got["GET /r7-xml-json-omit-dom"], http.StatusOK)
		require.NotNil(t, xmlDom)
		require.NotNil(t, xmlDom.Body)
		require.Equal(t, "application/xml", xmlDom.Body.ContentType)
		require.Equal(t, map[string]any{"x": 0}, xmlDom.Body.Example)

		// JSON control: parseFieldTag still maps xml:"x" to JSON name "x",
		// so Shallow's omitempty dominates and the zero example is {}.
		// Schema required includes "x" (Deep.X has no json omitempty), so
		// finishBody drops the example.
		jsonDom := responseByStatus(got["GET /r7-json-omit-dom"], http.StatusOK)
		require.NotNil(t, jsonDom)
		require.NotNil(t, jsonDom.Body)
		requireAbsentExample(t, jsonDom.Body)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound13(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound13(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound13(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound13(t, spec)
}

func assertIssue83ReviewRound13(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("present-embed-flatten", func(t *testing.T) {
		// Outer{Inner: Inner{X: 1}} flattens: encoding/json is {"x":1,"y":0}.
		lit := responseByStatus(got["GET /r8-embed-lit"], http.StatusOK)
		require.NotNil(t, lit)
		require.NotNil(t, lit.Body)
		require.Equal(t, map[string]any{"x": 1, "y": 0}, lit.Body.Example)

		ptr := responseByStatus(got["GET /r8-embed-ptr-lit"], http.StatusOK)
		require.NotNil(t, ptr)
		require.NotNil(t, ptr.Body)
		require.Equal(t, map[string]any{"x": 1, "y": 0}, ptr.Body.Example)

		// POuter{Inner: nil} is {}. Wrapped in map[string]any so finishBody
		// keeps the empty object against required x/y.
		nilPtr := responseByStatus(got["GET /r8-embed-ptr-nil"], http.StatusOK)
		require.NotNil(t, nilPtr)
		require.NotNil(t, nilPtr.Body)
		require.Equal(t, map[string]any{"o": map[string]any{}}, nilPtr.Body.Example)

		// json:"Inner" is an explicit name and stays nested.
		tagged := responseByStatus(got["GET /r8-embed-tagged"], http.StatusOK)
		require.NotNil(t, tagged)
		require.NotNil(t, tagged.Body)
		require.Equal(t, map[string]any{"Inner": map[string]any{"x": 1, "y": 0}}, tagged.Body.Example)
	})

	t.Run("xml-present-embed-flatten", func(t *testing.T) {
		// xml:"R8XMLInner" equals the field name, so encoding/xml inlines.
		xmlLit := responseByStatus(got["GET /r8-xml-embed-lit"], http.StatusOK)
		require.NotNil(t, xmlLit)
		require.NotNil(t, xmlLit.Body)
		require.Equal(t, "application/xml", xmlLit.Body.ContentType)
		require.Equal(t, map[string]any{"x": 1, "y": 0}, xmlLit.Body.Example)

		// JSON control: no json tag on the embed, so JSON also flattens.
		jsonLit := responseByStatus(got["GET /r8-xml-embed-json"], http.StatusOK)
		require.NotNil(t, jsonLit)
		require.NotNil(t, jsonLit.Body)
		require.Equal(t, map[string]any{"x": 1, "y": 0}, jsonLit.Body.Example)
	})

	t.Run("present-embed-outer-dominance", func(t *testing.T) {
		// Shadow{Inner: Inner{X: 1}} — outer X at depth 0 dominates Inner.X.
		shadow := responseByStatus(got["GET /r8-embed-shadow"], http.StatusOK)
		require.NotNil(t, shadow)
		require.NotNil(t, shadow.Body)
		require.Equal(t, map[string]any{"x": 0, "y": 0}, shadow.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinIssue83ReviewRound14(t *testing.T) {
	spec := mustExtract(t, "gin/issue83", extract.Options{Engine: "gin"})
	assertIssue83ReviewRound14(t, spec)
}

func TestExtract_StdlibIssue83ReviewRound14(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue83", extract.Options{Engine: "stdlib"})
	assertIssue83ReviewRound14(t, spec)
}

func assertIssue83ReviewRound14(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	t.Run("outer-resolves-promoted-conflict", func(t *testing.T) {
		// Outer{A: a, B: b, X: 3} — unresolved embeddings conflict at
		// depth 1, but outer X at depth 0 wins. encoding/json is {"x":3}.
		unresolved := responseByStatus(got["GET /r9-outer-unresolved"], http.StatusOK)
		require.NotNil(t, unresolved)
		require.NotNil(t, unresolved.Body)
		require.Equal(t, map[string]any{"x": 3}, unresolved.Body.Example)

		// Outer{A: A{}, B: B{}} — unset outer X zero-fills and dominates.
		unset := responseByStatus(got["GET /r9-outer-unset"], http.StatusOK)
		require.NotNil(t, unset)
		require.NotNil(t, unset.Body)
		require.Equal(t, map[string]any{"x": 0}, unset.Body.Example)

		// Outer2{DA: DA{}, DB: DB{}} — depth-2 promoted collision, outer X
		// still wins.
		depth2 := responseByStatus(got["GET /r9-outer2-unset"], http.StatusOK)
		require.NotNil(t, depth2)
		require.NotNil(t, depth2.Body)
		require.Equal(t, map[string]any{"x": 0}, depth2.Body.Example)

		// Genuine same-depth conflict with no shallower field stays omitted.
		conflict := responseByStatus(got["GET /r9-conflict"], http.StatusOK)
		require.NotNil(t, conflict)
		require.NotNil(t, conflict.Body)
		requireAbsentExample(t, conflict.Body)
	})

	t.Run("omitted-winner-deletes-promoted", func(t *testing.T) {
		wantY := map[string]any{"y": 2}

		emptyAfter := responseByStatus(got["GET /r9-omit-empty-after"], http.StatusOK)
		require.NotNil(t, emptyAfter)
		require.NotNil(t, emptyAfter.Body)
		require.Equal(t, wantY, emptyAfter.Body.Example)

		emptyBefore := responseByStatus(got["GET /r9-omit-empty-before"], http.StatusOK)
		require.NotNil(t, emptyBefore)
		require.NotNil(t, emptyBefore.Body)
		require.Equal(t, wantY, emptyBefore.Body.Example)

		zeroAfter := responseByStatus(got["GET /r9-omit-zero-after"], http.StatusOK)
		require.NotNil(t, zeroAfter)
		require.NotNil(t, zeroAfter.Body)
		require.Equal(t, wantY, zeroAfter.Body.Example)

		zeroBefore := responseByStatus(got["GET /r9-omit-zero-before"], http.StatusOK)
		require.NotNil(t, zeroBefore)
		require.NotNil(t, zeroBefore.Body)
		require.Equal(t, wantY, zeroBefore.Body.Example)

		nilPtr := responseByStatus(got["GET /r9-omit-nil-ptr"], http.StatusOK)
		require.NotNil(t, nilPtr)
		require.NotNil(t, nilPtr.Body)
		require.Equal(t, wantY, nilPtr.Body.Example)
	})

	assertOpenAPIValid(t, spec)
}

func requireZeroIntArrayExample(t *testing.T, body *extract.Body, n int) {
	t.Helper()
	require.NotNil(t, body)
	got, ok := body.Example.([]any)
	require.True(t, ok)
	require.Len(t, got, n)
	require.Equal(t, 0, got[0])
	require.Equal(t, 0, got[n-1])
}

func requireEmptyObjectListOrAbsent(t *testing.T, body *extract.Body, n int) {
	t.Helper()
	require.NotNil(t, body)
	if body.Example == nil {
		requireAbsentExample(t, body)
		return
	}
	got, ok := body.Example.([]any)
	require.True(t, ok)
	require.Len(t, got, n)
	empty := map[string]any{}
	for i := 0; i < n; i++ {
		require.Equal(t, empty, got[i])
	}
}

func requireAbsentExample(t *testing.T, body *extract.Body) {
	t.Helper()
	require.NotNil(t, body)
	require.True(t, body.Example == nil, "example must be untyped nil, not a typed-nil slice or map")
}

func requireYAMLPathOmitsEmptyArrayExample(t *testing.T, raw, path string) {
	t.Helper()
	block := openAPIPathYAML(raw, path)
	require.NotEmpty(t, block, "missing YAML for path %s", path)
	require.NotContains(t, block, "example: []")
}

func openAPIPathYAML(raw, path string) string {
	keys := []string{"  " + path + ":\n", "  \"" + path + "\":\n"}
	start := -1
	for _, k := range keys {
		if i := strings.Index(raw, k); i >= 0 {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	next := len(raw)
	for _, marker := range []string{"\n  /", "\n  \"/", "\ncomponents:"} {
		if i := strings.Index(raw[start+1:], marker); i >= 0 {
			if cand := start + 1 + i; cand < next {
				next = cand
			}
		}
	}
	return raw[start:next]
}

func mustExtractWithin(t *testing.T, rel string, opts extract.Options, timeout time.Duration, msg string) *extract.Spec {
	t.Helper()
	dir := testdata(t, rel)
	type outcome struct {
		spec *extract.Spec
		err  error
	}
	ch := make(chan outcome, 1)
	go func() {
		spec, err := extract.Extract([]string{dir}, opts)
		ch <- outcome{spec: spec, err: err}
	}()
	select {
	case got := <-ch:
		require.NoError(t, got.err, msg)
		require.NotNil(t, got.spec, msg)
		return got.spec
	case <-time.After(timeout):
		require.Fail(t, msg)
		return nil
	}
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
