package main

import (
	"flag"
	"net/http"
	"os"
	"path"

	"github.com/alecthomas/kingpin/v2"
	"github.com/spf13/pflag"
)

var prefix = "/api"

func fromPkg() string {
	return prefix
}

func joinRoute(p string) string {
	joined := path.Join("/api", p)
	return joined
}

func fixedRoute(p string) string {
	p = "/fixed"
	return p
}

func Getenv(key string) string {
	return "/local-getenv"
}

var laterFlag string
var laterPflag string

func init() {
	flag.StringVar(&laterFlag, "lf", laterDefault, "")
	pflag.StringVar(&laterPflag, "lp", laterPflagDefault, "")
}

var laterDefault = path.Join("/api", "v1")
var laterPflagDefault = path.Join("/pflag", "v1")

var kingpinLast = kingpin.Flag("last", "").Default("/first").Default("/last").String()

func main() {
	http.HandleFunc(joinRoute("/items"), h)
	http.HandleFunc(*kingpinLast, h)

	clause := kingpin.Flag("prefix", "").Default("/api")
	kpPrefix := clause.String()
	http.HandleFunc(path.Join(*kpPrefix, "health"), h)

	http.HandleFunc(path.Join(os.Getenv("ROUTE"), "x"), h)
	http.HandleFunc("/getenv-ok", h)

	prefix := "/local"
	http.HandleFunc(prefix, h)
	http.HandleFunc(fromPkg(), h)

	http.HandleFunc(fixedRoute("/input"), h)

	s := path.Join("/v1", "items")
	http.HandleFunc(s, h)
	s = path.Join("/v2", "items")
	http.HandleFunc(s, h)

	http.HandleFunc(path.Join(laterFlag, "items"), h)
	http.HandleFunc(path.Join(laterPflag, "items"), h)
}

func h(http.ResponseWriter, *http.Request) {}
