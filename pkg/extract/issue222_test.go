package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const issue222Src = `package main

import (
	"net/http"
	"strings"
)

func lookup(w http.ResponseWriter, r *http.Request) {
	item := r.URL.Query().Get("item")
	if item == "" {
		http.Error(w, "missing item", http.StatusBadRequest)
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("tag") == "" {
		http.Error(w, "missing tag", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	flag := q.Get("flag")
	if len(flag) == 0 {
		http.Error(w, "missing flag", http.StatusBadRequest)
		return
	}
	if !q.Has("keep") {
		http.Error(w, "missing keep", http.StatusBadRequest)
		return
	}
	page := strings.TrimSpace(r.URL.Query().Get("page"))
	if page == "" {
		page = "1"
	}
	lang := r.URL.Query().Get("lang")
	if lang != "" && lang != "en" {
		http.Error(w, "invalid language", http.StatusBadRequest)
		return
	}
	filter := r.URL.Query().Get("filter")
	if r.Method == http.MethodPost && filter == "" {
		http.Error(w, "missing filter", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(item + code + flag + page + lang + filter))
}

func factory() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Trace") == "" {
			http.Error(w, "missing trace", http.StatusBadRequest)
			return
		}
		v := strings.TrimSpace(r.URL.Query().Get("item"))
		if v == "" {
			http.Error(w, "missing item", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(v))
	}
}

func viaHelper(w http.ResponseWriter, r *http.Request) {
	requireKey(w, r)
	_, _ = w.Write([]byte("ok"))
}

func requireKey(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		http.Error(w, "missing key", http.StatusBadRequest)
		return
	}
}

func inverted(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name != "" {
		_, _ = w.Write([]byte(name))
		return
	}
	http.Error(w, "missing name", http.StatusBadRequest)
}

func invertedElse(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id != "" {
		_, _ = w.Write([]byte(id))
	} else {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
}

func headerThen(w http.ResponseWriter, r *http.Request) {
	if v := r.URL.Query().Get("slot"); v == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func optionalCases(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	nested := r.URL.Query().Get("nested")
	if mode == "x" && nested == "" {
		http.Error(w, "missing nested", http.StatusBadRequest)
		return
	}
	if mode == "y" {
		inner := r.URL.Query().Get("inner")
		if inner == "" {
			http.Error(w, "missing inner", http.StatusBadRequest)
			return
		}
	}
	alpha := r.URL.Query().Get("alpha")
	beta := r.URL.Query().Get("beta")
	if alpha == "" && beta == "" {
		http.Error(w, "missing alpha or beta", http.StatusBadRequest)
		return
	}
	moved := r.URL.Query().Get("moved")
	moved = "fixed"
	if moved == "" {
		http.Error(w, "missing moved", http.StatusBadRequest)
		return
	}
	hint := r.URL.Query().Get("hint")
	if hint == "" {
		http.Error(w, "missing hint", http.StatusBadRequest)
	}
	_, _ = w.Write([]byte("ok"))
}

func afterReturn(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ready") == "1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	extra := r.URL.Query().Get("extra")
	if extra == "" {
		http.Error(w, "missing extra", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(extra))
}

func serverFail(w http.ResponseWriter, r *http.Request) {
	boom := r.URL.Query().Get("boom")
	if boom == "" {
		http.Error(w, "fail", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte(boom))
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /lookup", lookup)
	m.HandleFunc("GET /factory", factory())
	m.HandleFunc("GET /helper", viaHelper)
	m.HandleFunc("GET /inverted", inverted)
	m.HandleFunc("GET /inverted-else", invertedElse)
	m.HandleFunc("GET /slot", headerThen)
	m.HandleFunc("GET /optional", optionalCases)
	m.HandleFunc("GET /after", afterReturn)
	m.HandleFunc("GET /fail", serverFail)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue222RequiredQueryParams(t *testing.T) {
	spec := extractStdlibSrc(t, issue222Src)
	got := indexRoutes(spec)

	lookup := got["GET /lookup"]
	require.True(t, paramRequired(lookup, extract.InQuery, "item"))
	require.True(t, paramRequired(lookup, extract.InQuery, "code"))
	require.True(t, paramRequired(lookup, extract.InQuery, "tag"))
	require.True(t, paramRequired(lookup, extract.InQuery, "flag"))
	require.True(t, paramRequired(lookup, extract.InQuery, "keep"))
	require.True(t, hasParam(lookup, extract.InQuery, "page"))
	require.True(t, hasParam(lookup, extract.InQuery, "lang"))
	require.True(t, hasParam(lookup, extract.InQuery, "filter"))
	require.False(t, paramRequired(lookup, extract.InQuery, "page"))
	require.False(t, paramRequired(lookup, extract.InQuery, "lang"))
	require.False(t, paramRequired(lookup, extract.InQuery, "filter"))
	require.True(t, hasStatus(lookup, http.StatusBadRequest))
	require.True(t, hasStatus(lookup, http.StatusOK))

	factory := got["GET /factory"]
	require.True(t, paramRequired(factory, extract.InQuery, "item"))
	require.True(t, hasParam(factory, extract.InHeader, "X-Trace"))
	require.True(t, hasStatus(factory, http.StatusBadRequest))

	helper := got["GET /helper"]
	require.True(t, paramRequired(helper, extract.InQuery, "key"))
	require.True(t, hasStatus(helper, http.StatusBadRequest))

	inverted := got["GET /inverted"]
	require.True(t, hasParam(inverted, extract.InQuery, "name"))
	require.False(t, paramRequired(inverted, extract.InQuery, "name"),
		"reject happens after the present-branch returns, so the parameter stays optional")

	invertedElse := got["GET /inverted-else"]
	require.True(t, paramRequired(invertedElse, extract.InQuery, "id"))

	slot := got["GET /slot"]
	require.True(t, paramRequired(slot, extract.InQuery, "slot"))
	require.True(t, hasStatus(slot, http.StatusBadRequest))
	require.True(t, hasStatus(slot, http.StatusNoContent))

	opt := got["GET /optional"]
	require.True(t, hasParam(opt, extract.InQuery, "mode"))
	require.True(t, hasParam(opt, extract.InQuery, "nested"))
	require.True(t, hasParam(opt, extract.InQuery, "inner"))
	require.True(t, hasParam(opt, extract.InQuery, "alpha"))
	require.True(t, hasParam(opt, extract.InQuery, "beta"))
	require.True(t, hasParam(opt, extract.InQuery, "moved"))
	require.True(t, hasParam(opt, extract.InQuery, "hint"))
	require.False(t, paramRequired(opt, extract.InQuery, "mode"))
	require.False(t, paramRequired(opt, extract.InQuery, "nested"))
	require.False(t, paramRequired(opt, extract.InQuery, "inner"))
	require.False(t, paramRequired(opt, extract.InQuery, "alpha"))
	require.False(t, paramRequired(opt, extract.InQuery, "beta"))
	require.False(t, paramRequired(opt, extract.InQuery, "moved"))
	require.False(t, paramRequired(opt, extract.InQuery, "hint"))

	after := got["GET /after"]
	require.False(t, paramRequired(after, extract.InQuery, "extra"))
	require.True(t, hasParam(after, extract.InQuery, "extra"))

	fail := got["GET /fail"]
	require.False(t, paramRequired(fail, extract.InQuery, "boom"))
	require.True(t, hasParam(fail, extract.InQuery, "boom"))
	require.True(t, hasStatus(fail, http.StatusInternalServerError))
}

const issue222ReviewSrc = `package main

import (
	"net/http"
	"net/url"
)

type bag struct{ url.Values }

func (bag) Has(string) bool { return true }

func (b bag) Get(k string) string {
	if v := b.Values.Get(k); v != "" {
		return v
	}
	return "x"
}

func classify(w http.ResponseWriter, r *http.Request) {
	v := r.Header.Get("X-Value")
	if v == "" {
		http.Error(w, "missing header", http.StatusBadRequest)
		return
	} else {
		v = r.URL.Query().Get("shifted")
	}
	_, _ = w.Write([]byte(v))
}

func held(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("held")
	if v == "" {
		http.Error(w, "missing held", http.StatusBadRequest)
		return
	} else {
		v = "fixed"
	}
	_, _ = w.Write([]byte(v))
}

func unused(w http.ResponseWriter, r *http.Request) {
	_ = func(w http.ResponseWriter, r *http.Request) {
		ghost := r.URL.Query().Get("ghost")
		if ghost == "" {
			http.Error(w, "missing ghost", http.StatusBadRequest)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

func afterHelper(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Skip") == "1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	requireID(w, r)
}

func requireID(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
}

func afterQueryHelper(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Skip") == "1" {
		w.WriteHeader(http.StatusOK)
		return
	}
	requireFlag(r.URL.Query(), w)
}

func requireFlag(q url.Values, w http.ResponseWriter) {
	if !q.Has("flag") {
		http.Error(w, "missing flag", http.StatusBadRequest)
		return
	}
}

func pickSwitch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch {
	case q.Get("pick") == "":
		http.Error(w, "missing pick", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func sel(w http.ResponseWriter, r *http.Request) {
	ch := make(chan struct{})
	select {
	case <-ch:
		v := r.URL.Query().Get("sel")
		if v == "" {
			http.Error(w, "missing sel", http.StatusBadRequest)
			return
		}
	default:
	}
	w.WriteHeader(http.StatusOK)
}

func kindSwitch(w http.ResponseWriter, r *http.Request) {
	var val any = r
	switch val.(type) {
	case *http.Request:
		v := r.URL.Query().Get("kind")
		if v == "" {
			http.Error(w, "missing kind", http.StatusBadRequest)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

func looped(w http.ResponseWriter, r *http.Request) {
	for i := 0; i < 1; i++ {
		v := r.URL.Query().Get("loop")
		if v == "" {
			http.Error(w, "missing loop", http.StatusBadRequest)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

func nestedBypass(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ready") == "1" {
		if r.Header.Get("X-Allow") == "1" {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	item := r.URL.Query().Get("item")
	if item == "" {
		http.Error(w, "missing item", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(item))
}

func switchBypass(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("X-Go") == "1":
		w.WriteHeader(http.StatusOK)
		return
	}
	item := r.URL.Query().Get("item")
	if item == "" {
		http.Error(w, "missing item", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(item))
}

func soft(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("soft") == "" {
		if r.Header.Get("X-Allow") == "1" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "missing soft", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func posted(w http.ResponseWriter, r *http.Request) {
	if r.PostFormValue("posted") == "" {
		http.Error(w, "missing posted", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func formVal(w http.ResponseWriter, r *http.Request) {
	v := r.FormValue("form")
	if v == "" {
		http.Error(w, "missing form", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(v))
}

func formAlias(w http.ResponseWriter, r *http.Request) {
	v := r.FormValue("alias")
	if v == "" {
		http.Error(w, "missing alias", http.StatusBadRequest)
		return
	}
	_, _ = w.Write([]byte(v))
}

func wrapped(w http.ResponseWriter, r *http.Request) {
	b := bag{r.URL.Query()}
	if !b.Has("keep") {
		http.Error(w, "missing keep", http.StatusBadRequest)
		return
	}
	if b.Get("wrap") == "" {
		http.Error(w, "missing wrap", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /classify", classify)
	m.HandleFunc("GET /held", held)
	m.HandleFunc("GET /unused", unused)
	m.HandleFunc("GET /after-helper", afterHelper)
	m.HandleFunc("GET /after-query-helper", afterQueryHelper)
	m.HandleFunc("GET /pick", pickSwitch)
	m.HandleFunc("GET /sel", sel)
	m.HandleFunc("GET /kind", kindSwitch)
	m.HandleFunc("GET /loop", looped)
	m.HandleFunc("GET /nested", nestedBypass)
	m.HandleFunc("GET /switch-bypass", switchBypass)
	m.HandleFunc("GET /soft", soft)
	m.HandleFunc("POST /posted", posted)
	m.HandleFunc("GET /form-get", formVal)
	m.HandleFunc("POST /form-post", formVal)
	m.HandleFunc("GET /alias-get", formAlias)
	m.HandleFunc("POST /alias-post", formAlias)
	m.HandleFunc("GET /wrapped", wrapped)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue222CodeRabbitRound1(t *testing.T) {
	spec := extractStdlibSrc(t, issue222ReviewSrc)
	got := indexRoutes(spec)

	classify := got["GET /classify"]
	require.True(t, hasParam(classify, extract.InQuery, "shifted"))
	require.False(t, paramRequired(classify, extract.InQuery, "shifted"))

	held := got["GET /held"]
	require.True(t, paramRequired(held, extract.InQuery, "held"))

	unused := got["GET /unused"]
	require.True(t, hasParam(unused, extract.InQuery, "ghost"))
	require.False(t, paramRequired(unused, extract.InQuery, "ghost"))

	afterHelper := got["GET /after-helper"]
	require.True(t, hasParam(afterHelper, extract.InQuery, "id"))
	require.False(t, paramRequired(afterHelper, extract.InQuery, "id"))

	afterQuery := got["GET /after-query-helper"]
	require.True(t, hasParam(afterQuery, extract.InQuery, "flag"))
	require.False(t, paramRequired(afterQuery, extract.InQuery, "flag"))

	pick := got["GET /pick"]
	require.True(t, hasParam(pick, extract.InQuery, "pick"))
	require.False(t, paramRequired(pick, extract.InQuery, "pick"))

	sel := got["GET /sel"]
	require.True(t, hasParam(sel, extract.InQuery, "sel"))
	require.False(t, paramRequired(sel, extract.InQuery, "sel"))

	kind := got["GET /kind"]
	require.True(t, hasParam(kind, extract.InQuery, "kind"))
	require.False(t, paramRequired(kind, extract.InQuery, "kind"))

	looped := got["GET /loop"]
	require.True(t, hasParam(looped, extract.InQuery, "loop"))
	require.False(t, paramRequired(looped, extract.InQuery, "loop"))

	nested := got["GET /nested"]
	require.True(t, hasParam(nested, extract.InQuery, "item"))
	require.False(t, paramRequired(nested, extract.InQuery, "item"))

	sw := got["GET /switch-bypass"]
	require.True(t, hasParam(sw, extract.InQuery, "item"))
	require.False(t, paramRequired(sw, extract.InQuery, "item"))

	soft := got["GET /soft"]
	require.True(t, hasParam(soft, extract.InQuery, "soft"))
	require.False(t, paramRequired(soft, extract.InQuery, "soft"))

	posted := got["POST /posted"]
	require.True(t, hasParam(posted, extract.InQuery, "posted"))
	require.False(t, paramRequired(posted, extract.InQuery, "posted"))

	formGet := got["GET /form-get"]
	require.True(t, paramRequired(formGet, extract.InQuery, "form"))

	formPost := got["POST /form-post"]
	require.True(t, hasParam(formPost, extract.InQuery, "form"))
	require.False(t, paramRequired(formPost, extract.InQuery, "form"))

	aliasGet := got["GET /alias-get"]
	require.True(t, paramRequired(aliasGet, extract.InQuery, "alias"))

	aliasPost := got["POST /alias-post"]
	require.True(t, hasParam(aliasPost, extract.InQuery, "alias"))
	require.False(t, paramRequired(aliasPost, extract.InQuery, "alias"))

	wrapped := got["GET /wrapped"]
	require.True(t, hasParam(wrapped, extract.InQuery, "keep"))
	require.False(t, paramRequired(wrapped, extract.InQuery, "keep"))
	require.True(t, hasParam(wrapped, extract.InQuery, "wrap"))
	require.False(t, paramRequired(wrapped, extract.InQuery, "wrap"))
}

func TestExtract_Issue222GinQueryRequired(t *testing.T) {
	spec := mustExtract(t, "gin/issue222", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	page := got["GET /page"]
	require.True(t, hasParam(page, extract.InQuery, "page"))
	require.False(t, paramRequired(page, extract.InQuery, "page"))

	slot := got["GET /slot"]
	require.True(t, paramRequired(slot, extract.InQuery, "slot"))

	mark := got["GET /mark"]
	require.True(t, paramRequired(mark, extract.InQuery, "mark"))

	bindSkip := got["GET /bind-skip"]
	require.True(t, paramRequired(bindSkip, extract.InQuery, "field"),
		"gin binding requiredness must survive an earlier successful return")

	bindOK := got["GET /bind-ok"]
	require.True(t, paramRequired(bindOK, extract.InQuery, "field"))
}
