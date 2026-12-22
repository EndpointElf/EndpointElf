package main

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// QueryJSONOnly has only a json tag. Gin query binding uses the form tag or
// the Go field name, so the accepted key is Name.
type QueryJSONOnly struct {
	Name string `json:"name"`
}

type FormOnly struct {
	Title string `form:"title"`
}

type DualRep struct {
	JSONName string `json:"json_name" form:"form_name"`
}

type IgnoredEmbed struct {
	*IgnoredEmbed `form:"-"`
	Limit         int `form:"limit"`
}

type RecurseEmbed struct {
	*RecurseEmbed
	Limit int `form:"limit"`
}

type FormNode struct {
	Child *FormNode  `form:"child"`
	Kids  []FormNode `form:"kids"`
	Name  string     `form:"name"`
}

type FormAnonOuter struct {
	Nested struct {
		Parent *FormAnonOuter `form:"parent"`
		Note   string         `form:"note"`
	}
	Title string `form:"title"`
}

type XMLNode struct {
	Child *XMLNode `xml:"child"`
	Name  string   `xml:"name"`
}

// XMLJSONTag has a json tag and no xml tag. encoding/xml uses the Go field
// name, not the json tag. Title has an explicit xml name.
type XMLJSONTag struct {
	Name  string `json:"json_name"`
	Title string `xml:"xml_title"`
}

// JSON is a local binding.XML value whose name matches binding.JSON.
var JSON = binding.XML

func main() {
	r := gin.New()
	r.GET("/query-json-tag", queryJSONTag)
	r.POST("/must-form-title", mustFormTitle)
	r.POST("/dual-json", dualJSON)
	r.POST("/dual-form", dualForm)
	r.POST("/bind-cycle", bindCycle)
	r.POST("/local-json-name", localJSONName)
	r.GET("/ignored-embed", ignoredEmbed)
	r.GET("/recurse-embed", recurseEmbed)
	r.GET("/repeat-helper", repeatHelper)
	r.GET("/switch-abort", switchAbort)
	r.GET("/tagless-switch-abort", taglessSwitchAbort)
	r.GET("/tagless-switch-default", taglessSwitchDefault)
	r.GET("/range-abort", rangeAbort)
	r.GET("/for-abort", forAbort)
	r.GET("/http-error", httpErrorGin)
	r.GET("/maybe-callback", maybeCallback)
	r.POST("/helper-body-order", helperBodyOrder)
	r.GET("/reassign-code", reassignCode)
	r.GET("/swap-code", swapCode)
	r.GET("/branch-rebind", branchRebind)
	r.GET("/branch-rebind-unknown", branchRebindUnknown)
	r.POST("/xml-json-tag", xmlJSONTag)
	r.POST("/form-recursive", formRecursive)
	r.POST("/form-anon-recursive", formAnonRecursive)
	r.POST("/form-anon-inline", formAnonInline)
	r.POST("/xml-recursive", xmlRecursive)
	r.GET("/method-helper-reentry", methodHelperReentry)
}

func queryJSONTag(c *gin.Context) {
	var q QueryJSONOnly
	_ = c.ShouldBindQuery(&q)
	c.Status(http.StatusOK)
}

func mustFormTitle(c *gin.Context) {
	var req FormOnly
	_ = c.MustBindWith(&req, binding.Form)
	c.Status(http.StatusOK)
}

func dualJSON(c *gin.Context) {
	var req DualRep
	_ = c.MustBindWith(&req, binding.JSON)
	c.Status(http.StatusOK)
}

func dualForm(c *gin.Context) {
	var req DualRep
	_ = c.MustBindWith(&req, binding.Form)
	c.Status(http.StatusOK)
}

func bindCycle(c *gin.Context) {
	var req FormOnly
	a := binding.JSON
	b := a
	a = b
	_ = c.ShouldBindWith(&req, a)
	c.Status(http.StatusOK)
}

func localJSONName(c *gin.Context) {
	var req FormOnly
	_ = c.ShouldBindWith(&req, JSON)
	c.Status(http.StatusOK)
}

func ignoredEmbed(c *gin.Context) {
	var q IgnoredEmbed
	_ = c.ShouldBindQuery(&q)
	c.Status(http.StatusOK)
}

func recurseEmbed(c *gin.Context) {
	var q RecurseEmbed
	_ = c.ShouldBindQuery(&q)
	c.Status(http.StatusOK)
}

func abort404(c *gin.Context) {
	c.AbortWithStatus(http.StatusNotFound)
}

func repeatHelper(c *gin.Context) {
	if c.Query("once") != "" {
		abort404(c)
	}
	abort404(c)
}

func switchAbort(c *gin.Context) {
	switch c.Query("deny") {
	case "yes":
		c.AbortWithError(http.StatusNotFound, errors.New("no"))
	}
}

func taglessSwitchAbort(c *gin.Context) {
	switch {
	case c.Query("deny") == "yes":
		c.AbortWithStatus(http.StatusNotFound)
	}
}

func taglessSwitchDefault(c *gin.Context) {
	switch {
	case c.Query("deny") == "yes":
		c.AbortWithStatus(http.StatusNotFound)
	default:
		c.AbortWithStatus(http.StatusInternalServerError)
	}
}

func rangeAbort(c *gin.Context) {
	for range c.QueryArray("x") {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
}

func forAbort(c *gin.Context) {
	for c.Query("deny") == "yes" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
}

func httpErrorGin(c *gin.Context) {
	http.Error(c.Writer, "failed", http.StatusInternalServerError)
}

func maybe(c *gin.Context, f func()) {
	if c.Query("do") != "" {
		f()
	}
}

func maybeCallback(c *gin.Context) {
	maybe(c, func() { c.AbortWithError(http.StatusNotFound, errors.New("no")) })
}

func bindForm(c *gin.Context, obj any) {
	_ = c.MustBindWith(obj, binding.Form)
}

func bindJSON(c *gin.Context, obj any) {
	_ = c.MustBindWith(obj, binding.JSON)
}

func helperBodyOrder(c *gin.Context) {
	var req DualRep
	bindForm(c, &req)
	bindJSON(c, &req)
	c.Status(http.StatusOK)
}

func reassign(c *gin.Context, code int) {
	code = 500
	c.AbortWithStatus(code)
}

func reassignCode(c *gin.Context) {
	reassign(c, 404)
}

func swap(c *gin.Context, a, b int) {
	a, b = b, a
	c.AbortWithStatus(a)
}

func swapCode(c *gin.Context) {
	swap(c, 404, 500)
}

func branch(c *gin.Context, a, b int) {
	if c.Query("change") != "" {
		a = b
	}
	c.AbortWithStatus(a)
}

func branchRebind(c *gin.Context) {
	branch(c, 400, 500)
}

func branchRebindUnknown(c *gin.Context) {
	branch(c, 400, c.GetInt("code"))
}

func xmlJSONTag(c *gin.Context) {
	var x XMLJSONTag
	_ = c.ShouldBindWith(&x, binding.XML)
	c.Status(http.StatusOK)
}

func formRecursive(c *gin.Context) {
	var n FormNode
	_ = c.ShouldBindWith(&n, binding.Form)
	c.Status(http.StatusOK)
}

func formAnonRecursive(c *gin.Context) {
	var n FormAnonOuter
	_ = c.ShouldBindWith(&n, binding.Form)
	c.Status(http.StatusOK)
}

func formAnonInline(c *gin.Context) {
	var n struct {
		Child *struct {
			Name string    `form:"name"`
			Next *FormNode `form:"next"`
		} `form:"child"`
		Title string `form:"title"`
	}
	_ = c.ShouldBindWith(&n, binding.Form)
	c.Status(http.StatusOK)
}

func xmlRecursive(c *gin.Context) {
	var n XMLNode
	_ = c.ShouldBindWith(&n, binding.XML)
	c.Status(http.StatusOK)
}

func methodByRequest(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		c.AbortWithStatus(http.StatusTeapot)
		return
	}
	c.Status(http.StatusOK)
}

func methodHelperReentry(c *gin.Context) {
	methodByRequest(c)
	c.Request.Method = http.MethodPost
	methodByRequest(c)
}
