package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.New()

	r.Group("/p1").
		Group("/p2").
		Group("/p3").
		Group("/p4").
		Group("/p5").
		Group("/p6").
		Group("/p7").
		Group("/p8").
		Group("/p9").
		Group("/p10").
		Group("/p11").
		Group("/p12").
		Group("/p13").
		Group("/p14").
		Group("/p15").
		Group("/p16").
		GET("/leaf", leaf)

	rec := build(4)
	rec.GET("/ok", leaf)

	api := r.Group("/api")
	v1 := api.Group("/v1")
	v1.GET("/users", listUsers)
	v1.GET("/users/:id", getUser)

	register(r.Group("/v1"))
	register(r.Group("/legacy"))

	g := newAPI(r)
	g.GET("/status", status)

	admin := r.Group("/admin")
	nested := admin.Group("/stats")
	nested.GET("", stats)

	a, b := groups(r)
	a.GET("/a", leaf)
	b.GET("/b", leaf)

	outer(r.Group("/hv1"))

	rg := buildGroup(3, r)
	rg.GET("/built", leaf)
}

func build(n int) *gin.Engine {
	if n == 0 {
		return gin.New()
	}
	return build(n - 1)
}

func buildGroup(n int, r *gin.Engine) *gin.RouterGroup {
	if n == 0 {
		return r.Group("/okg")
	}
	return buildGroup(n-1, r)
}

func groups(r *gin.Engine) (*gin.RouterGroup, *gin.RouterGroup) {
	return r.Group("/rv1"), r.Group("/rv2")
}

func register(g *gin.RouterGroup) {
	g.GET("/users", listUsers)
	g.GET("/users/:id", getUser)
}

func newAPI(r *gin.Engine) *gin.RouterGroup {
	return r.Group("/svc")
}

func outer(g *gin.RouterGroup) {
	alias := g
	inner(alias)
}

func inner(g *gin.RouterGroup) {
	g.GET("/users", listUsers)
}

func listUsers(c *gin.Context) { c.Status(http.StatusOK) }
func getUser(c *gin.Context)   { c.Status(http.StatusOK) }
func status(c *gin.Context)    { c.Status(http.StatusOK) }
func stats(c *gin.Context)     { c.Status(http.StatusOK) }
func leaf(c *gin.Context)      { c.Status(http.StatusNoContent) }
