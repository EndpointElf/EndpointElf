package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Payload struct {
	Name string `json:"name" form:"name"`
}

func main() {
	r := gin.New()
	r.Any("/payload", handle)
}

func handle(c *gin.Context) {
	var in Payload
	if err := c.Bind(&in); err != nil {
		return
	}
	c.JSON(http.StatusOK, in)
}
