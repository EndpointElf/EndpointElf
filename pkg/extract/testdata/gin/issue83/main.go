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
