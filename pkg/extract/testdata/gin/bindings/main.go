package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateItem struct {
	Name string `json:"name"`
}

type API struct{}

func main() {
	r := gin.New()
	r.POST("/bind-json", bindJSON)
	r.POST("/should-bind", shouldBind)
	r.POST("/bind", bindPlain)
	r.POST("/should-bind-json", shouldBindJSON)
	r.GET("/indented/:id", indented)
	r.GET("/pure/:id", pure)
	r.GET("/string", stringOK)
	r.GET("/data", dataOK)
	r.GET("/abort-status", abortStatus)
	r.GET("/abort-json", abortJSON)
	r.GET("/query", queryHandler)
	r.GET("/closure", func(c *gin.Context) {
		q := c.Query("q")
		_ = q
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/struct/:id", (&API{}).Get)
	r.GET("/helper/:id", viaHelper)
	r.GET("/alias/:id", aliased)
}

func bindJSON(c *gin.Context) {
	var req CreateItem
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		return
	}
	c.JSON(http.StatusCreated, Item{ID: "1", Name: req.Name})
}

func shouldBindJSON(c *gin.Context) {
	var req CreateItem
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		return
	}
	c.JSON(http.StatusCreated, Item{ID: "2", Name: req.Name})
}

func shouldBind(c *gin.Context) {
	var req CreateItem
	if err := c.ShouldBind(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		return
	}
	c.JSON(http.StatusAccepted, Item{ID: "3", Name: req.Name})
}

func bindPlain(c *gin.Context) {
	var req CreateItem
	if err := c.Bind(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad"})
		return
	}
	c.JSON(http.StatusCreated, Item{ID: "4", Name: req.Name})
}

func indented(c *gin.Context) {
	id := c.Param("id")
	c.IndentedJSON(http.StatusOK, Item{ID: id, Name: "Ada"})
}

func pure(c *gin.Context) {
	id := c.Param("id")
	c.PureJSON(http.StatusOK, Item{ID: id, Name: "Ada"})
}

func stringOK(c *gin.Context) {
	c.String(http.StatusOK, "hello")
}

func dataOK(c *gin.Context) {
	c.Data(http.StatusOK, "application/octet-stream", []byte("xyz"))
}

func abortStatus(c *gin.Context) {
	c.AbortWithStatus(http.StatusTeapot)
}

func abortJSON(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "conflict"})
}

func queryHandler(c *gin.Context) {
	page := c.DefaultQuery("page", "1")
	q, _ := c.GetQuery("q")
	tags := c.QueryArray("tag")
	extra := c.Request.URL.Query().Get("extra")
	ua := c.Request.Header.Get("User-Agent")
	_, _, _, _ = page, q, tags, extra
	_ = ua
	c.Status(http.StatusOK)
}

func (a *API) Get(c *gin.Context) {
	_ = c.Param("id")
	c.JSON(http.StatusOK, Item{ID: "s", Name: "struct"})
}

func viaHelper(c *gin.Context) {
	writeItem(c, Item{ID: pathID(c), Name: "help"})
}

func pathID(c *gin.Context) string {
	return c.Param("id")
}

func writeItem(c *gin.Context, item Item) {
	c.JSON(http.StatusOK, item)
}

func aliased(c *gin.Context) {
	ctx := c
	id := ctx.Param("id")
	_ = id
	c.Status(http.StatusOK)
}
