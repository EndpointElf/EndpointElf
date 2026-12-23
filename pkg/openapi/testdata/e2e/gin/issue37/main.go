package main

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

type CreateAppRequest struct {
	Name string `json:"name" form:"name" binding:"required"`
}

type Paging struct {
	Limit int  `form:"limit"`
	Since uint `form:"since"`
}

func main() {
	r := gin.New()
	r.POST("/application", createApp)
	r.DELETE("/application/:id", deleteApp)
	r.GET("/message", getMessages)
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
		// Success path writes nothing; Gin replies 200.
	})
}

func getMessages(c *gin.Context) {
	params := &Paging{Limit: 100}
	if err := c.MustBindWith(params, binding.Query); err != nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"limit": params.Limit})
}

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

func withID(ctx *gin.Context, name string, f func(id uint)) {
	if ctx.Param(name) == "" {
		ctx.AbortWithError(400, errors.New("invalid id"))
		return
	}
	f(1)
}
