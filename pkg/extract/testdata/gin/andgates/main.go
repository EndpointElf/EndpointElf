package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func keyGate(c *gin.Context) {
	if c.GetHeader("X-API-Key") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func bearerGate(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func ok(c *gin.Context) {
	c.Status(http.StatusOK)
}

func main() {
	r := gin.New()
	r.Use(keyGate, bearerGate)
	r.GET("/both", ok)
	r.GET("/inline", keyGate, bearerGate, ok)
	http.ListenAndServe(":8080", r)
}
