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

// CodecNames uses distinct json, yaml, toml, and bson names so decoder rules
// can be checked independently of the JSON component schema.
type CodecNames struct {
	UserName string `json:"user_name" yaml:"yaml_user" toml:"toml_user" bson:"bson_user"`
	OnlyJSON string `json:"only_json"`
	Bare     string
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
	r.POST("/yaml", bindYAML)
	r.POST("/toml", bindTOML)
	r.POST("/json-or-helper", jsonOrHelper)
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
	var in CodecNames
	_ = c.MustBindWith(&in, binding.BSON)
	c.Status(http.StatusOK)
}

func bindYAML(c *gin.Context) {
	var in CodecNames
	_ = c.BindYAML(&in)
	c.Status(http.StatusOK)
}

func bindTOML(c *gin.Context) {
	var in CodecNames
	_ = c.BindTOML(&in)
	c.Status(http.StatusOK)
}

func jsonOrHelper(c *gin.Context) {
	var p Agent
	if c.GetHeader("X-Mode") == "json" {
		_ = c.ShouldBindJSON(&p)
	} else {
		bindNegotiated(c, &p)
	}
	c.JSON(http.StatusOK, p)
}

func bindNegotiated(c *gin.Context, p *Agent) {
	_ = c.ShouldBind(p)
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
