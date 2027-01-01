package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Project is a generic payload used by gin render helpers.
type Project struct {
	Name string `json:"name" xml:"name" yaml:"name" toml:"name"`
}

func main() {
	r := gin.New()
	r.GET("/cc.xml", xmlOK)
	r.GET("/cc.json", jsonOK)
	r.POST("/created.xml", xmlCreated)
	r.GET("/yaml", yamlOK)
	r.GET("/toml", tomlOK)
	r.GET("/protobuf", protoOK)
	r.GET("/indented", indentedOK)
	r.GET("/secure", secureOK)
	r.GET("/jsonp", jsonpOK)
	r.GET("/pure", pureOK)
	r.GET("/ascii", asciiOK)
	r.GET("/user-xml", userXML)
}

func xmlOK(c *gin.Context) {
	c.XML(http.StatusOK, Project{Name: "ci"})
}

func jsonOK(c *gin.Context) {
	c.JSON(http.StatusOK, Project{Name: "ci"})
}

func xmlCreated(c *gin.Context) {
	c.XML(http.StatusCreated, Project{Name: "ci"})
}

func yamlOK(c *gin.Context) {
	c.YAML(http.StatusOK, Project{Name: "ci"})
}

func tomlOK(c *gin.Context) {
	c.TOML(http.StatusOK, Project{Name: "ci"})
}

func protoOK(c *gin.Context) {
	c.ProtoBuf(http.StatusOK, Project{Name: "ci"})
}

func indentedOK(c *gin.Context) {
	c.IndentedJSON(http.StatusOK, Project{Name: "ci"})
}

func secureOK(c *gin.Context) {
	c.SecureJSON(http.StatusOK, Project{Name: "ci"})
}

func jsonpOK(c *gin.Context) {
	c.JSONP(http.StatusOK, Project{Name: "ci"})
}

func pureOK(c *gin.Context) {
	c.PureJSON(http.StatusOK, Project{Name: "ci"})
}

func asciiOK(c *gin.Context) {
	c.AsciiJSON(http.StatusOK, Project{Name: "ci"})
}

type localWriter struct{}

func (localWriter) XML(code int, obj any) {}

func userXML(c *gin.Context) {
	var w localWriter
	w.XML(http.StatusTeapot, Project{Name: "nope"})
	c.Status(http.StatusNoContent)
}
