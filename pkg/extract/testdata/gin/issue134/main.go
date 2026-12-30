package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// Agent is a generic request/response payload used by Bind handlers.
type Agent struct {
	Name string `json:"name" form:"name" xml:"name" yaml:"name" binding:"required"`
}

// SearchFilter is bound from query parameters on GET/HEAD.
type SearchFilter struct {
	Q     string `form:"q"`
	Limit int    `form:"limit" binding:"required"`
}

// DualRep uses different json and form names so negotiated bodies stay distinct.
type DualRep struct {
	JSONName string `json:"json_name" form:"form_name"`
}

func main() {
	r := gin.New()
	r.POST("/bind", bindAgent)
	r.POST("/json", bindJSONAgent)
	r.POST("/should", shouldBindAgent)
	r.GET("/search", bindSearch)
	r.HEAD("/search", bindSearch)
	r.PUT("/agents/:id", bindPut)
	r.PATCH("/agents/:id", bindPatch)
	r.DELETE("/agents/:id", bindDelete)
	r.OPTIONS("/agents", bindOptions)
	r.POST("/dual", bindDual)
	r.GET("/dual", bindDual)
	r.Any("/any", bindAny)
	r.POST("/helper", helperBind)
	r.POST("/bson", bindBSON)
	r.POST("/plain", bindPlain)
	r.POST("/msgpack", bindMsgPack)
	r.GET("/query-shortcut", bindQueryShortcut)
}

func bindAgent(c *gin.Context) {
	in := &Agent{}
	if err := c.Bind(in); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	agent := &Agent{Name: in.Name}
	c.JSON(http.StatusOK, agent)
}

func bindJSONAgent(c *gin.Context) {
	in := &Agent{}
	if err := c.BindJSON(in); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	agent := &Agent{Name: in.Name}
	c.JSON(http.StatusOK, agent)
}

func shouldBindAgent(c *gin.Context) {
	in := &Agent{}
	if err := c.ShouldBind(in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, in)
}

func bindSearch(c *gin.Context) {
	var f SearchFilter
	if err := c.Bind(&f); err != nil {
		return
	}
	c.JSON(http.StatusOK, f)
}

func bindPut(c *gin.Context) {
	_ = c.Param("id")
	var in Agent
	_ = c.Bind(&in)
	c.JSON(http.StatusOK, in)
}

func bindPatch(c *gin.Context) {
	_ = c.Param("id")
	var in Agent
	_ = c.ShouldBind(&in)
	c.JSON(http.StatusOK, in)
}

func bindDelete(c *gin.Context) {
	_ = c.Param("id")
	var in Agent
	_ = c.Bind(&in)
	c.Status(http.StatusNoContent)
}

func bindOptions(c *gin.Context) {
	var in Agent
	_ = c.ShouldBind(&in)
	c.Status(http.StatusNoContent)
}

func bindDual(c *gin.Context) {
	var in DualRep
	_ = c.Bind(&in)
	c.JSON(http.StatusOK, in)
}

func bindAny(c *gin.Context) {
	var in Agent
	_ = c.Bind(&in)
	c.JSON(http.StatusOK, in)
}

func helperBind(c *gin.Context) {
	var in Agent
	if err := bindHelper(c, &in); err != nil {
		return
	}
	c.JSON(http.StatusCreated, in)
}

func bindHelper(c *gin.Context, obj any) error {
	return c.Bind(obj)
}

func bindBSON(c *gin.Context) {
	var in Agent
	_ = c.MustBindWith(&in, binding.BSON)
	c.Status(http.StatusOK)
}

func bindPlain(c *gin.Context) {
	var in Agent
	_ = c.BindPlain(&in)
	c.Status(http.StatusOK)
}

func bindMsgPack(c *gin.Context) {
	var in Agent
	_ = c.MustBindWith(&in, binding.MsgPack)
	c.Status(http.StatusOK)
}

func bindQueryShortcut(c *gin.Context) {
	var f SearchFilter
	_ = c.BindQuery(&f)
	c.Status(http.StatusOK)
}
