package main

import (
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
)

type Item struct {
	Name string `json:"name"`
}

func main() {
	r := gin.New()

	// Optional global HTTPS-redirect middleware, matching gotify/server:
	// 400 only for methods other than GET/HEAD, and only when the flag is on.
	sslEnabled := true
	redirectToHTTPS := true
	if sslEnabled && redirectToHTTPS {
		r.Use(func(ctx *gin.Context) {
			if ctx.Request.TLS != nil {
				ctx.Next()
				return
			}
			if ctx.Request.Method != http.MethodGet && ctx.Request.Method != http.MethodHead {
				ctx.Data(http.StatusBadRequest, "text/plain; charset=utf-8", []byte("Use HTTPS"))
				ctx.Abort()
				return
			}
			ctx.Next()
		})
	}

	r.Use(auth)

	r.GET("/health", health)
	r.HEAD("/health", health)
	r.GET("/version", version)
	r.POST("/items", createItem)
	r.PUT("/items", createItem)
	r.Any("/any", anyHandler)
	r.GET("/plain", plainCharset)

	admin := r.Group("/admin")
	admin.Use(adminOnly)
	admin.GET("/users", adminUsers)
	admin.POST("/users", adminCreate)

	// || combination: 409 only on POST/PUT.
	orG := r.Group("/or")
	orG.Use(func(c *gin.Context) {
		if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut {
			c.AbortWithStatus(http.StatusConflict)
			return
		}
		c.Next()
	})
	orG.GET("/x", okHandler)
	orG.POST("/x", okHandler)
	orG.PUT("/x", okHandler)

	// Method switch: 415 only on POST.
	sw := r.Group("/sw")
	sw.Use(func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost:
			c.AbortWithStatus(http.StatusUnsupportedMediaType)
			return
		}
		c.Next()
	})
	sw.GET("/x", okHandler)
	sw.POST("/x", okHandler)

	// Unknown (non-method) condition: keep the response on every method.
	maybe := r.Group("/maybe")
	maybe.Use(func(c *gin.Context) {
		if os.Getenv("TEAPOT") == "1" {
			c.AbortWithStatus(http.StatusTeapot)
			return
		}
		c.Next()
	})
	maybe.GET("/x", okHandler)
	maybe.POST("/x", okHandler)

	// Post-c.Next() error handler: responses after Next are kept.
	after := r.Group("/after")
	after.Use(func(c *gin.Context) {
		c.Next()
		if len(c.Errors) > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		}
	})
	after.GET("/ping", okHandler)

	r.GET("/inline", methodGuardMW, okHandler)
	r.POST("/inline", methodGuardMW, okHandler)
}

func methodGuardMW(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	c.Next()
}

func auth(c *gin.Context) {
	if c.GetHeader("Authorization") == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func adminOnly(c *gin.Context) {
	if c.GetHeader("X-Admin") == "" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Next()
}

func health(c *gin.Context) {
	c.String(http.StatusOK, "ok")
}

func version(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"version": "1"})
}

func createItem(c *gin.Context) {
	var req Item
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		return
	}
	c.JSON(http.StatusCreated, req)
}

func anyHandler(c *gin.Context) {
	c.Status(http.StatusOK)
}

func plainCharset(c *gin.Context) {
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte("hi"))
}

func adminUsers(c *gin.Context) {
	c.Status(http.StatusOK)
}

func adminCreate(c *gin.Context) {
	c.Status(http.StatusCreated)
}

func okHandler(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
