package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"time"
)

type MyH map[string]any

type Ratio float32

type Point struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Method string `json:"method"`
	Code   int    `json:"code"`
}

type NullBox struct {
	Data *string `json:"data"`
	Name string  `json:"name"`
}

type NullOmit struct {
	Data *string `json:"data,omitempty"`
	Name string  `json:"name"`
}

type NullOmitZero struct {
	Data *string `json:"data,omitzero"`
	Name string  `json:"name"`
}

type Child struct {
	X int `json:"x"`
}

type PtrChildBox struct {
	Child *Child `json:"child"`
	Name  string `json:"name"`
}

type Value interface{}

type NamedArr [1]int

type NamedZeroInt int

type Empty struct{}

type HugeBox struct {
	N int                `json:"n"`
	A [100][100][100]int `json:"a"`
}

type OmitArr struct {
	N int    `json:"n"`
	A [1]int `json:"a,omitempty"`
}

type OmitStruct struct {
	N     int   `json:"n"`
	Inner Child `json:"inner,omitempty"`
}

type OmitZeroArr struct {
	N int    `json:"n"`
	A [1]int `json:"a,omitzero"`
}

type OmitSlice struct {
	N int   `json:"n"`
	S []int `json:"s,omitempty"`
}

type OmitNamedArr struct {
	N int      `json:"n"`
	A NamedArr `json:"a,omitempty"`
}

type OmitNamedInt struct {
	N NamedZeroInt `json:"n,omitempty"`
	X int          `json:"x"`
}

type OmitArr600 struct {
	N int      `json:"n"`
	A [600]int `json:"a,omitempty"`
}

type OmitArr1020 struct {
	A [1020]int `json:"a,omitempty"`
}

type OmitArr1021 struct {
	A [1021]int `json:"a,omitempty"`
}

type TimeOmit struct {
	T time.Time `json:"t,omitempty"`
}

type R2BudgetStruct struct {
	A [600]int
	B [600]int
}

type R2OmitBudget struct {
	A [600]int `json:"a"`
	B [600]int `json:"b,omitempty"`
}

type R2Inner struct {
	X int    `json:"x"`
	Y string `json:"y"`
}

type R2Outer struct {
	R2Inner
	Z bool `json:"z"`
}

type R2TaggedOuter struct {
	R2Inner `json:"inner"`
	Z       bool `json:"z"`
}

type R2OmitPtrBox struct {
	Child *Child `json:"child,omitempty"`
	Name  string `json:"name"`
}

type R3Node struct {
	*R3Node
}

type R3InnerP struct {
	X int    `json:"x"`
	Y string `json:"y"`
}

type R3OuterP struct {
	*R3InnerP
	Z bool `json:"z"`
}

type R3Inner struct {
	X int `json:"x"`
}

type R3Outer struct {
	R3Inner
	X string `json:"x"`
}

type R3HugeArrBox struct {
	A [1 << 20]int `json:"a"`
	B int          `json:"b"`
}

type R3E0 struct{}
type R3A1 struct{ R3E0 }
type R3B1 struct{ R3E0 }
type R3E1 struct {
	R3A1
	R3B1
}
type R3A2 struct{ R3E1 }
type R3B2 struct{ R3E1 }
type R3E2 struct {
	R3A2
	R3B2
}
type R3A3 struct{ R3E2 }
type R3B3 struct{ R3E2 }
type R3E3 struct {
	R3A3
	R3B3
}
type R3A4 struct{ R3E3 }
type R3B4 struct{ R3E3 }
type R3E4 struct {
	R3A4
	R3B4
}
type R3A5 struct{ R3E4 }
type R3B5 struct{ R3E4 }
type R3E5 struct {
	R3A5
	R3B5
}
type R3A6 struct{ R3E5 }
type R3B6 struct{ R3E5 }
type R3E6 struct {
	R3A6
	R3B6
}
type R3A7 struct{ R3E6 }
type R3B7 struct{ R3E6 }
type R3E7 struct {
	R3A7
	R3B7
}
type R3A8 struct{ R3E7 }
type R3B8 struct{ R3E7 }
type R3E8 struct {
	R3A8
	R3B8
}
type R3A9 struct{ R3E8 }
type R3B9 struct{ R3E8 }
type R3E9 struct {
	R3A9
	R3B9
}
type R3A10 struct{ R3E9 }
type R3B10 struct{ R3E9 }
type R3E10 struct {
	R3A10
	R3B10
}
type R3A11 struct{ R3E10 }
type R3B11 struct{ R3E10 }
type R3E11 struct {
	R3A11
	R3B11
}
type R3A12 struct{ R3E11 }
type R3B12 struct{ R3E11 }
type R3E12 struct {
	R3A12
	R3B12
}
type R3A13 struct{ R3E12 }
type R3B13 struct{ R3E12 }
type R3E13 struct {
	R3A13
	R3B13
}
type R3A14 struct{ R3E13 }
type R3B14 struct{ R3E13 }
type R3E14 struct {
	R3A14
	R3B14
}
type R3A15 struct{ R3E14 }
type R3B15 struct{ R3E14 }
type R3E15 struct {
	R3A15
	R3B15
}
type R3A16 struct{ R3E15 }
type R3B16 struct{ R3E15 }
type R3E16 struct {
	R3A16
	R3B16
}

type R4DomA struct{ X int }
type R4DomB struct{ X int }
type R4DomO struct {
	*R4DomA
	R4DomB
}

type R4InnerS struct {
	X int `json:"x"`
}

type R4Foo struct {
	S R4InnerS `json:"s,omitempty"`
}

type R4OmitArr1 struct {
	A [1]int `json:"a,omitempty"`
}

type TaggedInner struct {
	X int `json:"x"`
}

type R4TaggedOuter struct {
	TaggedInner `json:"TaggedInner"`
	Y           string `json:"y"`
}

type R5Inner struct {
	X int `xml:"x,omitempty" json:"x"`
}

// R5XMLInner keeps x optional in the JSON-tagged schema (json:",omitempty")
// so the flattened {} XML example is not dropped for a missing required x.
type R5XMLInner struct {
	X int `xml:"x,omitempty" json:"x,omitempty"`
}

type R5XMLNamed struct {
	R5XMLInner `xml:"R5XMLInner"`
}

type R5JSONNamed struct {
	R5Inner `json:"R5Inner"`
}

type R5Deep struct {
	X int `json:"x"`
}

type R5ShadowA struct {
	R5Deep
}

type R5ShadowB struct {
	X int `json:"x"`
}

type R5ShadowOuter struct {
	R5ShadowA
	*R5ShadowB
}

type R5ShadowOuterRev struct {
	*R5ShadowB
	R5ShadowA
}

// R6XMLInner keeps x optional in the JSON-tagged schema so a flattened XML
// example is not dropped for a missing required x. json:"renamed,omitempty"
// on the embed is an explicit JSON name (JSON stays nested) but is optional
// so finishBody keeps the XML example, which has no "renamed" key.
type R6XMLInner struct {
	X int `xml:"x,omitempty" json:"x,omitempty"`
}

type R6XMLJsonRename struct {
	R6XMLInner `json:"renamed,omitempty"`
	N          int `xml:"n" json:"n,omitempty"`
}

type R6Shallow struct {
	X int `json:"x,omitempty"`
}

type R6ShallowOZ struct {
	X int `json:"x,omitzero"`
}

type R6Deep struct {
	X int `json:"x"`
}

type R6Mid struct {
	R6Deep
}

type R6OmitOuter struct {
	*R6Shallow
	R6Mid
}

type R6OmitOuterRev struct {
	R6Mid
	*R6Shallow
}

type R6OmitValOuter struct {
	R6Shallow
	R6Mid
}

type R6OZOuter struct {
	*R6ShallowOZ
	R6Mid
}

type R6OZOuterRev struct {
	R6Mid
	*R6ShallowOZ
}

// R7JSONTagOnly has json-only rename/omitempty and json:"-". encoding/xml
// of the zero value is <R7JSONTagOnly><Renamed>0</Renamed><Skip>0</Skip><Plain>0</Plain></R7JSONTagOnly>.
// Plain has no json omitempty, so the JSON-tagged schema still requires it
// and finishBody keeps the XML example.
type R7JSONTagOnly struct {
	Renamed int `json:"renamed,omitempty"`
	Skip    int `json:"-"`
	Plain   int
}

// R7XMLWrap is a named struct so encoding/xml can marshal a wrapper around
// R7JSONTagOnly. encoding/xml cannot marshal map[string]any.
type R7XMLWrap struct {
	S R7JSONTagOnly `xml:"s" json:"s"`
}

type R7Shallow struct {
	X int `json:"x,omitempty"`
}

type R7Deep struct {
	X int `xml:"x"`
}

type R7Mid struct {
	R7Deep
}

// R7XMLDomOuter: nil *R7Shallow's json:"x,omitempty" must not suppress
// R7Deep.X xml:"x". encoding/xml of the zero value is <R7XMLDomOuter><x>0</x></R7XMLDomOuter>.
type R7XMLDomOuter struct {
	*R7Shallow
	R7Mid
}

// R8Inner is a flattening embedded struct used in composite literals.
type R8Inner struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type R8Outer struct {
	R8Inner
}

type R8POuter struct {
	*R8Inner
}

type R8Tagged struct {
	R8Inner `json:"Inner"`
}

// R8XMLInner uses xml names that match json names so the flattened XML
// example is not dropped by finishBody against the JSON-tagged schema.
type R8XMLInner struct {
	X int `json:"x" xml:"x"`
	Y int `json:"y" xml:"y"`
}

type R8XMLOuter struct {
	R8XMLInner `xml:"R8XMLInner"`
}

type R8Shadow struct {
	R8Inner
	X int `json:"x"`
}

type R9A struct {
	X int `json:"x"`
}

type R9B struct {
	X int `json:"x"`
}

type R9Outer struct {
	R9A
	R9B
	X int `json:"x"`
}

type R9Conflict struct {
	R9A
	R9B
}

type R9DA struct {
	R9A
}

type R9DB struct {
	R9B
}

type R9Outer2 struct {
	R9DA
	R9DB
	X int `json:"x"`
}

type R9IV struct {
	X int `json:"x,omitempty"`
	Y int `json:"y"`
}

type R9OV struct {
	R9IV
	X int `json:"x,omitempty"`
}

type R9IZ struct {
	X int `json:"x,omitzero"`
	Y int `json:"y"`
}

type R9OZ struct {
	R9IZ
	X int `json:"x,omitzero"`
}

type R9IX struct {
	X *int `json:"x,omitempty"`
	Y int  `json:"y"`
}

type R9OX struct {
	R9IX
	X *int `json:"x,omitempty"`
}

const big = uint64(1) << 63

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /any-map", anyMapLit)
	mux.HandleFunc("GET /iface-map", ifaceMapLit)
	mux.HandleFunc("GET /named", namedH)
	mux.HandleFunc("GET /strings", stringMap)
	mux.HandleFunc("GET /ints", intMap)
	mux.HandleFunc("GET /var", varAnyMap)
	mux.HandleFunc("GET /point", point)
	mux.HandleFunc("GET /drop-var", dropVar)
	mux.HandleFunc("GET /null-any", nullAny)
	mux.HandleFunc("GET /null-slice", nullSlice)
	mux.HandleFunc("GET /null-ptr", nullPtr)
	mux.HandleFunc("GET /big-uint", bigUint)
	mux.HandleFunc("GET /big-uint-map", bigUintMap)
	mux.HandleFunc("GET /float32", float32s)
	mux.HandleFunc("GET /float32-map", float32Map)
	mux.HandleFunc("GET /neg-uint8", negUint8)
	mux.HandleFunc("GET /neg-int8", negInt8)
	mux.HandleFunc("GET /neg-local-status", negLocalStatus)
	mux.HandleFunc("GET /shadow-nil", shadowNil)
	mux.HandleFunc("GET /shadow-nil-struct", shadowNilStruct)
	mux.HandleFunc("GET /null-list", nullList)
	mux.HandleFunc("GET /null-list-keyed", nullListKeyed)
	mux.HandleFunc("GET /null-omit", nullOmit)
	mux.HandleFunc("GET /null-omitzero", nullOmitZero)
	mux.HandleFunc("GET /ptr-child-map", ptrChildMap)
	mux.HandleFunc("GET /ptr-child-map-mixed", ptrChildMapMixed)
	mux.HandleFunc("GET /ptr-child-field", ptrChildField)
	mux.HandleFunc("GET /ptr-child-slice", ptrChildSlice)
	mux.HandleFunc("GET /child", childValue)
	mux.HandleFunc("GET /named-any", namedAny)
	mux.HandleFunc("GET /named-any-ptr", namedAnyPtr)
	mux.HandleFunc("GET /local-ident", localIdent)
	mux.HandleFunc("GET /neg-local-ident", negLocalIdent)
	mux.HandleFunc("GET /const-local-ident", constLocalIdent)
	mux.HandleFunc("GET /neg-http-status", negHTTPStatus)
	mux.HandleFunc("GET /ptr-ptr-child-map", ptrPtrChildMap)
	mux.HandleFunc("GET /ptr-ptr-named-any", ptrPtrNamedAny)
	mux.HandleFunc("GET /keyed-array", keyedArray)
	mux.HandleFunc("GET /keyed-struct-slice", keyedStructSlice)
	mux.HandleFunc("GET /keyed-out-of-order", keyedOutOfOrder)
	mux.HandleFunc("GET /keyed-ptr-child", keyedPtrChild)
	mux.HandleFunc("GET /keyed-in-map", keyedInMap)
	mux.HandleFunc("GET /keyed-const-index", keyedConstIndex)
	mux.HandleFunc("GET /huge-sparse", hugeSparse)
	mux.HandleFunc("GET /huge-array", hugeArray)
	mux.HandleFunc("GET /huge-nested", hugeNested)
	mux.HandleFunc("GET /huge-in-map", hugeInMap)
	mux.HandleFunc("GET /huge-in-map-mixed", hugeInMapMixed)
	mux.HandleFunc("GET /empty-list", emptyList)
	mux.HandleFunc("GET /neg-local-uint8", negLocalUint8)
	mux.HandleFunc("GET /neg-const-uint8", negConstUint8)
	mux.HandleFunc("GET /neg-http-uint8", negHTTPUint8)
	mux.HandleFunc("GET /keyed-omit-arr", keyedOmitArr)
	mux.HandleFunc("GET /keyed-omit-struct", keyedOmitStruct)
	mux.HandleFunc("GET /keyed-omit-zero-arr", keyedOmitZeroArr)
	mux.HandleFunc("GET /keyed-omit-slice", keyedOmitSlice)
	mux.HandleFunc("GET /keyed-omit-named-arr", keyedOmitNamedArr)
	mux.HandleFunc("GET /keyed-omit-named-int", keyedOmitNamedInt)
	mux.HandleFunc("GET /huge-empty-structs", hugeEmptyStructs)
	mux.HandleFunc("GET /small-empty-structs", smallEmptyStructs)
	mux.HandleFunc("GET /empty-array", emptyArray)
	mux.HandleFunc("GET /empty-array-in-map", emptyArrayInMap)
	mux.HandleFunc("GET /zero-array", zeroArray)
	mux.HandleFunc("GET /huge-empty-array", hugeEmptyArray)
	mux.HandleFunc("GET /zero-arr-1023", zeroArr1023)
	mux.HandleFunc("GET /zero-arr-1024", zeroArr1024)
	mux.HandleFunc("GET /omit-arr-1020", omitArr1020)
	mux.HandleFunc("GET /omit-arr-1021", omitArr1021)
	mux.HandleFunc("GET /omit-arr-600", omitArr600)
	mux.HandleFunc("GET /list-shift", listShift)
	mux.HandleFunc("GET /list-shift-nil", listShiftNil)
	mux.HandleFunc("GET /list-shift-small", listShiftSmall)
	mux.HandleFunc("GET /shared-array-budget", sharedArrayBudget)
	mux.HandleFunc("GET /shared-array-budget-ok", sharedArrayBudgetOK)
	mux.HandleFunc("GET /map-budget-skip", mapBudgetSkip)
	mux.HandleFunc("GET /map-budget-exact", mapBudgetExact)
	mux.HandleFunc("GET /map-budget-unresolved", mapBudgetUnresolved)
	mux.HandleFunc("GET /struct-budget-empty", structBudgetEmpty)
	mux.HandleFunc("GET /struct-budget-fields", structBudgetFields)
	mux.HandleFunc("GET /struct-budget-omit", structBudgetOmit)
	mux.HandleFunc("GET /partial-array", partialArray)
	mux.HandleFunc("GET /partial-array-in-map", partialArrayInMap)
	mux.HandleFunc("GET /partial-slice", partialSlice)
	mux.HandleFunc("GET /zero-ptr-child-arr", zeroPtrChildArr)
	mux.HandleFunc("GET /zero-omit-ptr-arr", zeroOmitPtrArr)
	mux.HandleFunc("GET /zero-embed", zeroEmbed)
	mux.HandleFunc("GET /zero-embed-tagged", zeroEmbedTagged)
	mux.HandleFunc("GET /zero-time-array", zeroTimeArray)
	mux.HandleFunc("GET /zero-time-in-map", zeroTimeInMap)
	mux.HandleFunc("GET /zero-duration-in-map", zeroDurationInMap)
	mux.HandleFunc("GET /zero-time-gap", zeroTimeGap)
	mux.HandleFunc("GET /r3-nil-embed-ptr", r3NilEmbedPtr)
	mux.HandleFunc("GET /r3-nil-embed-ptr-fields", r3NilEmbedPtrFields)
	mux.HandleFunc("GET /r3-diamond", r3Diamond)
	mux.HandleFunc("GET /r3-huge-arr-map", r3HugeArrMap)
	mux.HandleFunc("GET /r3-huge-arr-struct", r3HugeArrStruct)
	mux.HandleFunc("GET /r3-dominance", r3Dominance)
	mux.HandleFunc("GET /r3-embed-gap", r3EmbedGap)
	mux.HandleFunc("GET /r3-embed-gap-tagged", r3EmbedGapTagged)
	mux.HandleFunc("GET /r4-nil-ptr-dom", r4NilPtrDom)
	mux.HandleFunc("GET /r4-nil-ptr-dom-map", r4NilPtrDomMap)
	mux.HandleFunc("GET /r4-nil-ptr-dom-gap", r4NilPtrDomGap)
	mux.HandleFunc("GET /r4-omit-struct-lit", r4OmitStructLit)
	mux.HandleFunc("GET /r4-omit-struct-gap", r4OmitStructGap)
	mux.HandleFunc("GET /r4-omit-arr-gap", r4OmitArrGap)
	mux.HandleFunc("GET /r4-tagged-embed", r4TaggedEmbed)
	mux.HandleFunc("GET /r4-tagged-embed-schema", r4TaggedEmbedSchema)
	mux.HandleFunc("GET /r5-xml-named", r5XMLNamed)
	mux.HandleFunc("GET /r5-json-named", r5JSONNamed)
	mux.HandleFunc("GET /r5-nil-ptr-shadow", r5NilPtrShadow)
	mux.HandleFunc("GET /r5-nil-ptr-shadow-map", r5NilPtrShadowMap)
	mux.HandleFunc("GET /r5-nil-ptr-shadow-rev", r5NilPtrShadowRev)
	mux.HandleFunc("GET /r6-xml-json-rename", r6XMLJsonRename)
	mux.HandleFunc("GET /r6-json-rename", r6JSONRename)
	mux.HandleFunc("GET /r6-omit-empty-dom", r6OmitEmptyDom)
	mux.HandleFunc("GET /r6-omit-empty-dom-map", r6OmitEmptyDomMap)
	mux.HandleFunc("GET /r6-omit-empty-dom-rev", r6OmitEmptyDomRev)
	mux.HandleFunc("GET /r6-omit-empty-val", r6OmitEmptyVal)
	mux.HandleFunc("GET /r6-omit-zero-dom", r6OmitZeroDom)
	mux.HandleFunc("GET /r6-omit-zero-dom-map", r6OmitZeroDomMap)
	mux.HandleFunc("GET /r6-omit-zero-dom-rev", r6OmitZeroDomRev)
	mux.HandleFunc("GET /r7-xml-json-tag-fallback", r7XMLJSONTagFallback)
	mux.HandleFunc("GET /r7-json-tag-fallback", r7JSONTagFallback)
	mux.HandleFunc("GET /r7-xml-json-tag-lit", r7XMLJSONTagLit)
	mux.HandleFunc("GET /r7-xml-json-omit-dom", r7XMLJSONOmitDom)
	mux.HandleFunc("GET /r7-json-omit-dom", r7JSONOmitDom)
	mux.HandleFunc("GET /r8-embed-lit", r8EmbedLit)
	mux.HandleFunc("GET /r8-embed-ptr-lit", r8EmbedPtrLit)
	mux.HandleFunc("GET /r8-embed-ptr-nil", r8EmbedPtrNil)
	mux.HandleFunc("GET /r8-embed-tagged", r8EmbedTagged)
	mux.HandleFunc("GET /r8-xml-embed-lit", r8XMLEmbedLit)
	mux.HandleFunc("GET /r8-xml-embed-json", r8XMLEmbedJSON)
	mux.HandleFunc("GET /r8-embed-shadow", r8EmbedShadow)
	mux.HandleFunc("GET /r9-outer-unresolved", r9OuterUnresolved)
	mux.HandleFunc("GET /r9-outer-unset", r9OuterUnset)
	mux.HandleFunc("GET /r9-outer2-unset", r9Outer2Unset)
	mux.HandleFunc("GET /r9-conflict", r9Conflict)
	mux.HandleFunc("GET /r9-omit-empty-after", r9OmitEmptyAfter)
	mux.HandleFunc("GET /r9-omit-empty-before", r9OmitEmptyBefore)
	mux.HandleFunc("GET /r9-omit-zero-after", r9OmitZeroAfter)
	mux.HandleFunc("GET /r9-omit-zero-before", r9OmitZeroBefore)
	mux.HandleFunc("GET /r9-omit-nil-ptr", r9OmitNilPtr)
	http.ListenAndServe(":8080", mux)
}

func anyMapLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"error": "x", "code": http.StatusTeapot, "n": -1})
}

func ifaceMapLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"error": "x", "code": 42})
}

func namedH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(MyH{"error": "x", "code": 1})
}

func stringMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"error": "x"})
}

func intMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{"n": 1})
}

func varAnyMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var m map[string]any
	json.NewEncoder(w).Encode(m)
}

func point(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Point{X: -1, Y: 2, Method: http.MethodGet, Code: http.StatusTooManyRequests})
}

func dropVar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	code := http.StatusOK
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "code": code})
}

func nullAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"error": "x", "data": nil})
}

func nullSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string][]string{"tags": nil, "ok": {"a"}})
}

func nullPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullBox{Data: nil, Name: "x"})
}

func bigUint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": uint64(18446744073709551615), "big": big})
}

func bigUintMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]uint64{"m": 9223372036854775808})
}

func float32s(w http.ResponseWriter, r *http.Request) {
	const tenth float32 = 0.1
	const named Ratio = 0.1
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"x": float32(0.1), "y": tenth, "z": named})
}

func float32Map(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]float32{"x": 0.1})
}

func negUint8(w http.ResponseWriter, r *http.Request) {
	replyUint8(w, uint8(1))
}

func replyUint8(w http.ResponseWriter, n uint8) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -n})
}

func negInt8(w http.ResponseWriter, r *http.Request) {
	replyInt8(w, int8(1))
}

func replyInt8(w http.ResponseWriter, n int8) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -n})
}

func negLocalStatus(w http.ResponseWriter, r *http.Request) {
	http := struct{ StatusOK int }{StatusOK: 7}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -http.StatusOK, "ok": true})
}

func shadowNil(w http.ResponseWriter, r *http.Request) {
	const nil = "value"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"data": nil, "name": "x"})
}

func shadowNilStruct(w http.ResponseWriter, r *http.Request) {
	const nil = "value"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Data any    `json:"data"`
		Name string `json:"name"`
	}{Data: nil, Name: "x"})
}

func nullList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": []any{1, nil, "a"}})
}

func nullListKeyed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{2: nil})
}

func nullOmit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullOmit{Data: nil, Name: "x"})
}

func nullOmitZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullOmitZero{Data: nil, Name: "x"})
}

func ptrChildMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Child{"data": nil})
}

func ptrChildMapMixed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Child{"data": nil, "ok": {X: 1}})
}

func ptrChildField(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(PtrChildBox{Child: nil, Name: "x"})
}

func ptrChildSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]*Child{nil, {X: 1}})
}

func childValue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Child{X: 1})
}

func namedAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]Value{"data": nil, "name": "x"})
}

func namedAnyPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Value{"data": nil})
}

func localIdent(w http.ResponseWriter, r *http.Request) {
	StatusOK := 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": StatusOK, "ok": true})
}

func negLocalIdent(w http.ResponseWriter, r *http.Request) {
	StatusOK := 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -StatusOK, "ok": true})
}

func constLocalIdent(w http.ResponseWriter, r *http.Request) {
	const StatusOK = 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": StatusOK, "ok": true})
}

func negHTTPStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -http.StatusOK, "ok": true})
}

func ptrPtrChildMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]**Child{"data": nil})
}

func ptrPtrNamedAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]**Value{"data": nil})
}

func keyedArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([4]string{2: "c"})
}

func keyedStructSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]Child{{X: 1}, 3: {X: 4}})
}

func keyedOutOfOrder(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]int{3: 5, 1: 2})
}

func keyedPtrChild(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]*Child{2: nil})
}

func keyedInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": []any{2: nil}})
}

func keyedConstIndex(w http.ResponseWriter, r *http.Request) {
	const i = 2
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{i: nil})
}

func hugeSparse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]int{1 << 30: 1})
}

func hugeArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1 << 20]int{3: 1})
}

func hugeNested(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]HugeBox{1: {N: 1}})
}

func hugeInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": []int{1 << 30: 1}})
}

func hugeInMapMixed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "tags": []int{1 << 30: 1}})
}

func emptyList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]int{})
}

func negLocalUint8(w http.ResponseWriter, r *http.Request) {
	StatusOK := 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -uint8(StatusOK), "ok": true})
}

func negConstUint8(w http.ResponseWriter, r *http.Request) {
	const StatusOK = 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": uint8(StatusOK), "ok": true})
}

func negHTTPUint8(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": uint8(http.StatusOK), "ok": true})
}

func keyedOmitArr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitArr{1: {N: 1, A: [1]int{7}}})
}

func keyedOmitStruct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitStruct{1: {N: 1, Inner: Child{X: 2}}})
}

func keyedOmitZeroArr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitZeroArr{1: {N: 1, A: [1]int{7}}})
}

func keyedOmitSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitSlice{1: {N: 1, S: []int{7}}})
}

func keyedOmitNamedArr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitNamedArr{1: {N: 1, A: NamedArr{7}}})
}

func keyedOmitNamedInt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitNamedInt{1: {X: 1}})
}

func hugeEmptyStructs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([][16][16][16][16]Empty{1: {}})
}

func smallEmptyStructs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([2][2]Empty{})
}

func emptyArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([4]int{})
}

func emptyArrayInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"a": [4]int{}})
}

func zeroArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([0]int{})
}

func hugeEmptyArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1 << 20]int{})
}

func zeroArr1023(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1023]int{})
}

func zeroArr1024(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1024]int{})
}

func omitArr1020(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitArr1020{1: {}})
}

func omitArr1021(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitArr1021{1: {}})
}

func omitArr600(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]OmitArr600{1: {N: 1}})
}

func listShift(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{[1 << 20]int{}, "tail"})
}

func listShiftNil(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{nil, "tail"})
}

func listShiftSmall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{[4]int{}, "tail"})
}

func sharedArrayBudget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([][600]int{{}, {}})
}

func sharedArrayBudgetOK(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([][500]int{{}, {}})
}

func mapBudgetSkip(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"a": [600]int{}, "b": [600]int{}})
}

func mapBudgetExact(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"a": [1022]int{}})
}

func mapBudgetUnresolved(w http.ResponseWriter, r *http.Request) {
	code := 1
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "big": [4]int{}, "skip": code})
}

func structBudgetEmpty(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"s": []R2BudgetStruct{{}}})
}

func structBudgetFields(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"s": R2BudgetStruct{A: [600]int{}, B: [600]int{}}})
}

func structBudgetOmit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"s": R2OmitBudget{A: [600]int{}, B: [600]int{}}})
}

func partialArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([4]int{1, 2})
}

func partialArrayInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"a": [4]int{1, 2}})
}

func partialSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]int{1, 2})
}

func zeroPtrChildArr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"p": [2]PtrChildBox{}})
}

func zeroOmitPtrArr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"p": [2]R2OmitPtrBox{}})
}

func zeroEmbed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": [2]R2Outer{}})
}

func zeroEmbedTagged(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": [2]R2TaggedOuter{}})
}

func zeroTimeArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([2]time.Time{})
}

func zeroTimeInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"t": [2]time.Time{}})
}

func zeroDurationInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"d": [2]time.Duration{}})
}

func zeroTimeGap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]TimeOmit{1: {}})
}

func r3NilEmbedPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R3Node{})
}

func r3NilEmbedPtrFields(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": [1]R3OuterP{}})
}

func r3Diamond(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R3E16{})
}

func r3HugeArrMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"a": [1 << 20]int{}, "b": 1})
}

func r3HugeArrStruct(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R3HugeArrBox{A: [1 << 20]int{}, B: 1})
}

func r3Dominance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R3Outer{X: "set"}})
}

func r3EmbedGap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]R2Outer{1: {}})
}

func r3EmbedGapTagged(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]R2TaggedOuter{1: {}})
}

func r4NilPtrDom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R4DomO{})
}

func r4NilPtrDomMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": [1]R4DomO{}})
}

func r4NilPtrDomGap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": []R4DomO{1: {}}})
}

func r4OmitStructLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"f": R4Foo{}})
}

func r4OmitStructGap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]R4Foo{1: {}})
}

func r4OmitArrGap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]R4OmitArr1{1: {}})
}

func r4TaggedEmbed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": [1]R4TaggedOuter{}})
}

func r4TaggedEmbedSchema(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R4TaggedOuter{})
}

func r5XMLNamed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R5XMLNamed{})
}

func r5JSONNamed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R5JSONNamed{})
}

func r5NilPtrShadow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R5ShadowOuter{})
}

func r5NilPtrShadowMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R5ShadowOuter{}})
}

func r5NilPtrShadowRev(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R5ShadowOuterRev{}})
}

func r6XMLJsonRename(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R6XMLJsonRename{})
}

func r6JSONRename(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R6XMLJsonRename{})
}

func r6OmitEmptyDom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R6OmitOuter{})
}

func r6OmitEmptyDomMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R6OmitOuter{}})
}

func r6OmitEmptyDomRev(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R6OmitOuterRev{}})
}

func r6OmitEmptyVal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R6OmitValOuter{}})
}

func r6OmitZeroDom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([1]R6OZOuter{})
}

func r6OmitZeroDomMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R6OZOuter{}})
}

func r6OmitZeroDomRev(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R6OZOuterRev{}})
}

func r7XMLJSONTagFallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R7JSONTagOnly{})
}

func r7JSONTagFallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R7JSONTagOnly{})
}

func r7XMLJSONTagLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R7XMLWrap{S: R7JSONTagOnly{}})
}

func r7XMLJSONOmitDom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R7XMLDomOuter{})
}

func r7JSONOmitDom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R7XMLDomOuter{})
}

func r8EmbedLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R8Outer{R8Inner: R8Inner{X: 1}})
}

func r8EmbedPtrLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R8POuter{R8Inner: &R8Inner{X: 1}})
}

func r8EmbedPtrNil(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"o": R8POuter{R8Inner: nil}})
}

func r8EmbedTagged(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R8Tagged{R8Inner: R8Inner{X: 1}})
}

func r8XMLEmbedLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(R8XMLOuter{R8XMLInner: R8XMLInner{X: 1}})
}

func r8XMLEmbedJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R8XMLOuter{R8XMLInner: R8XMLInner{X: 1}})
}

func r8EmbedShadow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R8Shadow{R8Inner: R8Inner{X: 1}})
}

func r9OuterUnresolved(w http.ResponseWriter, r *http.Request) {
	var a R9A
	var b R9B
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9Outer{R9A: a, R9B: b, X: 3})
}

func r9OuterUnset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9Outer{R9A: R9A{}, R9B: R9B{}})
}

func r9Outer2Unset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9Outer2{R9DA: R9DA{}, R9DB: R9DB{}})
}

func r9Conflict(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9Conflict{R9A: R9A{}, R9B: R9B{}})
}

func r9OmitEmptyAfter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9OV{R9IV: R9IV{X: 1, Y: 2}, X: 0})
}

func r9OmitEmptyBefore(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9OV{X: 0, R9IV: R9IV{X: 1, Y: 2}})
}

func r9OmitZeroAfter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9OZ{R9IZ: R9IZ{X: 1, Y: 2}, X: 0})
}

func r9OmitZeroBefore(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9OZ{X: 0, R9IZ: R9IZ{X: 1, Y: 2}})
}

func r9OmitNilPtr(w http.ResponseWriter, r *http.Request) {
	one := 1
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(R9OX{R9IX: R9IX{X: &one, Y: 2}, X: nil})
}
