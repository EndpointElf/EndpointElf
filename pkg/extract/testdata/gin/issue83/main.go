package main

import (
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
