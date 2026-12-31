package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// Stamp is an invented nested payload used to check YAML and BSON inline tags.
type Stamp struct {
	Code string `json:"code" yaml:"code" bson:"code"`
}

// Envelope inlines Stamp for YAML and BSON decoders.
type Envelope struct {
	Stamp `yaml:",inline" bson:",inline"`
}

// Parcel leaves Stamp nested under the decoder's default field name.
type Parcel struct {
	Stamp
}

func main() {
	r := gin.New()
	r.POST("/yaml-inline", yamlInline)
	r.POST("/bson-inline", bsonInline)
	r.POST("/yaml-nested", yamlNested)
	r.POST("/bson-nested", bsonNested)
}

func yamlInline(c *gin.Context) {
	var p Envelope
	_ = c.BindYAML(&p)
	c.Status(http.StatusOK)
}

func bsonInline(c *gin.Context) {
	var p Envelope
	_ = c.MustBindWith(&p, binding.BSON)
	c.Status(http.StatusOK)
}

func yamlNested(c *gin.Context) {
	var p Parcel
	_ = c.BindYAML(&p)
	c.Status(http.StatusOK)
}

func bsonNested(c *gin.Context) {
	var p Parcel
	_ = c.MustBindWith(&p, binding.BSON)
	c.Status(http.StatusOK)
}
