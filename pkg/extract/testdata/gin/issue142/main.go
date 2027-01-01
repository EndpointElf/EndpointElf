package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Widget struct {
	Name string `json:"name"`
}

func mw(c *gin.Context) {
	if c.GetHeader("X-MW") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func end(c *gin.Context) {
	c.JSON(http.StatusCreated, Widget{Name: "a"})
}

func main() {
	r := gin.New()
	add := func(p string, m gin.HandlerFunc, h gin.HandlerFunc) {
		r.GET(p, m, h)
	}
	add("/last", mw, end)
	_ = r.Run()
}
