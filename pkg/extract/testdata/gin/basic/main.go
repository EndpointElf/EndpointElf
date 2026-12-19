package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.Default()
	r.GET("/ping", ping)
	r.GET("/users/:id", getUser)
	r.POST("/users", createUser)
	r.PUT("/users/:id", replaceUser)
	r.PATCH("/users/:id", patchUser)
	r.DELETE("/users/:id", deleteUser)
	r.HEAD("/users/:id", headUser)
	r.OPTIONS("/users", optionsUsers)
	r.Any("/any", anyHandler)
	r.Handle(http.MethodGet, "/handle", handleGet)
	r.GET("/files/*filepath", getFile)
	r.Static("/assets", "./assets")
	r.StaticFile("/favicon.ico", "./favicon.ico")

	n := gin.New()
	n.GET("/new", ping)
}

func ping(c *gin.Context) {
	c.String(http.StatusOK, "pong")
}

func getUser(c *gin.Context) {
	id := c.Param("id")
	expand := c.Query("expand")
	_ = expand
	if c.GetHeader("X-Request-ID") == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing request id"})
		return
	}
	if id == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	c.JSON(http.StatusOK, User{ID: id, Name: "Ada"})
}

func createUser(c *gin.Context) {
	var req CreateUser
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	c.JSON(http.StatusCreated, User{ID: "1", Name: req.Name})
}

func replaceUser(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}

func patchUser(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}

func deleteUser(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusNoContent)
}

func headUser(c *gin.Context) {
	_ = c.Param("id")
	c.Status(http.StatusOK)
}

func optionsUsers(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func anyHandler(c *gin.Context) {
	c.String(http.StatusOK, "any")
}

func handleGet(c *gin.Context) {
	c.String(http.StatusOK, "handle")
}

func getFile(c *gin.Context) {
	_ = c.Param("filepath")
	c.Status(http.StatusOK)
}

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateUser struct {
	Name string `json:"name"`
}
