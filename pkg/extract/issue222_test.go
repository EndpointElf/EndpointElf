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
	require.True(t, hasParam(helper, extract.InQuery, "key"))
	require.False(t, paramRequired(helper, extract.InQuery, "key"),
		"validation helpers do not infer required query parameters")
	require.True(t, hasStatus(helper, http.StatusBadRequest))

	inverted := got["GET /inverted"]
	require.True(t, hasParam(inverted, extract.InQuery, "name"))
	require.False(t, paramRequired(inverted, extract.InQuery, "name"),
		"reject happens after the present-branch returns, so the parameter stays optional")

	invertedElse := got["GET /inverted-else"]
	require.True(t, hasParam(invertedElse, extract.InQuery, "id"))
	require.False(t, paramRequired(invertedElse, extract.InQuery, "id"),
		"inverted else rejections are not simple missing-value checks")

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

const issue222Round2Src = `package main

import (
	"net/http"
)

func delayed(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if r.URL.Query().Get("later") == "" {
			http.Error(w, "missing later", http.StatusBadRequest)
		}
	}()
	w.WriteHeader(http.StatusOK)
}

func delayedHelper(w http.ResponseWriter, r *http.Request) {
	defer requireHold(w, r)
	w.WriteHeader(http.StatusOK)
}

func requireHold(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("hold") == "" {
		http.Error(w, "missing hold", http.StatusBadRequest)
		return
	}
}

func stained(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("stain", "x")
	v := q.Get("stain")
	if v == "" {
		http.Error(w, "missing stain", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func aliased(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := q
	a.Add("extra", "x")
	v := q.Get("extra")
	if v == "" {
		http.Error(w, "missing extra", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func wiped(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Del("wipe")
	v := q.Get("wipe")
	if v == "" {
		http.Error(w, "missing wipe", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func indexed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q["index"] = []string{"x"}
	v := q.Get("index")
	if v == "" {
		http.Error(w, "missing index", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func poked(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("nudge", "1")
	v := r.URL.Query().Get("poke")
	if v == "" {
		http.Error(w, "missing poke", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func ptrWrite(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("slot")
	p := &v
	*p = "x"
	if v == "" {
		http.Error(w, "missing slot", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func closureWrite(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("mark")
	func() {
		v = "x"
	}()
	if v == "" {
		http.Error(w, "missing mark", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func storedWrite(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("note")
	set := func() {
		v = "x"
	}
	set()
	if v == "" {
		http.Error(w, "missing note", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func requirePin(r *http.Request, v string, w http.ResponseWriter) {
	if v == "" {
		http.Error(w, "missing pin", http.StatusBadRequest)
		return
	}
}

func pinQuery(w http.ResponseWriter, r *http.Request) {
	requirePin(r, r.URL.Query().Get("pin"), w)
	w.WriteHeader(http.StatusOK)
}

func pinFormValue(w http.ResponseWriter, r *http.Request) {
	requirePin(r, r.FormValue("pin"), w)
	w.WriteHeader(http.StatusOK)
}

func pinPostForm(w http.ResponseWriter, r *http.Request) {
	requirePin(r, r.PostFormValue("pin"), w)
	w.WriteHeader(http.StatusOK)
}

func jumped(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("jump")
	if r.Header.Get("X-Skip") == "1" {
		goto ok
	}
	if v == "" {
		http.Error(w, "missing jump", http.StatusBadRequest)
		return
	}
ok:
	w.WriteHeader(http.StatusOK)
}

func gotoPresent(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("token")
	if v == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	if false {
		goto done
	}
done:
	w.WriteHeader(http.StatusOK)
}

func mixed(w http.ResponseWriter, r *http.Request) {
	a := r.FormValue("mixed")
	if a == "" {
		http.Error(w, "missing mixed", http.StatusBadRequest)
		return
	}
	b := r.URL.Query().Get("mixed")
	if b == "" {
		http.Error(w, "missing mixed", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /delayed", delayed)
	m.HandleFunc("GET /delayed-helper", delayedHelper)
	m.HandleFunc("GET /stained", stained)
	m.HandleFunc("GET /aliased", aliased)
	m.HandleFunc("GET /wiped", wiped)
	m.HandleFunc("GET /indexed", indexed)
	m.HandleFunc("GET /poked", poked)
	m.HandleFunc("GET /ptr", ptrWrite)
	m.HandleFunc("GET /closure", closureWrite)
	m.HandleFunc("GET /stored", storedWrite)
	m.HandleFunc("GET /pin-query", pinQuery)
	m.HandleFunc("GET /pin-formvalue", pinFormValue)
	m.HandleFunc("POST /pin-formvalue", pinFormValue)
	m.HandleFunc("GET /pin-form", pinPostForm)
	m.HandleFunc("GET /jumped", jumped)
	m.HandleFunc("GET /goto-present", gotoPresent)
	m.HandleFunc("GET /mixed", mixed)
	m.HandleFunc("POST /mixed", mixed)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue222CodeRabbitRound2(t *testing.T) {
	spec := extractStdlibSrc(t, issue222Round2Src)
	got := indexRoutes(spec)

	delayed := got["GET /delayed"]
	require.True(t, hasParam(delayed, extract.InQuery, "later"))
	require.False(t, paramRequired(delayed, extract.InQuery, "later"))

	delayedHelper := got["GET /delayed-helper"]
	require.True(t, hasParam(delayedHelper, extract.InQuery, "hold"))
	require.False(t, paramRequired(delayedHelper, extract.InQuery, "hold"))

	stained := got["GET /stained"]
	require.True(t, hasParam(stained, extract.InQuery, "stain"))
	require.False(t, paramRequired(stained, extract.InQuery, "stain"))

	aliased := got["GET /aliased"]
	require.True(t, hasParam(aliased, extract.InQuery, "extra"))
	require.False(t, paramRequired(aliased, extract.InQuery, "extra"))

	wiped := got["GET /wiped"]
	require.True(t, hasParam(wiped, extract.InQuery, "wipe"))
	require.False(t, paramRequired(wiped, extract.InQuery, "wipe"))

	indexed := got["GET /indexed"]
	require.True(t, hasParam(indexed, extract.InQuery, "index"))
	require.False(t, paramRequired(indexed, extract.InQuery, "index"))

	poked := got["GET /poked"]
	require.True(t, paramRequired(poked, extract.InQuery, "poke"),
		"a fresh Query() copy stays required after a different copy is mutated")

	ptrWrite := got["GET /ptr"]
	require.True(t, hasParam(ptrWrite, extract.InQuery, "slot"))
	require.False(t, paramRequired(ptrWrite, extract.InQuery, "slot"))

	closureWrite := got["GET /closure"]
	require.True(t, hasParam(closureWrite, extract.InQuery, "mark"))
	require.False(t, paramRequired(closureWrite, extract.InQuery, "mark"))

	storedWrite := got["GET /stored"]
	require.True(t, hasParam(storedWrite, extract.InQuery, "note"))
	require.False(t, paramRequired(storedWrite, extract.InQuery, "note"))

	pinQuery := got["GET /pin-query"]
	require.True(t, hasParam(pinQuery, extract.InQuery, "pin"))
	require.False(t, paramRequired(pinQuery, extract.InQuery, "pin"),
		"validation helpers do not infer required query parameters")

	pinFormGet := got["GET /pin-formvalue"]
	require.True(t, hasParam(pinFormGet, extract.InQuery, "pin"))
	require.False(t, paramRequired(pinFormGet, extract.InQuery, "pin"),
		"validation helpers do not infer required query parameters")

	pinFormPost := got["POST /pin-formvalue"]
	require.True(t, hasParam(pinFormPost, extract.InQuery, "pin"))
	require.False(t, paramRequired(pinFormPost, extract.InQuery, "pin"),
		"FormValue cache entries must not reuse Query.Get requiredness")

	pinPost := got["GET /pin-form"]
	require.True(t, hasParam(pinPost, extract.InQuery, "pin"))
	require.False(t, paramRequired(pinPost, extract.InQuery, "pin"))

	jumped := got["GET /jumped"]
	require.True(t, hasParam(jumped, extract.InQuery, "jump"))
	require.False(t, paramRequired(jumped, extract.InQuery, "jump"))

	gotoPresent := got["GET /goto-present"]
	require.True(t, hasParam(gotoPresent, extract.InQuery, "token"))
	require.False(t, paramRequired(gotoPresent, extract.InQuery, "token"),
		"any goto in the function suppresses query requiredness")

	mixedGet := got["GET /mixed"]
	require.True(t, paramRequired(mixedGet, extract.InQuery, "mixed"))

	mixedPost := got["POST /mixed"]
	require.True(t, paramRequired(mixedPost, extract.InQuery, "mixed"),
		"direct Query.Get requiredness survives a FormValue merge on POST")
}

func issue222Round3Src(cleanFirst bool) string {
	const body = `package main

import (
	"net/http"
	"net/url"
)

func requireCode(q url.Values, w http.ResponseWriter) {
	if q.Get("code") == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}
}

func clean(w http.ResponseWriter, r *http.Request) {
	requireCode(r.URL.Query(), w)
	w.WriteHeader(http.StatusOK)
}

func tainted(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("code", "default")
	requireCode(q, w)
	w.WriteHeader(http.StatusOK)
}

func fresh(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("nudge", "1")
	requireCode(r.URL.Query(), w)
	w.WriteHeader(http.StatusOK)
}
`
	if cleanFirst {
		return body + `
func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /clean", clean)
	m.HandleFunc("GET /tainted", tainted)
	m.HandleFunc("GET /fresh", fresh)
	http.ListenAndServe(":8080", m)
}
`
	}
	return body + `
func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /tainted", tainted)
	m.HandleFunc("GET /clean", clean)
	m.HandleFunc("GET /fresh", fresh)
	http.ListenAndServe(":8080", m)
}
`
}

func TestExtract_Issue222CodeRabbitRound3(t *testing.T) {
	for _, cleanFirst := range []bool{true, false} {
		name := "taintedFirst"
		if cleanFirst {
			name = "cleanFirst"
		}
		t.Run(name, func(t *testing.T) {
			spec := extractStdlibSrc(t, issue222Round3Src(cleanFirst))
			got := indexRoutes(spec)

			clean := got["GET /clean"]
			require.True(t, hasParam(clean, extract.InQuery, "code"))
			require.False(t, paramRequired(clean, extract.InQuery, "code"),
				"validation helpers do not infer required query parameters")

			tainted := got["GET /tainted"]
			require.True(t, hasParam(tainted, extract.InQuery, "code"))
			require.False(t, paramRequired(tainted, extract.InQuery, "code"))

			fresh := got["GET /fresh"]
			require.True(t, hasParam(fresh, extract.InQuery, "code"))
			require.False(t, paramRequired(fresh, extract.InQuery, "code"),
				"validation helpers do not infer required query parameters")
		})
	}
}

const issue222Round4Src = `package main

import (
	"net/http"
	"net/url"
	"strconv"
)

func rejectAllow(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Allow") == "yes" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Error(w, "missing", http.StatusBadRequest)
}

func gated(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("gate") == "" {
		rejectAllow(w, r)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func validateSlot(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("slot") == "" {
		http.Error(w, "missing slot", http.StatusBadRequest)
		return false
	}
	return true
}

func bypass(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Bypass") != "yes" && !validateSlot(w, r) {
		return
	}
	w.WriteHeader(http.StatusOK)
}

func validateChip(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("chip") == "" {
		http.Error(w, "missing chip", http.StatusBadRequest)
		return false
	}
	return true
}

func either(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Skip") == "yes" || validateChip(w, r) {
		w.WriteHeader(http.StatusOK)
		return
	}
}

func validatePick(w http.ResponseWriter, r *http.Request) string {
	if r.URL.Query().Get("pick") == "" {
		http.Error(w, "missing pick", http.StatusBadRequest)
		return ""
	}
	return "ok"
}

func switched(w http.ResponseWriter, r *http.Request) {
	switch r.Header.Get("X-Kind") {
	case "plain":
		w.WriteHeader(http.StatusOK)
		return
	case validatePick(w, r):
		return
	}
	w.WriteHeader(http.StatusOK)
}

func requireCode(q url.Values, w http.ResponseWriter) {
	if q.Get("code") == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}
}

func committed(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	requireCode(r.URL.Query(), w)
}

func afterWrite(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	if r.URL.Query().Get("late") == "" {
		http.Error(w, "missing late", http.StatusBadRequest)
		return
	}
}

func validateDead(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("dead") == "" {
		http.Error(w, "missing dead", http.StatusBadRequest)
		return false
	}
	return true
}

func deadAnd(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !validateDead(w, r) {
		return
	}
	w.WriteHeader(http.StatusOK)
}

func validateOmit(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("omit") == "" {
		http.Error(w, "missing omit", http.StatusBadRequest)
		return false
	}
	return true
}

func deadOr(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || validateOmit(w, r) {
		w.WriteHeader(http.StatusOK)
		return
	}
}

func closed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	func() {
		q.Set("mark", "x")
	}()
	if q.Get("mark") == "" {
		http.Error(w, "missing mark", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func joined(w http.ResponseWriter, r *http.Request) {
	var n string
	if r.Header.Get("X-Alt") == "1" {
		n = r.PostFormValue("num")
	} else {
		n = r.URL.Query().Get("num")
	}
	_, _ = strconv.Atoi(n)
	w.WriteHeader(http.StatusOK)
}

func captured(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("held", "default")
	func() {
		if q.Get("held") == "" {
			http.Error(w, "missing held", http.StatusBadRequest)
			return
		}
	}()
	w.WriteHeader(http.StatusOK)
}

func fillCode(q url.Values) {
	q.Set("fill", "default")
}

func defaulted(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fillCode(q)
	if q.Get("fill") == "" {
		http.Error(w, "missing fill", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /gated", gated)
	m.HandleFunc("GET /bypass", bypass)
	m.HandleFunc("GET /either", either)
	m.HandleFunc("GET /switched", switched)
	m.HandleFunc("GET /committed", committed)
	m.HandleFunc("GET /after-write", afterWrite)
	m.HandleFunc("GET /dead-and", deadAnd)
	m.HandleFunc("GET /dead-or", deadOr)
	m.HandleFunc("GET /closed", closed)
	m.HandleFunc("GET /joined", joined)
	m.HandleFunc("GET /captured", captured)
	m.HandleFunc("GET /defaulted", defaulted)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue222CodeRabbitRound4(t *testing.T) {
	spec := extractStdlibSrc(t, issue222Round4Src)
	got := indexRoutes(spec)

	gated := got["GET /gated"]
	require.True(t, hasParam(gated, extract.InQuery, "gate"))
	require.False(t, paramRequired(gated, extract.InQuery, "gate"),
		"a missing-value helper that can return 200 must not mark the parameter required")

	bypass := got["GET /bypass"]
	require.True(t, hasParam(bypass, extract.InQuery, "slot"))
	require.False(t, paramRequired(bypass, extract.InQuery, "slot"),
		"a short-circuit && helper call must not infer requiredness")

	either := got["GET /either"]
	require.True(t, hasParam(either, extract.InQuery, "chip"))
	require.False(t, paramRequired(either, extract.InQuery, "chip"),
		"a short-circuit || helper call must not infer requiredness")

	switched := got["GET /switched"]
	require.True(t, hasParam(switched, extract.InQuery, "pick"))
	require.False(t, paramRequired(switched, extract.InQuery, "pick"),
		"a later switch-case helper expression must not infer requiredness")

	committed := got["GET /committed"]
	require.True(t, hasParam(committed, extract.InQuery, "code"))
	require.False(t, paramRequired(committed, extract.InQuery, "code"),
		"a query helper after WriteHeader(200) must not infer requiredness")

	afterWrite := got["GET /after-write"]
	require.True(t, hasParam(afterWrite, extract.InQuery, "late"))
	require.False(t, paramRequired(afterWrite, extract.InQuery, "late"),
		"a direct missing-query check after WriteHeader(200) must stay optional")

	require.Contains(t, got, "GET /dead-and")
	deadAnd := got["GET /dead-and"]
	require.False(t, hasParam(deadAnd, extract.InQuery, "dead"),
		"a definitely skipped && operand must not be walked")

	require.Contains(t, got, "GET /dead-or")
	deadOr := got["GET /dead-or"]
	require.False(t, hasParam(deadOr, extract.InQuery, "omit"),
		"a definitely skipped || operand must not be walked")

	closed := got["GET /closed"]
	require.True(t, hasParam(closed, extract.InQuery, "mark"))
	require.False(t, paramRequired(closed, extract.InQuery, "mark"),
		"an invoked closure that Set()s a captured query collection must mark it dirty")

	joined := got["GET /joined"]
	require.True(t, hasParam(joined, extract.InQuery, "num"))
	require.Equal(t, "integer", paramSchemaType(joined, extract.InQuery, "num"),
		"joined Query/PostFormValue bindings must keep the name for strconv conversion")
	require.False(t, paramRequired(joined, extract.InQuery, "num"))

	captured := got["GET /captured"]
	require.True(t, hasParam(captured, extract.InQuery, "held"))
	require.False(t, paramRequired(captured, extract.InQuery, "held"),
		"captured closures must inherit query mutation state")

	defaulted := got["GET /defaulted"]
	require.True(t, hasParam(defaulted, extract.InQuery, "fill"))
	require.False(t, paramRequired(defaulted, extract.InQuery, "fill"),
		"a followed helper that Set()s a query collection must return mutation state")
}

const issue222Round5Src = `package main

import (
	"net/http"
)

var useTight bool

func tight(w http.ResponseWriter, r *http.Request) {
	part := r.URL.Query().Get("part")
	if part == "" {
		http.Error(w, "missing part", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func loose(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func choice() http.HandlerFunc {
	if useTight {
		return tight
	}
	return loose
}

func unit(w http.ResponseWriter, r *http.Request) {
	spec := r.URL.Query().Get("unit")
	if spec == "" {
		http.Error(w, "missing unit", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func shield(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Ready") == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	m := http.NewServeMux()
	m.Handle("GET /choice", choice())
	m.Handle("GET /shield", shield(http.HandlerFunc(unit)))
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue222CodeRabbitRound5(t *testing.T) {
	spec := extractStdlibSrc(t, issue222Round5Src)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /choice")
	require.Contains(t, got, "GET /shield")

	choice := got["GET /choice"]
	require.True(t, hasParam(choice, extract.InQuery, "part"))
	require.False(t, paramRequired(choice, extract.InQuery, "part"),
		"strict/lax factory alternatives must not union inferred requiredness")

	shield := got["GET /shield"]
	require.True(t, hasParam(shield, extract.InQuery, "unit"))
	require.False(t, paramRequired(shield, extract.InQuery, "unit"),
		"middleware that can return 204 before the strict handler must keep the parameter optional")
}
