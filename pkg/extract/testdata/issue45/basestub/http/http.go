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

func GetWithUnusedAPIKey(r *http.Request) string {
	unused := func() {
		_ = r.Header.Get("X-API-Key")
	}
	_ = unused
	return r.Header.Get("X-Used-Dep")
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

type Ghost struct{}

func (Ghost) ID(r *http.Request) string {
	return r.Header.Get("X-Method-Ghost")
}

func NewGhost() Ghost {
	return Ghost{}
}

func CallGhostID(r *http.Request) string {
	g := Ghost{}
	_ = g.ID(r)
	_ = NewGhost().ID(r)
	return Ghost{}.callID(r)
}

func (g Ghost) callID(r *http.Request) string {
	return g.ID(r)
}

func (Ghost) Read(r *http.Request) string {
	return r.Header.Get("X-Field-Ghost")
}

type Holder struct {
	Read func(*http.Request)
}

type Box struct {
	Holder Holder
}

func CallFieldRead(r *http.Request) {
	b := Box{Holder: Holder{Read: func(*http.Request) {}}}
	b.Holder.Read(r)
}

func CanonicalHeaderKey(s string) string {
	return "X-Dep-Not-Canonical"
}

func GetLocalCanonical(r *http.Request) string {
	_ = r.Header.Get(CanonicalHeaderKey("x-canonical"))
	return r.Header.Get("X-Dep-Local-Canon")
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

// Review-thread cases (PR #74).

func ShadowScope(r *http.Request, flag bool) string {
	q := url.Values{}
	{
		q := r.URL.Query()
		_ = q
	}
	return q.Get("depShadowGhost")
}

func BranchOrder(r *http.Request, flag bool) string {
	q := url.Values{}
	if flag {
		q = r.URL.Query()
	} else {
		_ = q.Get("depBranchGhost")
	}
	return ""
}

func BranchReal(r *http.Request, flag bool) string {
	q := url.Values{}
	if flag {
		q = r.URL.Query()
		_ = q.Get("depBranchReal")
	}
	return ""
}

func SwitchOrder(r *http.Request, n int) string {
	q := url.Values{}
	switch n {
	case 1:
		q = r.URL.Query()
	case 2:
		_ = q.Get("depSwitchGhost")
	default:
		_ = q.Get("depSwitchGhost2")
	}
	return ""
}

func ParallelRHS(r *http.Request) string {
	q := url.Values{}
	var other string
	q, other = r.URL.Query(), q.Get("depParallelGhost")
	_ = other
	return ""
}

func readGhost(r *http.Request) string {
	return r.Header.Get("X-Dep-Shadow-Ghost")
}

func readReal(r *http.Request) string {
	return r.Header.Get("X-Dep-Shadow-Real")
}

func ShadowFunc(r *http.Request) string {
	_ = readReal(r)
	readGhost := func(*http.Request) string { return "" }
	return readGhost(r)
}

func ReadHeaderArg(h http.Header) string {
	return h.Get("X-Dep-Header-Arg")
}

func ShadowScalar(r *http.Request) string {
	name := "depScalarOuter"
	{
		name := "depScalarInner"
		_ = r.URL.Query().Get(name)
	}
	return r.URL.Query().Get(name)
}
