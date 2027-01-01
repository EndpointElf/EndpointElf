package routes

import "github.com/gin-gonic/gin"

func ok(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) }

func Mount(r *gin.RouterGroup) {
	r.GET("/ext-direct", ok)
	g := r.Group("")
	g.POST("/ext-nested", ok)
}
