package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Filter struct {
	Field string `form:"field" binding:"required"`
}

func main() {
	r := gin.New()
	r.GET("/page", pageHandler)
	r.GET("/slot", slotHandler)
	r.GET("/mark", markHandler)
	r.GET("/bind-skip", bindSkip)
	r.GET("/bind-ok", bindOK)
}

func pageHandler(c *gin.Context) {
	page := c.DefaultQuery("page", "1")
	if page == "" {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}

func slotHandler(c *gin.Context) {
	slot := c.Query("slot")
	if slot == "" {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}

func markHandler(c *gin.Context) {
	mark := c.DefaultQuery("mark", "")
	if mark == "" {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}

func bindSkip(c *gin.Context) {
	if c.GetHeader("X-Skip") == "1" {
		c.Status(http.StatusOK)
		return
	}
	var q Filter
	if err := c.ShouldBindQuery(&q); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}

func bindOK(c *gin.Context) {
	var q Filter
	if err := c.ShouldBindQuery(&q); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Status(http.StatusOK)
}
