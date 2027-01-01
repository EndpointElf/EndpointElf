package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/gin/issue143import/routes"
	"github.com/gin-gonic/gin"
)

func Get(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func Auth(c *gin.Context) {
	c.AbortWithStatus(http.StatusForbidden)
}

func main() {
	r := gin.New()
	Path := "/local"
	_ = Path
	for _, rt := range routes.Table {
		r.GET(rt.Path, rt.MW, rt.Handler)
	}
	_ = r.Run()
}
