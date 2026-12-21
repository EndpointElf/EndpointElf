package main

import (
	"flag"
	"net/http"
	"path"
)

var routePrefix = flag.String("web.route-prefix", "/", "")

func main() {
	http.HandleFunc(path.Join(*routePrefix, "/-/reload"), reload)
	http.Handle(path.Join(*routePrefix, "/metrics"), http.HandlerFunc(metrics))
	http.HandleFunc(path.Join(*routePrefix, "/-/healthy"), healthy)
	http.HandleFunc(path.Join(*routePrefix, "/probe"), probe)
	http.HandleFunc(*routePrefix, root)
	http.HandleFunc(path.Join(*routePrefix, "/logs"), logs)
	http.HandleFunc(path.Join(*routePrefix, "/config"), config)
}

func reload(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
func metrics(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func healthy(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func probe(w http.ResponseWriter, r *http.Request)   { w.WriteHeader(http.StatusOK) }
func root(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func logs(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func config(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
