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

func childMW(c *gin.Context) {
	if c.GetHeader("X-Child") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func namedChildMW(m *gin.RouterGroup, p string) {
	inner := m.Group("/namedmw")
	inner.Use(childMW)
	inner.GET(p, end)
}

func main() {
	r := gin.New()
	add := func(p string, m gin.HandlerFunc, h gin.HandlerFunc) {
		r.GET(p, m, h)
	}
	add("/last", mw, end)

	early := func(p string, h gin.HandlerFunc) {
		r.GET(p, h)
	}
	early("/early", end)
	r.Use(mw)
	early("/late", end)

	static := func(p string) {
		r.Static(p, "./static")
		r.StaticFile(p+"/index.html", "./index.html")
	}
	static("/assets")

	ga := r.Group("/a")
	gb := r.Group("/b")
	addG := func(m *gin.RouterGroup, p string) {
		inner := m.Group("/inner")
		inner.GET(p, end)
	}
	addG(ga, "/x")
	addG(gb, "/y")
	outerG := func(m *gin.RouterGroup) {
		add := func(p string) {
			inner := m.Group("/cap")
			inner.GET(p, end)
		}
		add("/z")
	}
	outerG(ga)
	namedChildMW(ga, "/x")
	addGMW := func(m *gin.RouterGroup, p string) {
		inner := m.Group("/closuremw")
		inner.Use(childMW)
		inner.GET(p, end)
	}
	addGMW(ga, "/y")
	addGMW(gb, "/y")

	_ = r.Run()
}
