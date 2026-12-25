package main

import (
	"net/http"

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
