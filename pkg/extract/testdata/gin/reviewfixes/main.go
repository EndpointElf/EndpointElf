package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type BindReq struct {
	Name string `json:"name" form:"name"`
}

func main() {
	r := gin.New()

	r.Match([]string{"GET", "POST"}, "/items", items)
	r.StaticFS("/public", http.Dir("./public"))
	r.StaticFileFS("/robots.txt", "./robots.txt", http.Dir("."))

	r.Group("/api/").GET("", apiRoot)
	r.Group("/api").Group("../gone").GET("/x", gone)

	r.GET("/slice", []gin.HandlerFunc{auth, items}...)
	r.Use([]gin.HandlerFunc{logging}...)
	r.Group("/gslice", []gin.HandlerFunc{auth}...).GET("/in", items)

	r.GET("/early", items)
	r.Use(auth)
	r.GET("/late", items)

	prefix := "/local"
	r.Group(prefix).GET("/users", items)

	registerDynamic(r, dynPrefix())

	mount(r.Group("/v1"))
	mount(r.Group("/legacy"))

	g := wrap(r)
	g.GET("/wrapped", items)

	r.GET("/v:version/users", versioned)
	r.GET("/users/:user-id", userByID)

	gin := r
	gin.GET("/named", items)

	r.GET("/bind-get", bindGet)
	r.POST("/bind-post", bindPost)
	r.POST("/bindjson-silent", bindJSONSilent)
	r.POST("/shouldbindjson-silent", shouldBindJSONSilent)

	r.GET("/fmt", fmtString)
	r.GET("/plain", plainString)
	r.GET("/hdr", headers)
	r.GET("/typed", typedCtx)
}

func dynPrefix() string { return "/nope" }

func registerDynamic(r *gin.Engine, prefix string) {
	r.Group(prefix).GET("/dynamic", items)
}

func mount(g *gin.RouterGroup) {
	api := g.Group("/api")
	api.GET("/users", items)
}

func wrap(r *gin.Engine) *gin.RouterGroup {
	return makeAPI(r)
}

func makeAPI(r *gin.Engine) *gin.RouterGroup {
	return r.Group("/factory")
}

func items(c *gin.Context)   { c.Status(http.StatusOK) }
func apiRoot(c *gin.Context) { c.Status(http.StatusOK) }
func gone(c *gin.Context)    { c.Status(http.StatusOK) }

func logging(c *gin.Context) { c.Next() }

func auth(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func versioned(c *gin.Context) {
	_ = c.Param("version")
	c.Status(http.StatusOK)
}

func userByID(c *gin.Context) {
	_ = c.Param("user-id")
	c.Status(http.StatusOK)
}

func bindGet(c *gin.Context) {
	var req BindReq
	_ = c.Bind(&req)
	c.Status(http.StatusOK)
}

func bindPost(c *gin.Context) {
	var req BindReq
	_ = c.Bind(&req)
	c.Status(http.StatusOK)
}

func bindJSONSilent(c *gin.Context) {
	var req BindReq
	_ = c.BindJSON(&req)
	c.Status(http.StatusCreated)
}

func shouldBindJSONSilent(c *gin.Context) {
	var req BindReq
	_ = c.ShouldBindJSON(&req)
	c.Status(http.StatusCreated)
}

func fmtString(c *gin.Context) {
	name := c.Query("name")
	c.String(http.StatusOK, "hello %s", name)
}

func plainString(c *gin.Context) {
	c.String(http.StatusOK, "hello")
}

func headers(c *gin.Context) {
	c.Header("X-Request-Id", "abc")
	c.Header("X-Deleted", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func typedCtx(ctx *gin.Context) {
	c := "not-context"
	_ = c
	ctx.Header("X-Typed", "yes")
	ctx.Status(http.StatusOK)
}
