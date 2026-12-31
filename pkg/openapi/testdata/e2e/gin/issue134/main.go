package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Agent struct {
	Name string `json:"name" form:"name"`
}

func bind(c *gin.Context) {
	in := &Agent{}
	if err := c.Bind(in); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	agent := &Agent{Name: in.Name}
	c.JSON(http.StatusOK, agent)
}

func bindJSON(c *gin.Context) {
	in := &Agent{}
	if err := c.BindJSON(in); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	agent := &Agent{Name: in.Name}
	c.JSON(http.StatusOK, agent)
}

func main() {
	r := gin.New()
	r.POST("/bind", bind)
	r.POST("/json", bindJSON)
}
