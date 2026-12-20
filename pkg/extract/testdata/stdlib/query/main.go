package main

import (
	"net/http"
	"net/url"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /whoami", whoami)
	mux.HandleFunc("GET /stored-url", storedURL)
	mux.HandleFunc("GET /reassign", reassign)
	mux.HandleFunc("GET /fed", fed)
	mux.HandleFunc("GET /values", valuesHelper)
	mux.HandleFunc("GET /req", reqHelper)
	mux.HandleFunc("GET /method", methodHelper)
	mux.HandleFunc("GET /cycle", cycle)
	mux.HandleFunc("GET /inline-index", inlineIndex)
	http.ListenAndServe(":8080", mux)
}

func whoami(w http.ResponseWriter, r *http.Request) {
	queryParams := r.URL.Query()
	size := queryParams.Get("size")
	_ = queryParams.Has("debug")
	_ = queryParams["foo"]
	_ = size
	w.WriteHeader(http.StatusOK)
}

func storedURL(w http.ResponseWriter, r *http.Request) {
	u := r.URL
	x := u.Query().Get("x")
	q := u.Query()
	y := q.Get("y")
	_ = x
	_ = y
	w.WriteHeader(http.StatusOK)
}

func reassign(w http.ResponseWriter, r *http.Request) {
	queryParams := r.URL.Query()
	_ = queryParams.Get("kept")
	other := url.Values{"nope": []string{"1"}}
	queryParams = other
	_ = queryParams.Get("dropped")

	u := r.URL
	_ = u.Query().Get("urlKept")
	u = &url.URL{}
	_ = u.Query().Get("urlDropped")
	w.WriteHeader(http.StatusOK)
}

func fed(w http.ResponseWriter, r *http.Request) {
	_ = readFEDSearchRequest(r.URL)
	w.WriteHeader(http.StatusOK)
}

func readFEDSearchRequest(u *url.URL) string {
	return u.Query().Get("name")
}

func valuesHelper(w http.ResponseWriter, r *http.Request) {
	parseValues(r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func parseValues(q url.Values) {
	_ = q.Get("routingNumber")
	_ = q.Has("limit")
	_ = q["offset"]
}

func reqHelper(w http.ResponseWriter, r *http.Request) {
	parseReq(r)
	w.WriteHeader(http.StatusOK)
}

func parseReq(req *http.Request) {
	_ = req.URL.Query().Get("fromHelper")
}

type queryReader struct{}

func methodHelper(w http.ResponseWriter, r *http.Request) {
	queryReader{}.names(r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func (queryReader) names(q url.Values) {
	_ = q.Get("viaMethod")
}

func cycle(w http.ResponseWriter, r *http.Request) {
	cyclic(r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func cyclic(q url.Values) {
	_ = q.Get("loop")
	cyclic(q)
}

func inlineIndex(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query()["inline"]
	_ = r.URL.Query().Has("flag")
	w.WriteHeader(http.StatusOK)
}
