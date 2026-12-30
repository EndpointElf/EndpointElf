package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type SearchQuery struct {
	Q     string `form:"q"`
	Limit int    `form:"limit"`
}

type Item struct {
	Name string `json:"name" form:"name"`
}

func main() {
	r := gin.New()
	r.GET("/items", listItems)
	r.HEAD("/items", listItems)
	r.POST("/items", createItem)
	r.PUT("/items/:id", replaceItem)
	r.PATCH("/items/:id", patchItem)
	r.DELETE("/items/:id", deleteItem)
}

func listItems(c *gin.Context) {
	var q SearchQuery
	if err := c.Bind(&q); err != nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"q": q.Q})
}

func createItem(c *gin.Context) {
	var in Item
	if err := c.Bind(&in); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusCreated, in)
}

func replaceItem(c *gin.Context) {
	_ = c.Param("id")
	var in Item
	_ = c.Bind(&in)
	c.JSON(http.StatusOK, in)
}

func patchItem(c *gin.Context) {
	_ = c.Param("id")
	var in Item
	_ = c.ShouldBind(&in)
	c.JSON(http.StatusOK, in)
}

func deleteItem(c *gin.Context) {
	_ = c.Param("id")
	var in Item
	_ = c.Bind(&in)
	c.Status(http.StatusNoContent)
}
