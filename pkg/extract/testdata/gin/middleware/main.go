package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Secret struct {
	OK bool `json:"ok"`
}

func main() {
	r := gin.New()
	r.Use(logging)
	r.Use(auth)
	r.GET("/secret", secret)
	r.GET("/open", open)
	r.GET("/inline", auth, secret)

	admin := r.Group("/admin")
	admin.Use(adminOnly)
	admin.GET("/users", adminUsers)

	g := r.Group("/gate", auth)
	g.GET("/ping", open)

	dup := r.Group("/dup")
	dup.Use(auth)
	dup.GET("/again", secret)

	r.GET("/factory", authFactory(), secret)
}

func logging(c *gin.Context) {
	c.Next()
}

func auth(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func adminOnly(c *gin.Context) {
	if c.GetHeader("X-Admin") == "" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Next()
}

func authFactory() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("X-Factory") == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "nope"})
			return
		}
		c.Next()
	}
}

func secret(c *gin.Context) {
	c.JSON(http.StatusOK, Secret{OK: true})
}

func open(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func adminUsers(c *gin.Context) {
	c.Status(http.StatusOK)
}
