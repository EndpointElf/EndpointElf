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
		token := strings.TrimSpace(r.URL.Query().Get("token"))
		if token == "" {
			http.Error(w, "missing token", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(token))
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
	require.False(t, paramRequired(lookup, extract.InQuery, "page"))
	require.False(t, paramRequired(lookup, extract.InQuery, "lang"))
	require.False(t, paramRequired(lookup, extract.InQuery, "filter"))
	require.True(t, hasStatus(lookup, http.StatusBadRequest))
	require.True(t, hasStatus(lookup, http.StatusOK))

	factory := got["GET /factory"]
	require.True(t, paramRequired(factory, extract.InQuery, "token"))
	require.True(t, hasStatus(factory, http.StatusBadRequest))

	helper := got["GET /helper"]
	require.True(t, paramRequired(helper, extract.InQuery, "key"))
	require.True(t, hasStatus(helper, http.StatusBadRequest))

	inverted := got["GET /inverted"]
	require.False(t, paramRequired(inverted, extract.InQuery, "name"),
		"reject happens after the present-branch returns, so the parameter stays optional")

	invertedElse := got["GET /inverted-else"]
	require.True(t, paramRequired(invertedElse, extract.InQuery, "id"))

	slot := got["GET /slot"]
	require.True(t, paramRequired(slot, extract.InQuery, "slot"))
	require.True(t, hasStatus(slot, http.StatusBadRequest))
	require.True(t, hasStatus(slot, http.StatusNoContent))

	opt := got["GET /optional"]
	require.False(t, paramRequired(opt, extract.InQuery, "mode"))
	require.False(t, paramRequired(opt, extract.InQuery, "nested"))
	require.False(t, paramRequired(opt, extract.InQuery, "inner"))
	require.False(t, paramRequired(opt, extract.InQuery, "alpha"))
	require.False(t, paramRequired(opt, extract.InQuery, "beta"))
	require.False(t, paramRequired(opt, extract.InQuery, "moved"))
	require.False(t, paramRequired(opt, extract.InQuery, "hint"))
	require.True(t, hasParam(opt, extract.InQuery, "nested"))
	require.True(t, hasParam(opt, extract.InQuery, "inner"))
	require.True(t, hasParam(opt, extract.InQuery, "alpha"))
	require.True(t, hasParam(opt, extract.InQuery, "hint"))

	after := got["GET /after"]
	require.False(t, paramRequired(after, extract.InQuery, "extra"))
	require.True(t, hasParam(after, extract.InQuery, "extra"))

	fail := got["GET /fail"]
	require.False(t, paramRequired(fail, extract.InQuery, "boom"))
	require.True(t, hasParam(fail, extract.InQuery, "boom"))
	require.True(t, hasStatus(fail, http.StatusInternalServerError))
}
