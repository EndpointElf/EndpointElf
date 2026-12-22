package http

import (
	"net/http"
	"net/url"
)

const RequestIDHeader = "X-Request-Id"

const lineEndingHeader = "X-Line-Ending"

func GetRequestID(r *http.Request) string {
	return headerGet(r, RequestIDHeader)
}

func headerGet(r *http.Request, key string) string {
	return r.Header.Get(key)
}

func GetLineEnding(r *http.Request) string {
	return r.Header.Get(lineEndingHeader)
}

func GetCanonical(r *http.Request) string {
	return r.Header.Get(http.CanonicalHeaderKey("x-canonical"))
}

func ReadQueryName(r *http.Request) string {
	return r.URL.Query().Get("depQuery")
}

func ReadURLName(u *url.URL) string {
	return u.Query().Get("depURL")
}

func ReadValues(q url.Values) string {
	return q.Get("depVal")
}

type Reader struct{}

func (Reader) ID(r *http.Request) string {
	return r.Header.Get("X-Method")
}

func Deep1(r *http.Request) string {
	_ = r.Header.Get("X-Shallow")
	return Deep2(r)
}

func Deep2(r *http.Request) string { return Deep3(r) }
func Deep3(r *http.Request) string { return Deep4(r) }
func Deep4(r *http.Request) string { return Deep5(r) }
func Deep5(r *http.Request) string { return Deep6(r) }
func Deep6(r *http.Request) string { return Deep7(r) }
func Deep7(r *http.Request) string { return Deep8(r) }
func Deep8(r *http.Request) string { return Deep9(r) }
func Deep9(r *http.Request) string { return Deep10(r) }

func Deep10(r *http.Request) string {
	return r.Header.Get("X-Deep")
}

func CycleA(r *http.Request) string {
	_ = r.Header.Get("X-Cycle")
	return CycleB(r)
}

func CycleB(r *http.Request) string {
	return CycleA(r)
}
