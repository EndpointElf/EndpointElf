package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue113JSONOmit(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue113", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	example := func(path string) any {
		t.Helper()
		resp := responseByStatus(got["GET "+path], http.StatusOK)
		require.NotNil(t, resp, path)
		require.NotNil(t, resp.Body, path)
		return resp.Body.Example
	}

	require.Equal(t, map[string]any{"i": 0, "n": 1}, example("/omit-iface-zero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-iface-nil"))
	require.Equal(t, map[string]any{"p": map[string]any{}, "n": 1}, example("/omit-ptr-empty"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ptr-nil"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-scalar-zero"))

	require.Equal(t, map[string]any{"n": 1}, example("/omit-both-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-both-empty-map"))

	require.Equal(t, map[string]any{"c": map[string]any{"xs": []any{}}, "n": 1}, example("/omit-struct-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-slice"))
	require.Equal(t, map[string]any{"c": map[string]any{"m": map[string]any{}}, "n": 1}, example("/omit-struct-empty-map"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-map"))
	require.Equal(t, map[string]any{"c": map[string]any{"inner": map[string]any{"xs": []any{}}}, "n": 1}, example("/omit-nested-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nested-nil-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-ptr"))
	require.Equal(t, map[string]any{"c": map[string]any{"p": map[string]any{}}, "n": 1}, example("/omit-struct-non-nil-ptr"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": 0}, "n": 1}, example("/omit-struct-iface-zero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-iface-nil"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-zero-array"))
	require.Equal(t, map[string]any{"c": map[string]any{"a": []any{1}}, "n": 1}, example("/omit-struct-nonzero-array"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-zero-time"))

	require.Equal(t, map[string]any{"n": 1}, example("/omit-iszero-value"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-iszero-ptr"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-iszero-ptr-field"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-time-zero"))
	// time.Date is unresolved by the example evaluator, so the field is
	// omitted as an unknown value rather than kept as a non-zero time.
	require.Equal(t, map[string]any{"n": 1}, example("/omit-time-nonzero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-arr-zero"))
	require.Equal(t, map[string]any{"a": []any{1, 0}, "n": 1}, example("/omit-arr-nonzero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nil-ptr-conv"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nil-ptr-conv-paren"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nil-slice-conv"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nil-map-conv"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": nil, "x": 1}, "n": 1}, example("/omit-typed-nil-iface"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nil-iface-conv"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ident-empty"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ident-empty-pkg"))
	require.Equal(t, map[string]any{"c": map[string]any{"s": "hi"}, "n": 1}, example("/omit-ident-hello"))
	require.Equal(t, map[string]any{"c": map[string]any{"s": "hi"}, "n": 1}, example("/omit-ident-hello-pkg"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-blank-positional"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-blank-keyed"))
	require.Equal(t, map[string]any{"c": map[string]any{"x": 0}, "n": 1}, example("/omit-unexported-nonzero"))

	require.Equal(t, map[string]any{"c": map[string]any{"x": 1}, "n": 1}, example("/omit-iszero-defined-bool"))
	// AliasBool = bool still implements IsZero() bool; custom IsZero cannot
	// be executed, so omitzero follows the unresolved-value policy.
	require.Equal(t, map[string]any{"n": 1}, example("/omit-iszero-alias-bool"))

	require.Equal(t, map[string]any{"n": 1}, example("/omit-ident-nil-ptr"))
	require.Equal(t, map[string]any{"c": map[string]any{"xs": []any{}}, "n": 1}, example("/omit-ident-empty-slice"))
	require.Equal(t, map[string]any{"c": map[string]any{"p": map[string]any{}}, "n": 1}, example("/omit-ident-non-nil-ptr"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ident-unresolved-int"))

	require.Equal(t, map[string]any{"c": map[string]any{}, "n": 1}, example("/omit-pos-unexported-zero-name"))
	require.Equal(t, map[string]any{"c": map[string]any{"name": "x"}, "n": 1}, example("/omit-pos-unexported-keyed"))
	require.Equal(t, map[string]any{"c": map[string]any{"a": "e", "name": "x"}, "n": 1}, example("/omit-embed-unexported-pos"))

	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-slice"))
	// Required I cannot be represented (MarshalJSON on a boxed nil slice/map,
	// or an unsupported chan/func). The example is omitted rather than
	// publishing a false JSON null.
	require.Nil(t, example("/omit-iface-nil-slice-marshaler"))
	require.Nil(t, example("/omit-iface-nil-map-marshaler"))
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-ptr-marshaler"))
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-slice-ptr-recv"))
	require.Nil(t, example("/omit-iface-nil-chan"))
	require.Nil(t, example("/omit-iface-nil-func"))

	// Instance-field selectors share one *types.Var; do not publish a
	// value from a different receiver. Package-level vars still resolve.
	require.Equal(t, map[string]any{"n": 1}, example("/omit-selector-field-receivers"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-selector-pkg-inst"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-selector-ext-inst"))
	require.Equal(t, map[string]any{"name": "frompkg", "n": 1}, example("/omit-selector-pkg-var"))

	// Following a nil initializer must keep the variable's concrete type
	// so custom marshaling is not published as JSON null.
	require.Nil(t, example("/omit-iface-nil-slice-marshaler-ident"))
	require.Nil(t, example("/omit-iface-nil-text-marshaler-ident"))
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-slice-ident"))

	require.Equal(t, map[string]any{"c": map[string]any{"i": 0}, "n": 1}, example("/omit-struct-iface-named-const"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": false}, "n": 1}, example("/omit-struct-iface-named-false"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": 0}, "n": 1}, example("/omit-struct-iface-pkg-const"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": false}, "n": 1}, example("/omit-struct-iface-pkg-false"))

	// Unmutated aggregates still resolve; mutations leave them unresolved
	// rather than publishing stale initial contents.
	require.Equal(t, map[string]any{"c": map[string]any{"x": 1}, "n": 1}, example("/omit-unmutated-struct"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-mutated-field"))
	require.Equal(t, map[string]any{"c": map[string]any{"x": 2}, "n": 1}, example("/omit-reassigned-struct"))
	require.Equal(t, map[string]any{"c": map[string]any{"x": 3}, "n": 1}, example("/omit-mut-then-reassign"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-reassign-then-mut"))
	require.Equal(t, map[string]any{"c": map[string]any{"x": 1}, "n": 1}, example("/omit-mut-after-use"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ptr-field-write"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-star-assign"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-slice-index-mut"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-map-index-mut"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-inc-member"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-addr-passed"))

	// JSON omitempty still emits "i":null for a typed nil *int boxed in any
	// (variable and conversion forms). encoding/xml omits the element, so
	// the XML examples have no i key.
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-ptr-var"))
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-ptr-conv"))
	xmlVar := responseByStatus(got["GET /omit-xml-iface-nil-ptr-var"], http.StatusOK)
	require.NotNil(t, xmlVar)
	require.NotNil(t, xmlVar.Body)
	require.Equal(t, "application/xml", xmlVar.Body.ContentType)
	require.Equal(t, map[string]any{"n": 1}, xmlVar.Body.Example)
	xmlConv := responseByStatus(got["GET /omit-xml-iface-nil-ptr-conv"], http.StatusOK)
	require.NotNil(t, xmlConv)
	require.NotNil(t, xmlConv.Body)
	require.Equal(t, "application/xml", xmlConv.Body.ContentType)
	require.Equal(t, map[string]any{"n": 1}, xmlConv.Body.Example)

	// Walking the initializer chain from an interface variable reaches the
	// concrete nil: a marshaler stays unresolved, a plain []int still
	// emits JSON null under omitempty.
	require.Nil(t, example("/omit-iface-nil-marshaler-chain"))
	require.Equal(t, map[string]any{"i": nil, "n": 1}, example("/omit-iface-nil-slice-chain"))

	// copy, delete, and clear mutate their first argument. Stale initial
	// contents must not be published. A user-defined function named
	// delete is not a builtin and leaves the map resolvable.
	require.Equal(t, map[string]any{"n": 1}, example("/omit-delete-map"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-clear-map"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-copy-slice"))
	require.Equal(t, map[string]any{"c": map[string]any{"m": map[string]any{"a": 1}}, "n": 1}, example("/omit-user-delete-map"))

	// Branch-assigned pointer: if c { p = &a } else { p = &b }; p.F = 1
	// conservatively invalidates a rather than publishing stale {f:5}.
	require.Equal(t, map[string]any{"n": 1}, example("/omit-branch-ptr-field-write"))

	assertOpenAPIValid(t, spec)
}
