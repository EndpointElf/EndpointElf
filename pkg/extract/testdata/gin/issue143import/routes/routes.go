package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Widget struct {
	Name string `json:"name"`
}

type Route struct {
	Path    string
	MW      gin.HandlerFunc
	Handler gin.HandlerFunc
}

const Path = "/widgets"

func Get(c *gin.Context) {
	c.JSON(http.StatusOK, Widget{})
}

func Auth(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

var Table = []Route{{Path: Path, MW: Auth, Handler: Get}}
