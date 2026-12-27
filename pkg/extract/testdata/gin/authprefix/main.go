package main

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.New()
	r.GET("/alias", aliasBearer)
	r.GET("/getheader", getHeaderBearer)
	http.ListenAndServe(":8080", r)
}

func aliasBearer(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Status(http.StatusOK)
}

func getHeaderBearer(c *gin.Context) {
	if !strings.HasPrefix(c.Request.Header.Get("Authorization"), "Bearer ") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Status(http.StatusOK)
}
