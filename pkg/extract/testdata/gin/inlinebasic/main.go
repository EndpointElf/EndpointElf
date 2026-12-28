package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.New()
	r.GET("/secret", auth, ok)
	http.ListenAndServe(":8080", r)
}

func auth(c *gin.Context) {
	if _, _, ok := c.Request.BasicAuth(); !ok {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func ok(c *gin.Context) {
	c.Status(http.StatusOK)
}
