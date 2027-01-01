package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Widget struct {
	Name string `json:"name"`
}

type Route struct {
	Method  string
	Path    string
	Handler gin.HandlerFunc
}

func get(c *gin.Context) {
	c.JSON(http.StatusOK, Widget{})
}

func nocontent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func auth(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func mw(c *gin.Context) {
	if c.GetHeader("X-MW") == "" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Next()
}

func main() {
	r := gin.New()
	g := r.Group("/api")
	g.Use(auth)
	local := []Route{
		{Method: http.MethodGet, Path: "/widgets", Handler: get},
		{Method: "POST", Path: "/gadgets", Handler: nocontent},
	}
	for _, rt := range local {
		g.Handle(rt.Method, rt.Path, mw, rt.Handler)
	}
	_ = r.Run()
}
