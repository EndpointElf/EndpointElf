package main

import (
	"flag"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kingpin/v2"
	"github.com/spf13/pflag"
)

var prefix = flag.String("web.route-prefix", "/", "")
var sv string
var pflagPrefix = pflag.String("p", "/pflag", "")
var pflagVar string
var kingpinPrefix = kingpin.Flag("k", "help").Default("/kingpin").String()
var app = kingpin.New("app", "help")
var appPrefix = app.Flag("web.route-prefix", "help").Default("/appkp").String()

func init() {
	flag.StringVar(&sv, "sv", "/sv", "")
	pflag.StringVar(&pflagVar, "pv", "/pflagvar", "")
}

func route(p string) string {
	return path.Join(*prefix, p)
}

func main() {
	http.HandleFunc(path.Join(*prefix, "/join"), h)
	http.HandleFunc(*prefix+"plus", h)
	http.HandleFunc(sv, h)
	http.HandleFunc(*pflagPrefix, h)
	http.HandleFunc(pflagVar, h)
	http.HandleFunc(*kingpinPrefix, h)
	http.HandleFunc(*appPrefix, h)
	http.HandleFunc(route("/helper"), h)

	joined := path.Join(*prefix, "/local")
	http.HandleFunc(joined, h)

	http.HandleFunc(strings.TrimRight("/trimright/", "/"), h)
	http.HandleFunc(strings.TrimSuffix("/trimsuffix/", "/"), h)
	http.HandleFunc(strings.TrimPrefix("/trimmed/keep", "/trimmed"), h)
	http.HandleFunc(filepath.ToSlash(filepath.Join(*prefix, "fp")), h)
	http.HandleFunc(fmt.Sprintf("%s/%s", "/fmt", "sprintf"), h)
	http.HandleFunc(path.Join(*prefix, "/probe"), h)
}

func h(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
