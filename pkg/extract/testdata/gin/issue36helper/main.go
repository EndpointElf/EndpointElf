package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type ErrorBody struct {
	Error string `json:"error"`
}

func main() {
	r := gin.New()
	r.POST("/fail", fail)
	r.GET("/abort", abortHelper)
	r.GET("/chain", chained)
	r.GET("/method", (&api{}).handle)
}

func fail(c *gin.Context) {
	writeJSON(c, http.StatusInternalServerError, ErrorBody{Error: "fail"})
}

func writeJSON(c *gin.Context, code int, body ErrorBody) {
	c.JSON(code, body)
}

func abortHelper(c *gin.Context) {
	abortJSON(c, http.StatusInternalServerError, ErrorBody{Error: "abort"})
}

func abortJSON(c *gin.Context, code int, body ErrorBody) {
	c.AbortWithStatusJSON(code, body)
}

func chained(c *gin.Context) {
	viaJSON(c, http.StatusCreated, ErrorBody{Error: "created"})
}

func viaJSON(c *gin.Context, code int, body ErrorBody) {
	writeJSON(c, code, body)
}

type api struct{}

func (a *api) handle(c *gin.Context) {
	a.writeJSON(c, http.StatusNoContent, ErrorBody{Error: "empty"})
}

func (a *api) writeJSON(c *gin.Context, code int, body ErrorBody) {
	c.JSON(code, body)
}
