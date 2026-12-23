package main

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// CreateAppRequest is the issue #37 reproduction destination type.
type CreateAppRequest struct {
	Name        string `json:"name" form:"name" binding:"required"`
	Description string `json:"description" form:"description"`
}

type Paging struct {
	Limit int  `form:"limit"`
	Since uint `form:"since"`
}

type HeaderReq struct {
	Token string `header:"X-Token"`
}

type UriReq struct {
	ID string `uri:"id"`
}

type FormOnly struct {
	Title string `form:"title"`
}

type NoteReq struct {
	Note string `json:"note"`
}

func main() {
	r := gin.New()
	r.POST("/application", createApp)
	r.DELETE("/application/:id", deleteApp)
	r.POST("/must-json", mustJSON)
	r.POST("/should-json", shouldJSON)
	r.POST("/must-form", mustForm)
	r.GET("/must-query", mustQuery)
	r.GET("/should-query", shouldQuery)
	r.GET("/bind-query", bindQuery)
	r.GET("/headers", bindHeader)
	r.GET("/uri/:id", bindUri)
	r.POST("/should-bind-with", shouldBindWithJSON)
	r.POST("/bind-with", bindWithDeprecated)
	r.GET("/abort-error", abortError)
	r.GET("/abort-helper", abortHelper)
	r.GET("/abort-pure", abortPure)
	r.POST("/bind-xml", bindXML)
	r.POST("/should-yaml", shouldYAML)
	r.GET("/query-shortcut", queryShortcut)
	r.POST("/password", changePassword)
	r.POST("/ptr-bind", ptrBind)
	r.POST("/star-bind", starBind)
	r.POST("/leak-a", leakA)
	r.POST("/leak-b", leakB)
}

func createApp(c *gin.Context) {
	var req CreateAppRequest
	if err := bind(c, &req); err != nil {
		return
	}
	c.JSON(http.StatusOK, req)
}

func deleteApp(c *gin.Context) {
	withID(c, "id", func(id uint) {
		if id == 0 {
			c.AbortWithError(http.StatusNotFound, errors.New("missing"))
			return
		}
		if !successOrAbort(c, 404, errors.New("gone")) {
			return
		}
		// Success path writes nothing; Gin replies 200.
	})
}

func mustJSON(c *gin.Context) {
	var req CreateAppRequest
	if err := c.MustBindWith(&req, binding.JSON); err != nil {
		return
	}
	c.JSON(http.StatusCreated, req)
}

func shouldJSON(c *gin.Context) {
	var req CreateAppRequest
	_ = c.ShouldBindWith(&req, binding.JSON)
	c.JSON(http.StatusOK, req)
}

func mustForm(c *gin.Context) {
	var req FormOnly
	_ = c.MustBindWith(&req, binding.Form)
	c.Status(http.StatusOK)
}

func mustQuery(c *gin.Context) {
	var p Paging
	_ = c.MustBindWith(&p, binding.Query)
	c.Status(http.StatusOK)
}

func shouldQuery(c *gin.Context) {
	var p Paging
	_ = c.ShouldBindQuery(&p)
	c.Status(http.StatusOK)
}

func bindQuery(c *gin.Context) {
	var p Paging
	_ = c.BindQuery(&p)
	c.Status(http.StatusOK)
}

func bindHeader(c *gin.Context) {
	var h HeaderReq
	_ = c.ShouldBindHeader(&h)
	c.Status(http.StatusOK)
}

func bindUri(c *gin.Context) {
	var u UriReq
	_ = c.BindUri(&u)
	c.Status(http.StatusOK)
}

func shouldBindWithJSON(c *gin.Context) {
	var req CreateAppRequest
	_ = c.ShouldBindWith(&req, binding.JSON)
	c.Status(http.StatusOK)
}

func bindWithDeprecated(c *gin.Context) {
	var req CreateAppRequest
	_ = c.BindWith(&req, binding.JSON)
	c.Status(http.StatusOK)
}

func abortError(c *gin.Context) {
	c.AbortWithError(http.StatusNotFound, errors.New("gone"))
}

func abortHelper(c *gin.Context) {
	successOrAbort(c, http.StatusBadRequest, errors.New("bad"))
	successOrAbort(c, 500, errors.New("oops"))
	c.Status(http.StatusOK)
}

func abortPure(c *gin.Context) {
	c.AbortWithStatusPureJSON(http.StatusConflict, gin.H{"error": "x"})
}

func bindXML(c *gin.Context) {
	var req CreateAppRequest
	_ = c.BindXML(&req)
	c.Status(http.StatusOK)
}

func shouldYAML(c *gin.Context) {
	var req CreateAppRequest
	_ = c.ShouldBindYAML(&req)
	c.Status(http.StatusOK)
}

func queryShortcut(c *gin.Context) {
	var elevate Paging
	_ = c.BindQuery(&elevate)
	c.Status(http.StatusOK)
}

func changePassword(c *gin.Context) {
	var req CreateAppRequest
	if err := bind(c, &req); err != nil {
		return
	}
	if req.Name == "" {
		c.AbortWithError(http.StatusBadRequest, errors.New("empty"))
		return
	}
	if !successOrAbort(c, http.StatusInternalServerError, errors.New("db")) {
		return
	}
}

func ptrBind(c *gin.Context) {
	var req CreateAppRequest
	p := &req
	bindPtr(c, p)
	c.Status(http.StatusOK)
}

func starBind(c *gin.Context) {
	var req CreateAppRequest
	p := &req
	pp := &p
	_ = c.MustBindWith(*pp, binding.JSON)
	c.Status(http.StatusOK)
}

func leakA(c *gin.Context) {
	var req CreateAppRequest
	fillJSON(c, &req)
	c.Status(http.StatusOK)
}

func leakB(c *gin.Context) {
	var req NoteReq
	fillJSON(c, &req)
	c.Status(http.StatusOK)
}

// bind is the gotify-style helper: any-typed dest, several content types.
func bind(ctx *gin.Context, obj any) error {
	switch ctx.ContentType() {
	case binding.MIMEJSON:
		return ctx.MustBindWith(obj, binding.JSON)
	case binding.MIMEMultipartPOSTForm:
		return ctx.MustBindWith(obj, binding.FormMultipart)
	default:
		return ctx.MustBindWith(obj, binding.Form)
	}
}

func bindPtr(ctx *gin.Context, obj any) {
	x := obj
	_ = ctx.MustBindWith(x, binding.JSON)
}

func fillJSON(ctx *gin.Context, obj any) {
	_ = ctx.MustBindWith(obj, binding.JSON)
}

func withID(ctx *gin.Context, name string, f func(id uint)) {
	if ctx.Param(name) == "" {
		ctx.AbortWithError(400, errors.New("invalid id"))
		return
	}
	f(1)
}

func successOrAbort(ctx *gin.Context, code int, err error) bool {
	if err != nil {
		ctx.AbortWithError(code, err)
	}
	return err == nil
}
