package extract_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// Issue 131: when an outer-loop revisit suppresses a nested inner-loop
// revisit, the conservative loop summary must not union assignments from
// terminating branches into the loop-exit environment. Handler b is assigned
// only on a branch that returns a; the constructor's final return is always a.
// The control returns h on that branch so both handlers are live.
const issue131Src = `package main

import "net/http"

func a(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/a" {
		w.WriteHeader(http.StatusOK)
	}
}

func b(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/b" {
		w.WriteHeader(http.StatusCreated)
	}
}

func ctrlA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ctrl-a" {
		w.WriteHeader(http.StatusOK)
	}
}

func ctrlB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ctrl-b" {
		w.WriteHeader(http.StatusCreated)
	}
}

func makeOnlyA(flag bool) http.Handler {
	h := http.HandlerFunc(a)
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(b)
				return http.HandlerFunc(a)
			}
			h = http.HandlerFunc(a)
		}
	}
	return h
}

func makeBoth(flag bool) http.Handler {
	h := http.HandlerFunc(ctrlA)
	for i := 0; i < 2; i = i + 1 {
		for j := 0; j < 2; j = j + 1 {
			if flag {
				h = http.HandlerFunc(ctrlB)
				return h
			}
			h = http.HandlerFunc(ctrlA)
		}
	}
	return h
}

func main() {
	go http.ListenAndServe(":8081", makeBoth(false))
	http.ListenAndServe(":8080", makeOnlyA(false))
}
`

func TestExtract_Issue131SuppressedInnerLoopTerminatingAssign(t *testing.T) {
	spec := extractStdlibSrc(t, issue131Src)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /a")
	require.True(t, hasStatus(got["GET /a"], http.StatusOK))
	require.NotContains(t, got, "GET /b", "h = b on a returning inner-loop branch must not reach return h")

	require.Contains(t, got, "GET /ctrl-a")
	require.Contains(t, got, "GET /ctrl-b", "returning h after h = b must keep both handlers")
	require.True(t, hasStatus(got["GET /ctrl-a"], http.StatusOK))
	require.True(t, hasStatus(got["GET /ctrl-b"], http.StatusCreated))
}
