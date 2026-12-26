package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"time"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/issue113/ext"
)

type Empty struct{}

type OmitIface struct {
	I any `json:"i,omitempty"`
	N int `json:"n"`
}

type OmitPtr struct {
	P *Empty `json:"p,omitempty"`
	N int    `json:"n"`
}

type OmitScalar struct {
	X int `json:"x,omitempty"`
	N int `json:"n"`
}

type OmitBothSlice struct {
	Items []string `json:"items,omitempty,omitzero"`
	N     int      `json:"n"`
}

type OmitBothMap struct {
	M map[string]int `json:"m,omitempty,omitzero"`
	N int            `json:"n"`
}

type ChildSlice struct {
	Xs []int `json:"xs"`
}

type OmitStructSlice struct {
	C ChildSlice `json:"c,omitzero"`
	N int        `json:"n"`
}

type ChildMap struct {
	M map[string]int `json:"m"`
}

type OmitStructMap struct {
	C ChildMap `json:"c,omitzero"`
	N int      `json:"n"`
}

type InnerSlice struct {
	Xs []int `json:"xs"`
}

type NestedSlice struct {
	Inner InnerSlice `json:"inner"`
}

type OmitNested struct {
	C NestedSlice `json:"c,omitzero"`
	N int         `json:"n"`
}

type ChildPtr struct {
	P *Empty `json:"p"`
}

type OmitStructPtr struct {
	C ChildPtr `json:"c,omitzero"`
	N int      `json:"n"`
}

type ChildIface struct {
	I any `json:"i"`
}

type OmitStructIface struct {
	C ChildIface `json:"c,omitzero"`
	N int        `json:"n"`
}

type ChildArr struct {
	A [1]int `json:"a"`
}

type OmitStructArr struct {
	C ChildArr `json:"c,omitzero"`
	N int      `json:"n"`
}

type ChildTime struct {
	T time.Time `json:"t"`
}

type OmitStructTime struct {
	C ChildTime `json:"c,omitzero"`
	N int       `json:"n"`
}

type ZeroByValue struct {
	Xs []int `json:"xs"`
}

func (z ZeroByValue) IsZero() bool {
	return len(z.Xs) == 0
}

type OmitIsZeroValue struct {
	C ZeroByValue `json:"c,omitzero"`
	N int         `json:"n"`
}

type ZeroByPtr struct {
	Xs []int `json:"xs"`
}

func (z *ZeroByPtr) IsZero() bool {
	return z == nil || len(z.Xs) == 0
}

type OmitIsZeroPtr struct {
	C ZeroByPtr `json:"c,omitzero"`
	N int       `json:"n"`
}

type OmitIsZeroPtrField struct {
	C *ZeroByPtr `json:"c,omitzero"`
	N int        `json:"n"`
}

type OmitTimeField struct {
	T time.Time `json:"t,omitzero"`
	N int       `json:"n"`
}

type OmitArrField struct {
	A [2]int `json:"a,omitzero"`
	N int    `json:"n"`
}

type ChildNilConv struct {
	P *int `json:"p,omitempty"`
	X int  `json:"x"`
}

type OmitNilConv struct {
	C ChildNilConv `json:"c,omitzero"`
	N int          `json:"n"`
}

type ChildSliceConv struct {
	Xs []int `json:"xs"`
}

type OmitSliceConv struct {
	C ChildSliceConv `json:"c,omitzero"`
	N int            `json:"n"`
}

type ChildMapConv struct {
	M map[string]int `json:"m"`
}

type OmitMapConv struct {
	C ChildMapConv `json:"c,omitzero"`
	N int          `json:"n"`
}

type ChildTypedNilIface struct {
	I any `json:"i"`
	X int `json:"x"`
}

type OmitTypedNilIface struct {
	C ChildTypedNilIface `json:"c,omitzero"`
	N int                `json:"n"`
}

type ChildNilIface struct {
	I any `json:"i"`
}

type OmitNilIfaceConv struct {
	C ChildNilIface `json:"c,omitzero"`
	N int           `json:"n"`
}

type ChildStr struct {
	S string `json:"s"`
}

type OmitChildStr struct {
	C ChildStr `json:"c,omitzero"`
	N int      `json:"n"`
}

type ChildBlank struct {
	X int `json:"x"`
	_ int
}

type OmitBlank struct {
	C ChildBlank `json:"c,omitzero"`
	N int        `json:"n"`
}

type childUnexported struct {
	X int `json:"x"`
	y int
}

type OmitUnexported struct {
	C childUnexported `json:"c,omitzero"`
	N int             `json:"n"`
}

type Flag bool

type FlagT struct {
	X int `json:"x"`
}

func (f FlagT) IsZero() Flag {
	return Flag(f.X == 0)
}

type OmitFlagT struct {
	C FlagT `json:"c,omitzero"`
	N int   `json:"n"`
}

type AliasBool = bool

type AliasT struct {
	X int `json:"x"`
}

func (a AliasT) IsZero() AliasBool {
	return a.X == 0
}

type OmitAliasT struct {
	C AliasT `json:"c,omitzero"`
	N int    `json:"n"`
}

type posUnexported struct {
	y    int
	Name string `json:"name,omitzero"`
}

type OmitPosUnexported struct {
	C posUnexported `json:"c,omitzero"`
	N int           `json:"n"`
}

type unexpEmbed struct {
	A string `json:"a"`
}

type EmbedPos struct {
	unexpEmbed
	Name string `json:"name"`
}

type OmitEmbedPos struct {
	C EmbedPos `json:"c,omitzero"`
	N int      `json:"n"`
}

type ChildInt struct {
	X int `json:"x"`
}

type OmitChildInt struct {
	C ChildInt `json:"c,omitzero"`
	N int      `json:"n"`
}

type OmitIfaceReq struct {
	I any `json:"i"`
	N int `json:"n"`
}

type OmitXMLIface struct {
	I any `xml:"i,omitempty"`
	N int `xml:"n"`
}

type R4T struct {
	F int `json:"f"`
}

type R4TOuter struct {
	A R4T `json:"a,omitzero"`
	N int `json:"n"`
}

type nilJSONSlice []int

func (s nilJSONSlice) MarshalJSON() ([]byte, error) {
	return []byte(`"not-null"`), nil
}

type nilJSONMap map[string]int

func (m nilJSONMap) MarshalJSON() ([]byte, error) {
	return []byte(`"not-null"`), nil
}

type nilJSONPtr struct{}

func (p *nilJSONPtr) MarshalJSON() ([]byte, error) {
	return []byte(`"not-null"`), nil
}

type ptrRecvSlice []int

func (s *ptrRecvSlice) MarshalJSON() ([]byte, error) {
	return []byte(`"ptr"`), nil
}

type nilTextSlice []int

func (s nilTextSlice) MarshalText() ([]byte, error) {
	return []byte("not-null"), nil
}

type Named struct {
	Name string `json:"name"`
}

type NamedResult struct {
	Name string `json:"name,omitempty"`
	N    int    `json:"n"`
}

var pkgInst = Named{Name: "pkg"}

var emptyPkg = ""
var helloPkg = "hi"

func helperInt() int { return 7 }

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /omit-iface-zero", omitIfaceZero)
	mux.HandleFunc("GET /omit-iface-nil", omitIfaceNil)
	mux.HandleFunc("GET /omit-ptr-empty", omitPtrEmpty)
	mux.HandleFunc("GET /omit-ptr-nil", omitPtrNil)
	mux.HandleFunc("GET /omit-scalar-zero", omitScalarZero)
	mux.HandleFunc("GET /omit-both-empty-slice", omitBothEmptySlice)
	mux.HandleFunc("GET /omit-both-empty-map", omitBothEmptyMap)
	mux.HandleFunc("GET /omit-struct-empty-slice", omitStructEmptySlice)
	mux.HandleFunc("GET /omit-struct-nil-slice", omitStructNilSlice)
	mux.HandleFunc("GET /omit-struct-empty-map", omitStructEmptyMap)
	mux.HandleFunc("GET /omit-struct-nil-map", omitStructNilMap)
	mux.HandleFunc("GET /omit-nested-empty-slice", omitNestedEmptySlice)
	mux.HandleFunc("GET /omit-nested-nil-slice", omitNestedNilSlice)
	mux.HandleFunc("GET /omit-struct-nil-ptr", omitStructNilPtr)
	mux.HandleFunc("GET /omit-struct-non-nil-ptr", omitStructNonNilPtr)
	mux.HandleFunc("GET /omit-struct-iface-zero", omitStructIfaceZero)
	mux.HandleFunc("GET /omit-struct-iface-nil", omitStructIfaceNil)
	mux.HandleFunc("GET /omit-struct-zero-array", omitStructZeroArray)
	mux.HandleFunc("GET /omit-struct-nonzero-array", omitStructNonzeroArray)
	mux.HandleFunc("GET /omit-struct-zero-time", omitStructZeroTime)
	mux.HandleFunc("GET /omit-iszero-value", omitIsZeroValue)
	mux.HandleFunc("GET /omit-iszero-ptr", omitIsZeroPtr)
	mux.HandleFunc("GET /omit-iszero-ptr-field", omitIsZeroPtrField)
	mux.HandleFunc("GET /omit-time-zero", omitTimeZero)
	mux.HandleFunc("GET /omit-time-nonzero", omitTimeNonzero)
	mux.HandleFunc("GET /omit-arr-zero", omitArrZero)
	mux.HandleFunc("GET /omit-arr-nonzero", omitArrNonzero)
	mux.HandleFunc("GET /omit-nil-ptr-conv", omitNilPtrConv)
	mux.HandleFunc("GET /omit-nil-ptr-conv-paren", omitNilPtrConvParen)
	mux.HandleFunc("GET /omit-nil-slice-conv", omitNilSliceConv)
	mux.HandleFunc("GET /omit-nil-map-conv", omitNilMapConv)
	mux.HandleFunc("GET /omit-typed-nil-iface", omitTypedNilIface)
	mux.HandleFunc("GET /omit-nil-iface-conv", omitNilIfaceConv)
	mux.HandleFunc("GET /omit-ident-empty", omitIdentEmpty)
	mux.HandleFunc("GET /omit-ident-empty-pkg", omitIdentEmptyPkg)
	mux.HandleFunc("GET /omit-ident-hello", omitIdentHello)
	mux.HandleFunc("GET /omit-ident-hello-pkg", omitIdentHelloPkg)
	mux.HandleFunc("GET /omit-blank-positional", omitBlankPositional)
	mux.HandleFunc("GET /omit-blank-keyed", omitBlankKeyed)
	mux.HandleFunc("GET /omit-unexported-nonzero", omitUnexportedNonzero)
	mux.HandleFunc("GET /omit-iszero-defined-bool", omitIsZeroDefinedBool)
	mux.HandleFunc("GET /omit-iszero-alias-bool", omitIsZeroAliasBool)
	mux.HandleFunc("GET /omit-ident-nil-ptr", omitIdentNilPtr)
	mux.HandleFunc("GET /omit-ident-empty-slice", omitIdentEmptySlice)
	mux.HandleFunc("GET /omit-ident-non-nil-ptr", omitIdentNonNilPtr)
	mux.HandleFunc("GET /omit-ident-unresolved-int", omitIdentUnresolvedInt)
	mux.HandleFunc("GET /omit-pos-unexported-zero-name", omitPosUnexportedZeroName)
	mux.HandleFunc("GET /omit-pos-unexported-keyed", omitPosUnexportedKeyed)
	mux.HandleFunc("GET /omit-embed-unexported-pos", omitEmbedUnexportedPos)
	mux.HandleFunc("GET /omit-iface-nil-slice", omitIfaceNilSlice)
	mux.HandleFunc("GET /omit-iface-nil-slice-marshaler", omitIfaceNilSliceMarshaler)
	mux.HandleFunc("GET /omit-iface-nil-map-marshaler", omitIfaceNilMapMarshaler)
	mux.HandleFunc("GET /omit-iface-nil-ptr-marshaler", omitIfaceNilPtrMarshaler)
	mux.HandleFunc("GET /omit-iface-nil-slice-ptr-recv", omitIfaceNilSlicePtrRecv)
	mux.HandleFunc("GET /omit-iface-nil-chan", omitIfaceNilChan)
	mux.HandleFunc("GET /omit-iface-nil-func", omitIfaceNilFunc)
	mux.HandleFunc("GET /omit-selector-field-receivers", omitSelectorFieldReceivers)
	mux.HandleFunc("GET /omit-selector-pkg-inst", omitSelectorPkgInst)
	mux.HandleFunc("GET /omit-selector-ext-inst", omitSelectorExtInst)
	mux.HandleFunc("GET /omit-selector-pkg-var", omitSelectorPkgVar)
	mux.HandleFunc("GET /omit-iface-nil-slice-marshaler-ident", omitIfaceNilSliceMarshalerIdent)
	mux.HandleFunc("GET /omit-iface-nil-text-marshaler-ident", omitIfaceNilTextMarshalerIdent)
	mux.HandleFunc("GET /omit-iface-nil-slice-ident", omitIfaceNilSliceIdent)
	mux.HandleFunc("GET /omit-struct-iface-named-const", omitStructIfaceNamedConst)
	mux.HandleFunc("GET /omit-struct-iface-named-false", omitStructIfaceNamedFalse)
	mux.HandleFunc("GET /omit-struct-iface-pkg-const", omitStructIfacePkgConst)
	mux.HandleFunc("GET /omit-struct-iface-pkg-false", omitStructIfacePkgFalse)
	mux.HandleFunc("GET /omit-unmutated-struct", omitUnmutatedStruct)
	mux.HandleFunc("GET /omit-mutated-field", omitMutatedField)
	mux.HandleFunc("GET /omit-reassigned-struct", omitReassignedStruct)
	mux.HandleFunc("GET /omit-mut-then-reassign", omitMutThenReassign)
	mux.HandleFunc("GET /omit-reassign-then-mut", omitReassignThenMut)
	mux.HandleFunc("GET /omit-mut-after-use", omitMutAfterUse)
	mux.HandleFunc("GET /omit-ptr-field-write", omitPtrFieldWrite)
	mux.HandleFunc("GET /omit-star-assign", omitStarAssign)
	mux.HandleFunc("GET /omit-slice-index-mut", omitSliceIndexMut)
	mux.HandleFunc("GET /omit-map-index-mut", omitMapIndexMut)
	mux.HandleFunc("GET /omit-inc-member", omitIncMember)
	mux.HandleFunc("GET /omit-addr-passed", omitAddrPassed)
	mux.HandleFunc("GET /omit-iface-nil-ptr-var", omitIfaceNilPtrVar)
	mux.HandleFunc("GET /omit-iface-nil-ptr-conv", omitIfaceNilPtrConv)
	mux.HandleFunc("GET /omit-xml-iface-nil-ptr-var", omitXMLIfaceNilPtrVar)
	mux.HandleFunc("GET /omit-xml-iface-nil-ptr-conv", omitXMLIfaceNilPtrConv)
	mux.HandleFunc("GET /omit-iface-nil-marshaler-chain", omitIfaceNilMarshalerChain)
	mux.HandleFunc("GET /omit-iface-nil-slice-chain", omitIfaceNilSliceChain)
	mux.HandleFunc("GET /omit-delete-map", omitDeleteMap)
	mux.HandleFunc("GET /omit-clear-map", omitClearMap)
	mux.HandleFunc("GET /omit-copy-slice", omitCopySlice)
	mux.HandleFunc("GET /omit-user-delete-map", omitUserDeleteMap)
	mux.HandleFunc("GET /omit-branch-ptr-field-write", omitBranchPtrFieldWrite)
	http.ListenAndServe(":8080", mux)
}

func omitIfaceZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIface{I: 0, N: 1})
}

func omitIfaceNil(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIface{I: nil, N: 1})
}

func omitPtrEmpty(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitPtr{P: &Empty{}, N: 1})
}

func omitPtrNil(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitPtr{P: nil, N: 1})
}

func omitScalarZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitScalar{X: 0, N: 1})
}

func omitBothEmptySlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitBothSlice{Items: []string{}, N: 1})
}

func omitBothEmptyMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitBothMap{M: map[string]int{}, N: 1})
}

func omitStructEmptySlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructSlice{C: ChildSlice{Xs: []int{}}, N: 1})
}

func omitStructNilSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructSlice{C: ChildSlice{Xs: nil}, N: 1})
}

func omitStructEmptyMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: map[string]int{}}, N: 1})
}

func omitStructNilMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: nil}, N: 1})
}

func omitNestedEmptySlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitNested{C: NestedSlice{Inner: InnerSlice{Xs: []int{}}}, N: 1})
}

func omitNestedNilSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitNested{C: NestedSlice{Inner: InnerSlice{}}, N: 1})
}

func omitStructNilPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructPtr{C: ChildPtr{P: nil}, N: 1})
}

func omitStructNonNilPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructPtr{C: ChildPtr{P: &Empty{}}, N: 1})
}

func omitStructIfaceZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: 0}, N: 1})
}

func omitStructIfaceNil(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: nil}, N: 1})
}

func omitStructZeroArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructArr{C: ChildArr{A: [1]int{}}, N: 1})
}

func omitStructNonzeroArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructArr{C: ChildArr{A: [1]int{1}}, N: 1})
}

func omitStructZeroTime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructTime{C: ChildTime{T: time.Time{}}, N: 1})
}

func omitIsZeroValue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIsZeroValue{C: ZeroByValue{Xs: []int{}}, N: 1})
}

func omitIsZeroPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIsZeroPtr{C: ZeroByPtr{Xs: []int{}}, N: 1})
}

func omitIsZeroPtrField(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIsZeroPtrField{C: &ZeroByPtr{Xs: []int{}}, N: 1})
}

func omitTimeZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitTimeField{T: time.Time{}, N: 1})
}

func omitTimeNonzero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitTimeField{T: time.Date(2020, time.January, 2, 3, 4, 5, 0, time.UTC), N: 1})
}

func omitArrZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitArrField{A: [2]int{}, N: 1})
}

func omitArrNonzero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitArrField{A: [2]int{1, 0}, N: 1})
}

func omitNilPtrConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitNilConv{C: ChildNilConv{P: (*int)(nil), X: 0}, N: 1})
}

func omitNilPtrConvParen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitNilConv{C: ChildNilConv{P: (*int)((nil)), X: 0}, N: 1})
}

func omitNilSliceConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitSliceConv{C: ChildSliceConv{Xs: []int(nil)}, N: 1})
}

func omitNilMapConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitMapConv{C: ChildMapConv{M: map[string]int(nil)}, N: 1})
}

func omitTypedNilIface(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitTypedNilIface{C: ChildTypedNilIface{I: (*int)(nil), X: 1}, N: 1})
}

func omitNilIfaceConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitNilIfaceConv{C: ChildNilIface{I: any(nil)}, N: 1})
}

func omitIdentEmpty(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	empty := ""
	json.NewEncoder(w).Encode(OmitChildStr{C: ChildStr{S: empty}, N: 1})
}

func omitIdentEmptyPkg(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitChildStr{C: ChildStr{S: emptyPkg}, N: 1})
}

func omitIdentHello(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	hello := "hi"
	json.NewEncoder(w).Encode(OmitChildStr{C: ChildStr{S: hello}, N: 1})
}

func omitIdentHelloPkg(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitChildStr{C: ChildStr{S: helloPkg}, N: 1})
}

func omitBlankPositional(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitBlank{C: ChildBlank{0, 1}, N: 1})
}

func omitBlankKeyed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitBlank{C: ChildBlank{X: 0}, N: 1})
}

func omitUnexportedNonzero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitUnexported{C: childUnexported{X: 0, y: 1}, N: 1})
}

func omitIsZeroDefinedBool(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitFlagT{C: FlagT{X: 1}, N: 1})
}

func omitIsZeroAliasBool(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitAliasT{C: AliasT{X: 1}, N: 1})
}

func omitIdentNilPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	p := (*int)(nil)
	json.NewEncoder(w).Encode(OmitNilConv{C: ChildNilConv{P: p, X: 0}, N: 1})
}

func omitIdentEmptySlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	xs := []int{}
	json.NewEncoder(w).Encode(OmitStructSlice{C: ChildSlice{Xs: xs}, N: 1})
}

func omitIdentNonNilPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	p := &Empty{}
	json.NewEncoder(w).Encode(OmitStructPtr{C: ChildPtr{P: p}, N: 1})
}

func omitIdentUnresolvedInt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	x := helperInt()
	json.NewEncoder(w).Encode(OmitChildInt{C: ChildInt{X: x}, N: 1})
}

func omitPosUnexportedZeroName(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitPosUnexported{C: posUnexported{1, ""}, N: 1})
}

func omitPosUnexportedKeyed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitPosUnexported{C: posUnexported{y: 1, Name: "x"}, N: 1})
}

func omitEmbedUnexportedPos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitEmbedPos{C: EmbedPos{unexpEmbed{A: "e"}, "x"}, N: 1})
}

func omitIfaceNilSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: []int(nil), N: 1})
}

func omitIfaceNilSliceMarshaler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: nilJSONSlice(nil), N: 1})
}

func omitIfaceNilMapMarshaler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: nilJSONMap(nil), N: 1})
}

func omitIfaceNilPtrMarshaler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: (*nilJSONPtr)(nil), N: 1})
}

func omitIfaceNilSlicePtrRecv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: ptrRecvSlice(nil), N: 1})
}

func omitIfaceNilChan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: (chan int)(nil), N: 1})
}

func omitIfaceNilFunc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIfaceReq{I: (func())(nil), N: 1})
}

func omitSelectorFieldReceivers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var a, b Named
	a.Name = "first"
	b.Name = "second"
	json.NewEncoder(w).Encode(NamedResult{Name: a.Name, N: 1})
}

func omitSelectorPkgInst(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NamedResult{Name: pkgInst.Name, N: 1})
}

func omitSelectorExtInst(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NamedResult{Name: ext.PkgInst.Name, N: 1})
}

func omitSelectorPkgVar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NamedResult{Name: ext.PkgName, N: 1})
}

func omitIfaceNilSliceMarshalerIdent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var s nilJSONSlice = nil
	json.NewEncoder(w).Encode(OmitIfaceReq{I: s, N: 1})
}

func omitIfaceNilTextMarshalerIdent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var s nilTextSlice = nil
	json.NewEncoder(w).Encode(OmitIfaceReq{I: s, N: 1})
}

func omitIfaceNilSliceIdent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var s []int = nil
	json.NewEncoder(w).Encode(OmitIfaceReq{I: s, N: 1})
}

func omitStructIfaceNamedConst(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	const zero = 0
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: zero}, N: 1})
}

func omitStructIfaceNamedFalse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	const cfalse = false
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: cfalse}, N: 1})
}

func omitStructIfacePkgConst(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: ext.Zero}, N: 1})
}

func omitStructIfacePkgFalse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitStructIface{C: ChildIface{I: ext.CFalse}, N: 1})
}

func omitUnmutatedStruct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitMutatedField(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	c.X = 2
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitReassignedStruct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	c = ChildInt{X: 2}
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitMutThenReassign(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	c.X = 2
	c = ChildInt{X: 3}
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitReassignThenMut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	c = ChildInt{X: 2}
	c.X = 3
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitMutAfterUse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
	c.X = 2
}

func omitPtrFieldWrite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	p := &c
	p.X = 2
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitStarAssign(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	p := &c
	*p = ChildInt{X: 2}
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitSliceIndexMut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s := []int{1}
	s[0] = 2
	json.NewEncoder(w).Encode(OmitStructSlice{C: ChildSlice{Xs: s}, N: 1})
}

func omitMapIndexMut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m := map[string]int{"a": 1}
	m["a"] = 2
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: m}, N: 1})
}

func omitIncMember(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	c.X++
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func touchChild(c *ChildInt) {}

func omitAddrPassed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := ChildInt{X: 1}
	touchChild(&c)
	json.NewEncoder(w).Encode(OmitChildInt{C: c, N: 1})
}

func omitIfaceNilPtrVar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var p *int = nil
	json.NewEncoder(w).Encode(OmitIface{I: p, N: 1})
}

func omitIfaceNilPtrConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitIface{I: (*int)(nil), N: 1})
}

func omitXMLIfaceNilPtrVar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	var p *int = nil
	xml.NewEncoder(w).Encode(OmitXMLIface{I: p, N: 1})
}

func omitXMLIfaceNilPtrConv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	xml.NewEncoder(w).Encode(OmitXMLIface{I: (*int)(nil), N: 1})
}

func omitIfaceNilMarshalerChain(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var m nilJSONSlice = nil
	var i any = m
	json.NewEncoder(w).Encode(OmitIfaceReq{I: i, N: 1})
}

func omitIfaceNilSliceChain(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var m []int = nil
	var i any = m
	json.NewEncoder(w).Encode(OmitIface{I: i, N: 1})
}

func omitDeleteMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m := map[string]int{"a": 1}
	delete(m, "a")
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: m}, N: 1})
}

func omitClearMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m := map[string]int{"a": 1}
	clear(m)
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: m}, N: 1})
}

func omitCopySlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s := []int{1}
	copy(s, []int{2})
	json.NewEncoder(w).Encode(OmitStructSlice{C: ChildSlice{Xs: s}, N: 1})
}

func omitUserDeleteMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m := map[string]int{"a": 1}
	delete := func(map[string]int, string) {}
	delete(m, "a")
	json.NewEncoder(w).Encode(OmitStructMap{C: ChildMap{M: m}, N: 1})
}

func omitBranchPtrFieldWrite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	a := R4T{F: 5}
	b := R4T{F: 6}
	var p *R4T
	c := r != nil
	if c {
		p = &a
	} else {
		p = &b
	}
	p.F = 1
	json.NewEncoder(w).Encode(R4TOuter{A: a, N: 1})
}
