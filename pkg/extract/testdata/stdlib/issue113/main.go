package main

import (
	"encoding/json"
	"net/http"
	"time"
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

var emptyPkg = ""
var helloPkg = "hi"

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
	json.NewEncoder(w).Encode(OmitBlank{C: ChildBlank{X: 0, _: 1}, N: 1})
}

func omitUnexportedNonzero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(OmitUnexported{C: childUnexported{X: 0, y: 1}, N: 1})
}
