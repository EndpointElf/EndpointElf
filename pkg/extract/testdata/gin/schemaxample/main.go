package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type ErrorBody struct {
	Error string `json:"error"`
}

func main() {
	r := gin.New()
	r.POST("/overrides/validate-field", validateField)
	r.GET("/plain", plain)
	r.GET("/book", book)
	r.Run()
}

func validateField(c *gin.Context) {
	if c.Query("plain") != "" {
		c.String(http.StatusBadRequest, "bad request")
		return
	}
	c.JSON(http.StatusBadRequest, ErrorBody{Error: "invalid"})
}

func plain(c *gin.Context) {
	c.String(http.StatusOK, "pong")
}

func book(c *gin.Context) {
	c.JSON(http.StatusOK, ErrorBody{Error: "none"})
}
