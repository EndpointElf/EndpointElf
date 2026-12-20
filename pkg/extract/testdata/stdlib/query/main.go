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
	mux.HandleFunc("GET /var-decl", varDecl)
	mux.HandleFunc("GET /swap", swap)
	mux.HandleFunc("GET /branch", branchReassign)
	mux.HandleFunc("GET /switch-reassign", switchReassign)
	mux.HandleFunc("GET /select-reassign", selectReassign)
	mux.HandleFunc("GET /reassign-req", reassignRequest)
	mux.HandleFunc("GET /shadow-req", shadowRequest)
	mux.HandleFunc("GET /dual-helper", dualHelper)
	mux.HandleFunc("GET /method-expr", methodExpr)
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

func varDecl(w http.ResponseWriter, r *http.Request) {
	var q = r.URL.Query()
	_ = q.Get("varSize")
	var u = r.URL
	_ = u.Query().Get("varURL")
	var req = r
	_ = req.URL.Query().Get("varReq")
	w.WriteHeader(http.StatusOK)
}

func swap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	other := url.Values{}
	q, other = other, q
	_ = other.Get("swapped")
	_ = q.Get("notQuery")
	w.WriteHeader(http.StatusOK)
}

func branchReassign(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	flag := r.Header.Get("X-Flag") == "1"
	if flag {
		q = url.Values{}
	}
	_ = q.Get("size")
	w.WriteHeader(http.StatusOK)
}

func switchReassign(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch r.Header.Get("X-Flag") {
	case "1":
		q = url.Values{}
	}
	_ = q.Get("swSize")
	w.WriteHeader(http.StatusOK)
}

func selectReassign(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ch := make(chan struct{})
	select {
	case <-ch:
		q = url.Values{}
	default:
	}
	_ = q.Get("selSize")
	w.WriteHeader(http.StatusOK)
}

func reassignRequest(w http.ResponseWriter, r *http.Request) {
	r = &http.Request{URL: &url.URL{}}
	q := r.URL.Query()
	_ = q.Get("ghost")
	w.WriteHeader(http.StatusOK)
}

func shadowRequest(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("real")
	{
		r := &http.Request{URL: &url.URL{}}
		q := r.URL.Query()
		_ = q.Get("shadow")
	}
	w.WriteHeader(http.StatusOK)
}

func dualHelper(w http.ResponseWriter, r *http.Request) {
	readBoth(r.URL.Query(), url.Values{})
	readBoth(url.Values{}, r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func readBoth(a, b url.Values) {
	_ = a.Get("first")
	_ = b.Get("second")
}

func methodExpr(w http.ResponseWriter, r *http.Request) {
	queryReader.keys(queryReader{}, r.URL.Query())
	w.WriteHeader(http.StatusOK)
}

func (queryReader) keys(q url.Values) {
	_ = q.Get("viaExpr")
}
