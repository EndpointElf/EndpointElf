package main

import (
	"net/http"
	"time"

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

// Draft is request-only. Body is optional on bind, so the component keeps
// the original name instead of DraftRequest.
type Draft struct {
	Body string `json:"body"`
}

// ForcedRequest is a real type whose name matches the synthetic suffix
// that dual-use Forced would otherwise take.
type ForcedRequest struct {
	Mark string `json:"mark"`
}

type Meta struct {
	Note string `json:"note"`
}

type Review struct {
	Name  string    `json:"name" binding:"omitnil,required"`
	Skip  Child     `json:"skip" binding:"-"`
	Items []Child   `json:"items"`
	Dived []Child   `json:"dived" binding:"dive"`
	Child Child     `json:"child" binding:"required"`
	Meta  Meta      `json:"meta" binding:"required"`
	Ptr   *Child    `json:"ptr" binding:"required"`
	At    time.Time `json:"at" binding:"required"`
}

type BSONForced struct {
	Title string `bson:"title,omitempty" json:"title,omitempty" binding:"required"`
}

// Leaf is used for skip-before-keep, optional embeds, structonly, and dive depth.
type Leaf struct {
	Code string `json:"code,omitempty" binding:"required"`
}

// Recurse embeds itself. Flattening must not recurse without a visit guard.
type Recurse struct {
	*Recurse
	Text string `json:"text" binding:"required"`
}

// SkipKeep walks a skipped *Leaf before a validated *Leaf of the same type.
type SkipKeep struct {
	Skip *Leaf `json:"skip,omitempty" binding:"-"`
	Keep *Leaf `json:"keep,omitempty"`
}

type Holder struct {
	Inner Leaf            `json:"inner" binding:"structonly"`
	Ptr   *Leaf           `json:"ptr" binding:"required,structonly"`
	One   [][]Leaf        `json:"one" binding:"dive"`
	Two   [][]Leaf        `json:"two" binding:"dive,dive"`
	Dived map[string]Leaf `json:"dived" binding:"dive"`
	Plain map[string]Leaf `json:"plain"`
}

// Envelope flattens an optional pointer embed; {} is accepted for the
// promoted code field. Extra forces a request-specific required list.
type Envelope struct {
	*Leaf
	Extra string `json:"extra,omitempty" binding:"required"`
}

type ChildMap map[string]Child

// Date is a defined time.Time; required applies like time.Time.
type Date time.Time

type Dated struct {
	Day Date `json:"day" binding:"required"`
}

type Middle struct {
	Leaf Leaf `json:"leaf,omitempty" binding:"omitzero"`
}

type Root struct {
	Middle Middle `json:"middle"`
}

type EmbedSkip struct {
	Child `binding:"-"`
}

type DiveOmit struct {
	Items []Leaf `json:"items" binding:"dive,omitzero"`
	Keep  Leaf   `json:"keep"`
}

type Cycle struct {
	Next *Cycle `json:"next"`
	Code string `json:"code" binding:"required"`
}

type CycleWrap struct {
	Skip Cycle `json:"skip" binding:"-"`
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
	r.POST("/draft", draft)
	r.GET("/forced-request", forcedRequest)
	r.POST("/review", review)
	r.POST("/bson-forced", bsonForced)
	r.POST("/recurse", recurse)
	r.POST("/skip-keep", skipKeep)
	r.POST("/holder", holder)
	r.POST("/envelope", envelope)
	r.POST("/map", mapBody)
	r.POST("/named-map", namedMap)
	r.POST("/ptr-map", ptrMap)
	r.POST("/slice", sliceBody)
	r.POST("/map-slice", mapSlice)
	r.POST("/root", root)
	r.POST("/dated", dated)
	r.POST("/embed-skip", embedSkip)
	r.POST("/dive-omit", diveOmit)
	r.POST("/cycle-skip", cycleSkip)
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

func draft(c *gin.Context) {
	var in Draft
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func forcedRequest(c *gin.Context) {
	c.JSON(http.StatusOK, ForcedRequest{Mark: "x"})
}

func review(c *gin.Context) {
	var in Review
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func bsonForced(c *gin.Context) {
	var in BSONForced
	_ = c.MustBindWith(&in, binding.BSON)
	c.Status(http.StatusOK)
}

func recurse(c *gin.Context) {
	var in Recurse
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func skipKeep(c *gin.Context) {
	var in SkipKeep
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func holder(c *gin.Context) {
	var in Holder
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func envelope(c *gin.Context) {
	var in Envelope
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func mapBody(c *gin.Context) {
	var in map[string]Child
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func namedMap(c *gin.Context) {
	var in ChildMap
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func ptrMap(c *gin.Context) {
	var in *map[string]Child
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func sliceBody(c *gin.Context) {
	var in []Child
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func mapSlice(c *gin.Context) {
	var in []map[string]Child
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func root(c *gin.Context) {
	var in Root
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func dated(c *gin.Context) {
	var in Dated
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func embedSkip(c *gin.Context) {
	var in EmbedSkip
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func diveOmit(c *gin.Context) {
	var in DiveOmit
	_ = c.ShouldBindJSON(&in)
	c.Status(http.StatusOK)
}

func cycleSkip(c *gin.Context) {
	var in CycleWrap
	_ = c.ShouldBindJSON(&in)
	c.JSON(http.StatusOK, Cycle{})
}
