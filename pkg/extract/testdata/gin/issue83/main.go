package main

import (
	"encoding/xml"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const big = uint64(1) << 63

type Ratio float32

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

func main() {
	r := gin.New()
	r.GET("/albums", limited)
	r.GET("/mixed", mixed)
	r.GET("/null-any", nullAny)
	r.GET("/null-slice", nullSlice)
	r.GET("/null-ptr", nullPtr)
	r.GET("/big-uint", bigUint)
	r.GET("/big-uint-map", bigUintMap)
	r.GET("/float32", float32s)
	r.GET("/float32-map", float32Map)
	r.GET("/neg-uint8", negUint8)
	r.GET("/neg-int8", negInt8)
	r.GET("/neg-float", negFloat)
	r.GET("/neg-local-status", negLocalStatus)
	r.GET("/shadow-nil", shadowNil)
	r.GET("/shadow-nil-struct", shadowNilStruct)
	r.GET("/null-list", nullList)
	r.GET("/null-list-keyed", nullListKeyed)
	r.GET("/null-omit", nullOmit)
	r.GET("/null-omitzero", nullOmitZero)
	r.GET("/ptr-child-map", ptrChildMap)
	r.GET("/ptr-child-map-mixed", ptrChildMapMixed)
	r.GET("/ptr-child-field", ptrChildField)
	r.GET("/ptr-child-slice", ptrChildSlice)
	r.GET("/child", childValue)
	r.GET("/named-any", namedAny)
	r.GET("/named-any-ptr", namedAnyPtr)
	r.GET("/local-ident", localIdent)
	r.GET("/neg-local-ident", negLocalIdent)
	r.GET("/const-local-ident", constLocalIdent)
	r.GET("/neg-http-status", negHTTPStatus)
	r.GET("/ptr-ptr-child-map", ptrPtrChildMap)
	r.GET("/ptr-ptr-named-any", ptrPtrNamedAny)
	r.GET("/keyed-array", keyedArray)
	r.GET("/keyed-struct-slice", keyedStructSlice)
	r.GET("/keyed-out-of-order", keyedOutOfOrder)
	r.GET("/keyed-ptr-child", keyedPtrChild)
	r.GET("/keyed-in-map", keyedInMap)
	r.GET("/keyed-const-index", keyedConstIndex)
	r.GET("/huge-sparse", hugeSparse)
	r.GET("/huge-array", hugeArray)
	r.GET("/huge-nested", hugeNested)
	r.GET("/huge-in-map", hugeInMap)
	r.GET("/huge-in-map-mixed", hugeInMapMixed)
	r.GET("/empty-list", emptyList)
	r.GET("/neg-local-uint8", negLocalUint8)
	r.GET("/neg-const-uint8", negConstUint8)
	r.GET("/neg-http-uint8", negHTTPUint8)
	r.GET("/keyed-omit-arr", keyedOmitArr)
	r.GET("/keyed-omit-struct", keyedOmitStruct)
	r.GET("/keyed-omit-zero-arr", keyedOmitZeroArr)
	r.GET("/keyed-omit-slice", keyedOmitSlice)
	r.GET("/keyed-omit-named-arr", keyedOmitNamedArr)
	r.GET("/keyed-omit-named-int", keyedOmitNamedInt)
	r.GET("/huge-empty-structs", hugeEmptyStructs)
	r.GET("/small-empty-structs", smallEmptyStructs)
	r.GET("/empty-array", emptyArray)
	r.GET("/empty-array-in-map", emptyArrayInMap)
	r.GET("/zero-array", zeroArray)
	r.GET("/huge-empty-array", hugeEmptyArray)
	r.GET("/zero-arr-1023", zeroArr1023)
	r.GET("/zero-arr-1024", zeroArr1024)
	r.GET("/omit-arr-1020", omitArr1020)
	r.GET("/omit-arr-1021", omitArr1021)
	r.GET("/omit-arr-600", omitArr600)
	r.GET("/list-shift", listShift)
	r.GET("/list-shift-nil", listShiftNil)
	r.GET("/list-shift-small", listShiftSmall)
	r.GET("/shared-array-budget", sharedArrayBudget)
	r.GET("/shared-array-budget-ok", sharedArrayBudgetOK)
	r.GET("/map-budget-skip", mapBudgetSkip)
	r.GET("/map-budget-exact", mapBudgetExact)
	r.GET("/map-budget-unresolved", mapBudgetUnresolved)
	r.GET("/struct-budget-empty", structBudgetEmpty)
	r.GET("/struct-budget-fields", structBudgetFields)
	r.GET("/struct-budget-omit", structBudgetOmit)
	r.GET("/partial-array", partialArray)
	r.GET("/partial-array-in-map", partialArrayInMap)
	r.GET("/partial-slice", partialSlice)
	r.GET("/zero-ptr-child-arr", zeroPtrChildArr)
	r.GET("/zero-omit-ptr-arr", zeroOmitPtrArr)
	r.GET("/zero-embed", zeroEmbed)
	r.GET("/zero-embed-tagged", zeroEmbedTagged)
	r.GET("/zero-time-array", zeroTimeArray)
	r.GET("/zero-time-in-map", zeroTimeInMap)
	r.GET("/zero-duration-in-map", zeroDurationInMap)
	r.GET("/zero-time-gap", zeroTimeGap)
	r.GET("/r3-nil-embed-ptr", r3NilEmbedPtr)
	r.GET("/r3-nil-embed-ptr-fields", r3NilEmbedPtrFields)
	r.GET("/r3-diamond", r3Diamond)
	r.GET("/r3-huge-arr-map", r3HugeArrMap)
	r.GET("/r3-huge-arr-struct", r3HugeArrStruct)
	r.GET("/r3-dominance", r3Dominance)
	r.GET("/r3-embed-gap", r3EmbedGap)
	r.GET("/r3-embed-gap-tagged", r3EmbedGapTagged)
	r.GET("/r4-nil-ptr-dom", r4NilPtrDom)
	r.GET("/r4-nil-ptr-dom-map", r4NilPtrDomMap)
	r.GET("/r4-nil-ptr-dom-gap", r4NilPtrDomGap)
	r.GET("/r4-omit-struct-lit", r4OmitStructLit)
	r.GET("/r4-omit-struct-gap", r4OmitStructGap)
	r.GET("/r4-omit-arr-gap", r4OmitArrGap)
	r.GET("/r4-tagged-embed", r4TaggedEmbed)
	r.GET("/r4-tagged-embed-schema", r4TaggedEmbedSchema)
	r.GET("/r5-xml-named", r5XMLNamed)
	r.GET("/r5-json-named", r5JSONNamed)
	r.GET("/r5-nil-ptr-shadow", r5NilPtrShadow)
	r.GET("/r5-nil-ptr-shadow-map", r5NilPtrShadowMap)
	r.GET("/r5-nil-ptr-shadow-rev", r5NilPtrShadowRev)
	r.GET("/r6-xml-json-rename", r6XMLJsonRename)
	r.GET("/r6-json-rename", r6JSONRename)
	r.GET("/r6-omit-empty-dom", r6OmitEmptyDom)
	r.GET("/r6-omit-empty-dom-map", r6OmitEmptyDomMap)
	r.GET("/r6-omit-empty-dom-rev", r6OmitEmptyDomRev)
	r.GET("/r6-omit-empty-val", r6OmitEmptyVal)
	r.GET("/r6-omit-zero-dom", r6OmitZeroDom)
	r.GET("/r6-omit-zero-dom-map", r6OmitZeroDomMap)
	r.GET("/r6-omit-zero-dom-rev", r6OmitZeroDomRev)
	r.GET("/r7-xml-json-tag-fallback", r7XMLJSONTagFallback)
	r.GET("/r7-json-tag-fallback", r7JSONTagFallback)
	r.GET("/r7-xml-json-tag-lit", r7XMLJSONTagLit)
	r.GET("/r7-xml-json-omit-dom", r7XMLJSONOmitDom)
	r.GET("/r7-json-omit-dom", r7JSONOmitDom)
	r.GET("/r8-embed-lit", r8EmbedLit)
	r.GET("/r8-embed-ptr-lit", r8EmbedPtrLit)
	r.GET("/r8-embed-ptr-nil", r8EmbedPtrNil)
	r.GET("/r8-embed-tagged", r8EmbedTagged)
	r.GET("/r8-xml-embed-lit", r8XMLEmbedLit)
	r.GET("/r8-xml-embed-json", r8XMLEmbedJSON)
	r.GET("/r8-embed-shadow", r8EmbedShadow)
	r.GET("/r9-outer-unresolved", r9OuterUnresolved)
	r.GET("/r9-outer-unset", r9OuterUnset)
	r.GET("/r9-outer2-unset", r9Outer2Unset)
	r.GET("/r9-conflict", r9Conflict)
	r.GET("/r9-omit-empty-after", r9OmitEmptyAfter)
	r.GET("/r9-omit-empty-before", r9OmitEmptyBefore)
	r.GET("/r9-omit-zero-after", r9OmitZeroAfter)
	r.GET("/r9-omit-zero-before", r9OmitZeroBefore)
	r.GET("/r9-omit-nil-ptr", r9OmitNilPtr)
	r.Run()
}

func limited(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded", "code": http.StatusTooManyRequests})
}

func mixed(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"msg":    "ok",
		"n":      1,
		"ok":     true,
		"off":    false,
		"nested": gin.H{"k": "v"},
		"tags":   []any{"a", 2},
		"delta":  -3,
	})
}

func nullAny(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"error": "x", "data": nil})
}

func nullSlice(c *gin.Context) {
	c.JSON(http.StatusOK, map[string][]string{"tags": nil, "ok": {"a"}})
}

func nullPtr(c *gin.Context) {
	c.JSON(http.StatusOK, NullBox{Data: nil, Name: "x"})
}

func bigUint(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"n": uint64(18446744073709551615), "big": big})
}

func bigUintMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]uint64{"m": 9223372036854775808})
}

func float32s(c *gin.Context) {
	const tenth float32 = 0.1
	const named Ratio = 0.1
	c.JSON(http.StatusOK, gin.H{"x": float32(0.1), "y": tenth, "z": named})
}

func float32Map(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]float32{"x": 0.1})
}

func negUint8(c *gin.Context) {
	replyUint8(c, uint8(1))
}

func replyUint8(c *gin.Context, n uint8) {
	c.JSON(http.StatusOK, gin.H{"n": -n})
}

func negInt8(c *gin.Context) {
	replyInt8(c, int8(1))
}

func replyInt8(c *gin.Context, n int8) {
	c.JSON(http.StatusOK, gin.H{"n": -n})
}

func negFloat(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"half": -1.5, "n": -3})
}

func negLocalStatus(c *gin.Context) {
	http := struct{ StatusOK int }{StatusOK: 7}
	c.JSON(200, gin.H{"n": -http.StatusOK, "ok": true})
}

func shadowNil(c *gin.Context) {
	const nil = "value"
	c.JSON(http.StatusOK, gin.H{"data": nil, "name": "x"})
}

func shadowNilStruct(c *gin.Context) {
	const nil = "value"
	c.JSON(http.StatusOK, struct {
		Data any    `json:"data"`
		Name string `json:"name"`
	}{Data: nil, Name: "x"})
}

func nullList(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"tags": []any{1, nil, "a"}})
}

func nullListKeyed(c *gin.Context) {
	c.JSON(http.StatusOK, []any{2: nil})
}

func nullOmit(c *gin.Context) {
	c.JSON(http.StatusOK, NullOmit{Data: nil, Name: "x"})
}

func nullOmitZero(c *gin.Context) {
	c.JSON(http.StatusOK, NullOmitZero{Data: nil, Name: "x"})
}

func ptrChildMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]*Child{"data": nil})
}

func ptrChildMapMixed(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]*Child{"data": nil, "ok": {X: 1}})
}

func ptrChildField(c *gin.Context) {
	c.JSON(http.StatusOK, PtrChildBox{Child: nil, Name: "x"})
}

func ptrChildSlice(c *gin.Context) {
	c.JSON(http.StatusOK, []*Child{nil, {X: 1}})
}

func childValue(c *gin.Context) {
	c.JSON(http.StatusOK, Child{X: 1})
}

func namedAny(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]Value{"data": nil, "name": "x"})
}

func namedAnyPtr(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]*Value{"data": nil})
}

func localIdent(c *gin.Context) {
	StatusOK := 7
	c.JSON(http.StatusOK, gin.H{"n": StatusOK, "ok": true})
}

func negLocalIdent(c *gin.Context) {
	StatusOK := 7
	c.JSON(http.StatusOK, gin.H{"n": -StatusOK, "ok": true})
}

func constLocalIdent(c *gin.Context) {
	const StatusOK = 7
	c.JSON(http.StatusOK, gin.H{"n": StatusOK, "ok": true})
}

func negHTTPStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"n": -http.StatusOK, "ok": true})
}

func ptrPtrChildMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]**Child{"data": nil})
}

func ptrPtrNamedAny(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]**Value{"data": nil})
}

func keyedArray(c *gin.Context) {
	c.JSON(http.StatusOK, [4]string{2: "c"})
}

func keyedStructSlice(c *gin.Context) {
	c.JSON(http.StatusOK, []Child{{X: 1}, 3: {X: 4}})
}

func keyedOutOfOrder(c *gin.Context) {
	c.JSON(http.StatusOK, []int{3: 5, 1: 2})
}

func keyedPtrChild(c *gin.Context) {
	c.JSON(http.StatusOK, []*Child{2: nil})
}

func keyedInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"tags": []any{2: nil}})
}

func keyedConstIndex(c *gin.Context) {
	const i = 2
	c.JSON(http.StatusOK, []any{i: nil})
}

func hugeSparse(c *gin.Context) {
	c.JSON(http.StatusOK, []int{1 << 30: 1})
}

func hugeArray(c *gin.Context) {
	c.JSON(http.StatusOK, [1 << 20]int{3: 1})
}

func hugeNested(c *gin.Context) {
	c.JSON(http.StatusOK, []HugeBox{1: {N: 1}})
}

func hugeInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"tags": []int{1 << 30: 1}})
}

func hugeInMapMixed(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ok": true, "tags": []int{1 << 30: 1}})
}

func emptyList(c *gin.Context) {
	c.JSON(http.StatusOK, []int{})
}

func negLocalUint8(c *gin.Context) {
	StatusOK := 7
	c.JSON(http.StatusOK, gin.H{"n": -uint8(StatusOK), "ok": true})
}

func negConstUint8(c *gin.Context) {
	const StatusOK = 7
	c.JSON(http.StatusOK, gin.H{"n": uint8(StatusOK), "ok": true})
}

func negHTTPUint8(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"n": uint8(http.StatusOK), "ok": true})
}

func keyedOmitArr(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitArr{1: {N: 1, A: [1]int{7}}})
}

func keyedOmitStruct(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitStruct{1: {N: 1, Inner: Child{X: 2}}})
}

func keyedOmitZeroArr(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitZeroArr{1: {N: 1, A: [1]int{7}}})
}

func keyedOmitSlice(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitSlice{1: {N: 1, S: []int{7}}})
}

func keyedOmitNamedArr(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitNamedArr{1: {N: 1, A: NamedArr{7}}})
}

func keyedOmitNamedInt(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitNamedInt{1: {X: 1}})
}

func hugeEmptyStructs(c *gin.Context) {
	c.JSON(http.StatusOK, [][16][16][16][16]Empty{1: {}})
}

func smallEmptyStructs(c *gin.Context) {
	c.JSON(http.StatusOK, [2][2]Empty{})
}

func emptyArray(c *gin.Context) {
	c.JSON(http.StatusOK, [4]int{})
}

func emptyArrayInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"a": [4]int{}})
}

func zeroArray(c *gin.Context) {
	c.JSON(http.StatusOK, [0]int{})
}

func hugeEmptyArray(c *gin.Context) {
	c.JSON(http.StatusOK, [1 << 20]int{})
}

func zeroArr1023(c *gin.Context) {
	c.JSON(http.StatusOK, [1023]int{})
}

func zeroArr1024(c *gin.Context) {
	c.JSON(http.StatusOK, [1024]int{})
}

func omitArr1020(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitArr1020{1: {}})
}

func omitArr1021(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitArr1021{1: {}})
}

func omitArr600(c *gin.Context) {
	c.JSON(http.StatusOK, []OmitArr600{1: {N: 1}})
}

func listShift(c *gin.Context) {
	c.JSON(http.StatusOK, []any{[1 << 20]int{}, "tail"})
}

func listShiftNil(c *gin.Context) {
	c.JSON(http.StatusOK, []any{nil, "tail"})
}

func listShiftSmall(c *gin.Context) {
	c.JSON(http.StatusOK, []any{[4]int{}, "tail"})
}

func sharedArrayBudget(c *gin.Context) {
	c.JSON(http.StatusOK, [][600]int{{}, {}})
}

func sharedArrayBudgetOK(c *gin.Context) {
	c.JSON(http.StatusOK, [][500]int{{}, {}})
}

func mapBudgetSkip(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"a": [600]int{}, "b": [600]int{}})
}

func mapBudgetExact(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"a": [1022]int{}})
}

func mapBudgetUnresolved(c *gin.Context) {
	code := 1
	c.JSON(http.StatusOK, gin.H{"ok": true, "big": [4]int{}, "skip": code})
}

func structBudgetEmpty(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"s": []R2BudgetStruct{{}}})
}

func structBudgetFields(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"s": R2BudgetStruct{A: [600]int{}, B: [600]int{}}})
}

func structBudgetOmit(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"s": R2OmitBudget{A: [600]int{}, B: [600]int{}}})
}

func partialArray(c *gin.Context) {
	c.JSON(http.StatusOK, [4]int{1, 2})
}

func partialArrayInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"a": [4]int{1, 2}})
}

func partialSlice(c *gin.Context) {
	c.JSON(http.StatusOK, []int{1, 2})
}

func zeroPtrChildArr(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"p": [2]PtrChildBox{}})
}

func zeroOmitPtrArr(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"p": [2]R2OmitPtrBox{}})
}

func zeroEmbed(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"o": [2]R2Outer{}})
}

func zeroEmbedTagged(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"o": [2]R2TaggedOuter{}})
}

func zeroTimeArray(c *gin.Context) {
	c.JSON(http.StatusOK, [2]time.Time{})
}

func zeroTimeInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"t": [2]time.Time{}})
}

func zeroDurationInMap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"d": [2]time.Duration{}})
}

func zeroTimeGap(c *gin.Context) {
	c.JSON(http.StatusOK, []TimeOmit{1: {}})
}

func r3NilEmbedPtr(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R3Node{})
}

func r3NilEmbedPtrFields(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": [1]R3OuterP{}})
}

func r3Diamond(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R3E16{})
}

func r3HugeArrMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"a": [1 << 20]int{}, "b": 1})
}

func r3HugeArrStruct(c *gin.Context) {
	c.JSON(http.StatusOK, R3HugeArrBox{A: [1 << 20]int{}, B: 1})
}

func r3Dominance(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R3Outer{X: "set"}})
}

func r3EmbedGap(c *gin.Context) {
	c.JSON(http.StatusOK, []R2Outer{1: {}})
}

func r3EmbedGapTagged(c *gin.Context) {
	c.JSON(http.StatusOK, []R2TaggedOuter{1: {}})
}

func r4NilPtrDom(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R4DomO{})
}

func r4NilPtrDomMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": [1]R4DomO{}})
}

func r4NilPtrDomGap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": []R4DomO{1: {}}})
}

func r4OmitStructLit(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"f": R4Foo{}})
}

func r4OmitStructGap(c *gin.Context) {
	c.JSON(http.StatusOK, []R4Foo{1: {}})
}

func r4OmitArrGap(c *gin.Context) {
	c.JSON(http.StatusOK, []R4OmitArr1{1: {}})
}

func r4TaggedEmbed(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": [1]R4TaggedOuter{}})
}

func r4TaggedEmbedSchema(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R4TaggedOuter{})
}

func r5XMLNamed(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R5XMLNamed{})
}

func r5JSONNamed(c *gin.Context) {
	c.JSON(http.StatusOK, R5JSONNamed{})
}

func r5NilPtrShadow(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R5ShadowOuter{})
}

func r5NilPtrShadowMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R5ShadowOuter{}})
}

func r5NilPtrShadowRev(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R5ShadowOuterRev{}})
}

func r6XMLJsonRename(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R6XMLJsonRename{})
}

func r6JSONRename(c *gin.Context) {
	c.JSON(http.StatusOK, R6XMLJsonRename{})
}

func r6OmitEmptyDom(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R6OmitOuter{})
}

func r6OmitEmptyDomMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R6OmitOuter{}})
}

func r6OmitEmptyDomRev(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R6OmitOuterRev{}})
}

func r6OmitEmptyVal(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R6OmitValOuter{}})
}

func r6OmitZeroDom(c *gin.Context) {
	c.JSON(http.StatusOK, [1]R6OZOuter{})
}

func r6OmitZeroDomMap(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R6OZOuter{}})
}

func r6OmitZeroDomRev(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R6OZOuterRev{}})
}

func r7XMLJSONTagFallback(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R7JSONTagOnly{})
}

func r7JSONTagFallback(c *gin.Context) {
	c.JSON(http.StatusOK, R7JSONTagOnly{})
}

func r7XMLJSONTagLit(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R7XMLWrap{S: R7JSONTagOnly{}})
}

func r7XMLJSONOmitDom(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R7XMLDomOuter{})
}

func r7JSONOmitDom(c *gin.Context) {
	c.JSON(http.StatusOK, R7XMLDomOuter{})
}

func r8EmbedLit(c *gin.Context) {
	c.JSON(http.StatusOK, R8Outer{R8Inner: R8Inner{X: 1}})
}

func r8EmbedPtrLit(c *gin.Context) {
	c.JSON(http.StatusOK, R8POuter{R8Inner: &R8Inner{X: 1}})
}

func r8EmbedPtrNil(c *gin.Context) {
	c.JSON(http.StatusOK, map[string]any{"o": R8POuter{R8Inner: nil}})
}

func r8EmbedTagged(c *gin.Context) {
	c.JSON(http.StatusOK, R8Tagged{R8Inner: R8Inner{X: 1}})
}

func r8XMLEmbedLit(c *gin.Context) {
	c.Header("Content-Type", "application/xml")
	enc := xml.NewEncoder(c.Writer)
	enc.Encode(R8XMLOuter{R8XMLInner: R8XMLInner{X: 1}})
}

func r8XMLEmbedJSON(c *gin.Context) {
	c.JSON(http.StatusOK, R8XMLOuter{R8XMLInner: R8XMLInner{X: 1}})
}

func r8EmbedShadow(c *gin.Context) {
	c.JSON(http.StatusOK, R8Shadow{R8Inner: R8Inner{X: 1}})
}

func r9OuterUnresolved(c *gin.Context) {
	var a R9A
	var b R9B
	c.JSON(http.StatusOK, R9Outer{R9A: a, R9B: b, X: 3})
}

func r9OuterUnset(c *gin.Context) {
	c.JSON(http.StatusOK, R9Outer{R9A: R9A{}, R9B: R9B{}})
}

func r9Outer2Unset(c *gin.Context) {
	c.JSON(http.StatusOK, R9Outer2{R9DA: R9DA{}, R9DB: R9DB{}})
}

func r9Conflict(c *gin.Context) {
	c.JSON(http.StatusOK, R9Conflict{R9A: R9A{}, R9B: R9B{}})
}

func r9OmitEmptyAfter(c *gin.Context) {
	c.JSON(http.StatusOK, R9OV{R9IV: R9IV{X: 1, Y: 2}, X: 0})
}

func r9OmitEmptyBefore(c *gin.Context) {
	c.JSON(http.StatusOK, R9OV{X: 0, R9IV: R9IV{X: 1, Y: 2}})
}

func r9OmitZeroAfter(c *gin.Context) {
	c.JSON(http.StatusOK, R9OZ{R9IZ: R9IZ{X: 1, Y: 2}, X: 0})
}

func r9OmitZeroBefore(c *gin.Context) {
	c.JSON(http.StatusOK, R9OZ{X: 0, R9IZ: R9IZ{X: 1, Y: 2}})
}

func r9OmitNilPtr(c *gin.Context) {
	one := 1
	c.JSON(http.StatusOK, R9OX{R9IX: R9IX{X: &one, Y: 2}, X: nil})
}
