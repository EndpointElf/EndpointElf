package main

import (
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.New()

	// Finding 1: reachable unlabeled break in a condition-less loop keeps the
	// trailing 404 after the loop.
	r.GET("/loop-break", loopBreak)
	// Unlabeled break inside a nested loop / nested switch does not exit the
	// outer loop, so a trailing 404 after an always-returning body is dropped.
	r.GET("/loop-nested", loopNested)
	r.GET("/loop-switch", loopSwitch)
	// Labeled break targeting the outer loop from inside a nested switch/loop
	// keeps the trailing 404.
	r.GET("/loop-label", loopLabel)
	r.GET("/loop-label-for", loopLabelFor)

	// Finding 2: handler rewrites c.Request.Method then branches on it.
	r.GET("/rewrite-handler", rewriteHandler)
	r.GET("/helper-rewrite", helperRewrite)

	// Finding 3: inline middleware rewrites then the handler branches.
	r.GET("/inline-rewrite", rewriteToPost, postTeapot)
	r.GET("/after-next", rewriteAfterNext, postTeapot)
	r.GET("/unknown-rewrite", rewriteUnknown, postTeapot)

	// Router/global middleware after the routes above does not apply to them.
	r.Use(rewriteToPost)
	r.Use(abortPostTeapot)
	r.GET("/global-rewrite", okHandler)
	r.Static("/public", "./public")

	g := r.Group("/g")
	g.Use(rewriteToPost)
	g.Use(abortPostTeapot)
	g.GET("/x", okHandler)
	g.Static("/assets", "./assets")
}

func nextItem() (string, bool) {
	return "x", true
}

func loopBreak(c *gin.Context) {
	for {
		item, ok := nextItem()
		if !ok {
			break
		}
		c.JSON(http.StatusOK, gin.H{"item": item})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "none"})
}

func loopNested(c *gin.Context) {
	for {
		for {
			item, ok := nextItem()
			if !ok {
				break
			}
			c.JSON(http.StatusOK, gin.H{"item": item})
			return
		}
		c.JSON(http.StatusOK, gin.H{"inner": true})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "none"})
}

func loopSwitch(c *gin.Context) {
	for {
		switch {
		default:
			item, ok := nextItem()
			if !ok {
				break
			}
			c.JSON(http.StatusOK, gin.H{"item": item})
			return
		}
		c.JSON(http.StatusOK, gin.H{"after": true})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "none"})
}

func loopLabel(c *gin.Context) {
loop:
	for {
		switch {
		default:
			break loop
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "none"})
}

func loopLabelFor(c *gin.Context) {
outer:
	for {
		for {
			break outer
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "none"})
}

func rewriteHandler(c *gin.Context) {
	c.Request.Method = http.MethodPost
	if c.Request.Method == http.MethodPost {
		c.Status(http.StatusTeapot)
		return
	}
	c.Status(http.StatusOK)
}

func helperRewrite(c *gin.Context) {
	setMethodPost(c)
	if c.Request.Method == http.MethodPost {
		c.Status(http.StatusTeapot)
		return
	}
	c.Status(http.StatusOK)
}

func setMethodPost(c *gin.Context) {
	c.Request.Method = http.MethodPost
}

func rewriteToPost(c *gin.Context) {
	c.Request.Method = http.MethodPost
	c.Next()
}

func rewriteAfterNext(c *gin.Context) {
	c.Next()
	c.Request.Method = http.MethodPost
}

func rewriteUnknown(c *gin.Context) {
	c.Request.Method = os.Getenv("METHOD")
	c.Next()
}

func abortPostTeapot(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		c.AbortWithStatus(http.StatusTeapot)
		return
	}
	c.Next()
}

func postTeapot(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		c.Status(http.StatusTeapot)
		return
	}
	c.Status(http.StatusOK)
}

func okHandler(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
