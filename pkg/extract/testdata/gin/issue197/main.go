package main

import (
	"net/http"
	"os"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/gin/issue197/routes"
	"github.com/gin-gonic/gin"
)

type Cfg struct {
	Base   string
	Origin string
	Extra  string
	Name   string
}

type API struct{}

func ok(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) }

func bounce(cfg *Cfg) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Location", cfg.Origin+"/account")
		c.Status(http.StatusFound)
	}
}

func (a *API) Register(r *gin.RouterGroup) {
	r.GET("/direct", ok)
	g := r.Group("")
	g.POST("/nested", ok)
}

func (a *API) RegisterFieldOnly(r *gin.RouterGroup) {
	r.GET("/field-only", ok)
}

func (a *API) RegisterDynamic(r *gin.RouterGroup) {
	r.GET("/dynamic", ok)
}

func mount(r *gin.RouterGroup) {
	r.GET("/fn", ok)
}

func registerMixed(g *gin.Engine, s *http.ServeMux, p string) {
	g.GET(p, ok)
	s.HandleFunc("GET "+p, mixedOK)
}

func registerGinOnly(g *gin.Engine, p string) {
	g.GET(p, ok)
}

func mixedOK(http.ResponseWriter, *http.Request) {}

func NewServer(api *API, cfg *Cfg) *gin.Engine {
	r := gin.New()
	r.GET("/healthz", ok)
	r.GET("/redir", bounce(cfg))

	v1 := r.Group(cfg.Base + "/api/v1")
	api.Register(v1)

	const known = "/const"
	c := r.Group(known + "/v2")
	c.GET("/kept", ok)

	inline := r.Group(cfg.Base + "/inline")
	inline.GET("/ping", ok)

	n := r.Group(cfg.Base + "/api" + "/v3")
	n.GET("/n", ok)

	p := r.Group("/pre" + cfg.Base + "/suf")
	p.GET("/x", ok)

	stored := cfg.Base + "/stored"
	r.Group(stored).GET("/z", ok)
	r.GET(cfg.Base+"/raw", ok)
	rawStored := cfg.Base + "/raw2"
	r.GET(rawStored, ok)

	mount(r.Group(cfg.Base + "/fnbase"))
	mount(r.Group("/known"))

	api.Register(r.Group(cfg.Base + "/pass"))
	routes.Mount(r.Group(cfg.Base + "/ext"))

	fieldOnly := r.Group(cfg.Base)
	api.RegisterFieldOnly(fieldOnly)

	dyn := r.Group(os.Getenv("EE_BASE") + "/dyn")
	api.RegisterDynamic(dyn)

	r.GET("/users/:"+cfg.Name+"/info", ok)
	r.GET(cfg.Base+"/api/:id", ok)
	r.GET("/files/*"+cfg.Name, ok)
	r.GET(cfg.Base+"/files/*filepath", ok)

	a := cfg.Base + "/first"
	a += cfg.Extra + "/last"
	r.GET(a, ok)
	firstOnly := cfg.Base + "/firstonly"
	r.GET(firstOnly, ok)
	knownComp := "/kfirst"
	knownComp += "/klast"
	r.GET(knownComp, ok)

	mux := http.NewServeMux()
	registerMixed(r, mux, cfg.Base+"/mixed")
	registerGinOnly(r, cfg.Base+"/ginonly")

	return r
}

func main() { NewServer(&API{}, &Cfg{}).Run(":8080") }
