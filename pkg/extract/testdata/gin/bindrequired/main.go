package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// Note is used as both a Gin bind target and a JSON response. Text is
// required on the response (no omitempty) and optional on the request
// (no binding:"required"), so the request component must split.
type Note struct {
	Text string `json:"text" form:"text" xml:"text" yaml:"text"`
	Hint string `json:"hint,omitempty" form:"hint" xml:"hint" yaml:"hint"`
}

// Shared is used as both request and response. Name is required both
// ways, so the request reuses the response component.
type Shared struct {
	Name string `json:"name" binding:"required"`
}

// Forced uses json omitempty with binding:"required": the request marks
// title required while the response does not.
type Forced struct {
	Title string `json:"title,omitempty" binding:"required"`
}

// Child is nested under Parent in the request body.
type Child struct {
	Code string `json:"code" binding:"required"`
	Meta string `json:"meta"`
}

type Parent struct {
	Child Child `json:"child"`
}

// Node is recursive. Value is required both ways and Next is omitempty
// both ways, so the request reuses the response component.
type Node struct {
	Value string `json:"value" binding:"required"`
	Next  *Node  `json:"next,omitempty"`
}

func main() {
	r := gin.New()
	r.POST("/note", note)
	r.POST("/shared", shared)
	r.POST("/forced", forced)
	r.POST("/nested", nested)
	r.POST("/node", node)
	r.POST("/form", formNote)
	r.POST("/xml", xmlNote)
	r.POST("/yaml", yamlNote)
	r.POST("/toml", tomlNote)
	r.POST("/bson", bsonNote)
	r.POST("/negotiate", negotiateNote)
}

func note(c *gin.Context) {
	var in Note
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, in)
}

func shared(c *gin.Context) {
	var in Shared
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, in)
}

func forced(c *gin.Context) {
	var in Forced
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, in)
}

func nested(c *gin.Context) {
	var in Parent
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, in)
}

func node(c *gin.Context) {
	var in Node
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, in)
}

func formNote(c *gin.Context) {
	var in Note
	_ = c.MustBindWith(&in, binding.Form)
	c.Status(http.StatusOK)
}

func xmlNote(c *gin.Context) {
	var in Note
	_ = c.BindXML(&in)
	c.Status(http.StatusOK)
}

func yamlNote(c *gin.Context) {
	var in Note
	_ = c.BindYAML(&in)
	c.Status(http.StatusOK)
}

func tomlNote(c *gin.Context) {
	var in Note
	_ = c.BindTOML(&in)
	c.Status(http.StatusOK)
}

func bsonNote(c *gin.Context) {
	var in Note
	_ = c.MustBindWith(&in, binding.BSON)
	c.Status(http.StatusOK)
}

func negotiateNote(c *gin.Context) {
	var in Note
	_ = c.ShouldBind(&in)
	c.JSON(http.StatusOK, in)
}
