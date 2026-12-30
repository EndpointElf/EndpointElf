package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Note struct {
	Text string `json:"text" form:"text"`
}

func main() {
	r := gin.New()
	r.POST("/bind", mustBind)
	r.POST("/should", shouldBind)
}

func mustBind(c *gin.Context) {
	var in Note
	if err := c.Bind(&in); err != nil {
		return
	}
	c.JSON(http.StatusOK, in)
}

func shouldBind(c *gin.Context) {
	var in Note
	if err := c.ShouldBind(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid"})
		return
	}
	c.JSON(http.StatusAccepted, in)
}
