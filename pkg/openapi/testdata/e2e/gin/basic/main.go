package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateItem struct {
	Name string `json:"name"`
}

func main() {
	r := gin.Default()
	r.GET("/health", health)
	r.GET("/items/:id", getItem)
	r.POST("/items", createItem)
	r.PUT("/items/:id", replaceItem)
	r.PATCH("/items/:id", patchItem)
	r.DELETE("/items/:id", deleteItem)
}

func health(c *gin.Context) {
	c.Status(http.StatusOK)
}

func getItem(c *gin.Context) {
	id := c.Param("id")
	expand := c.Query("expand")
	_ = expand
	if id == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	c.JSON(http.StatusOK, Item{ID: id, Name: "widget"})
}

func createItem(c *gin.Context) {
	var req CreateItem
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	c.JSON(http.StatusCreated, Item{ID: "1", Name: req.Name})
}

func replaceItem(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}

func patchItem(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}

func deleteItem(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}
