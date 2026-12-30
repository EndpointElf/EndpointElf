package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.New()
	r.Use(loadRepo)
	r.GET("/badges/:owner", badge)
	r.GET("/badges/:owner/:repo_name", badge)
	r.POST("/badges/:owner/stars", star)
	r.GET("/files/*filepath", shared)
	r.GET("/users/:id", shared)
}

func loadRepo(c *gin.Context) {
	_ = c.Param("owner")
	_ = c.Param("repo_name")
	c.Next()
}

func badge(c *gin.Context) {
	_ = c.Query("format")
	if c.GetHeader("X-Request-Id") == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	if c.Param("repo_name") != "" {
		c.String(http.StatusOK, c.Param("owner")+"/"+c.Param("repo_name"))
		return
	}
	c.String(http.StatusOK, c.Param("owner"))
}

func star(c *gin.Context) {
	_ = c.Param("owner")
	_ = c.Param("repo_name")
	c.Status(http.StatusNoContent)
}

func shared(c *gin.Context) {
	_ = c.Param("id")
	_ = c.Param("filepath")
	c.Status(http.StatusOK)
}
