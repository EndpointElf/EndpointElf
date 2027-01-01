package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 140: remaining CodeRabbit round-5 findings from PR #132.
// Shared-root joined pointer fields can keep stale writer provenance, and a
// Write override that discards output can still be treated as forwarding.
const issue140Src = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shared-root-private-sibling", sharedRootPrivateSibling)
	mux.HandleFunc("GET /shared-root-both-live", sharedRootBothLive)
	mux.HandleFunc("GET /shared-root-live-write", sharedRootLiveWrite)
	mux.HandleFunc("GET /shared-root-whole-value", sharedRootWholeValue)
	mux.HandleFunc("GET /shared-root-whole-value-live", sharedRootWholeValueLive)
	mux.HandleFunc("GET /separate-root-private", separateRootPrivate)
	mux.HandleFunc("GET /discard-write", discardWrite)
	mux.HandleFunc("GET /promoted-write", promotedWrite)
	mux.HandleFunc("GET /forward-write", forwardWriteOverride)
	mux.HandleFunc("GET /discard-fprint", discardFprint)
	mux.HandleFunc("GET /promoted-fprint", promotedFprint)
	mux.HandleFunc("GET /discard-writestring", discardWriteString)
	mux.HandleFunc("GET /discard-encode", discardEncode)
	mux.HandleFunc("GET /promoted-encode", promotedEncode)
	http.ListenAndServe(":8080", mux)
}

func requireKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func requireToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type cell struct{ W http.ResponseWriter }

type row struct {
	Left  cell
	Right cell
}

func sharedRootPrivateSibling(w http.ResponseWriter, r *http.Request) {
	var box row
	box.Left.W = w
	box.Right.W = w
	p := &box.Left
	if r.URL.Query().Get("side") != "" {
		p = &box.Right
	}
	box.Left.W = httptest.NewRecorder()
	requireKey(p.W, r)
	requireToken(w, r)
}

func sharedRootBothLive(w http.ResponseWriter, r *http.Request) {
	var box row
	box.Left.W = w
	box.Right.W = w
	p := &box.Left
	if r.URL.Query().Get("side") != "" {
		p = &box.Right
	}
	requireKey(p.W, r)
	requireToken(w, r)
}

func sharedRootLiveWrite(w http.ResponseWriter, r *http.Request) {
	var box row
	box.Left.W = httptest.NewRecorder()
	box.Right.W = httptest.NewRecorder()
	p := &box.Left
	if r.URL.Query().Get("side") != "" {
		p = &box.Right
	}
	p.W = w
	box.Left.W = w
	requireKey(p.W, r)
	requireToken(w, r)
}

func sharedRootWholeValue(w http.ResponseWriter, r *http.Request) {
	var box row
	box.Left.W = w
	box.Right.W = w
	p := &box.Left
	if r.URL.Query().Get("side") != "" {
		p = &box.Right
	}
	var next row
	next.Left.W = httptest.NewRecorder()
	next.Right.W = w
	box = next
	requireKey(p.W, r)
	requireToken(w, r)
}

func sharedRootWholeValueLive(w http.ResponseWriter, r *http.Request) {
	var box row
	box.Left.W = w
	box.Right.W = w
	p := &box.Left
	if r.URL.Query().Get("side") != "" {
		p = &box.Right
	}
	var next row
	next.Left.W = w
	next.Right.W = w
	box = next
	requireKey(p.W, r)
	requireToken(w, r)
}

func separateRootPrivate(w http.ResponseWriter, r *http.Request) {
	var left, right cell
	left.W = w
	right.W = w
	p := &left
	if r.URL.Query().Get("side") != "" {
		p = &right
	}
	left.W = httptest.NewRecorder()
	requireKey(p.W, r)
	requireToken(w, r)
}

type mute struct{ http.ResponseWriter }

func (m mute) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m mute) WriteHeader(int) {
	_, _ = m.Write([]byte("dropped"))
}

func discardWrite(w http.ResponseWriter, r *http.Request) {
	requireKey(mute{w}, r)
	requireToken(w, r)
}

type loud struct{ http.ResponseWriter }

func (l loud) WriteHeader(int) {
	_, _ = l.Write([]byte("ok"))
}

func promotedWrite(w http.ResponseWriter, r *http.Request) {
	requireKey(loud{w}, r)
	requireToken(w, r)
}

type echo struct{ http.ResponseWriter }

func (e echo) Write(b []byte) (int, error) {
	return e.ResponseWriter.Write(b)
}

func (e echo) WriteHeader(int) {
	_, _ = e.Write([]byte("ok"))
}

func forwardWriteOverride(w http.ResponseWriter, r *http.Request) {
	requireKey(echo{w}, r)
	requireToken(w, r)
}

type mutePrint struct{ http.ResponseWriter }

func (m mutePrint) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m mutePrint) WriteHeader(int) {
	fmt.Fprint(m, "dropped")
}

func discardFprint(w http.ResponseWriter, r *http.Request) {
	requireKey(mutePrint{w}, r)
	requireToken(w, r)
}

type loudPrint struct{ http.ResponseWriter }

func (l loudPrint) WriteHeader(int) {
	fmt.Fprint(l, "ok")
}

func promotedFprint(w http.ResponseWriter, r *http.Request) {
	requireKey(loudPrint{w}, r)
	requireToken(w, r)
}

type muteString struct{ http.ResponseWriter }

func (m muteString) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteString) WriteHeader(int) {
	_, _ = io.WriteString(m, "dropped")
}

func discardWriteString(w http.ResponseWriter, r *http.Request) {
	requireKey(muteString{w}, r)
	requireToken(w, r)
}

type muteJSON struct{ http.ResponseWriter }

func (m muteJSON) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteJSON) WriteHeader(int) {
	_ = json.NewEncoder(m).Encode("dropped")
}

func discardEncode(w http.ResponseWriter, r *http.Request) {
	requireKey(muteJSON{w}, r)
	requireToken(w, r)
}

type loudJSON struct{ http.ResponseWriter }

func (l loudJSON) WriteHeader(int) {
	_ = json.NewEncoder(l).Encode("ok")
}

func promotedEncode(w http.ResponseWriter, r *http.Request) {
	requireKey(loudJSON{w}, r)
	requireToken(w, r)
}
`

func TestExtract_Issue140SharedRootPointerField(t *testing.T) {
	spec := extractStdlibSrc(t, issue140Src)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("private_sibling_does_not_keep_stale_pointer", func(t *testing.T) {
		require.Contains(t, got, "GET /shared-root-private-sibling")
		r := got["GET /shared-root-private-sibling"]
		require.Equal(t, tokenOnly, r.Security, "replacing one shared-root target with a recorder must drop the API-key gate")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("both_nested_fields_live", func(t *testing.T) {
		require.Contains(t, got, "GET /shared-root-both-live")
		r := got["GET /shared-root-both-live"]
		require.Equal(t, andKeyToken, r.Security, "p.W must stay live when both nested targets hold the live writer")
	})

	t.Run("live_write_keeps_already_live_pointer", func(t *testing.T) {
		require.Contains(t, got, "GET /shared-root-live-write")
		r := got["GET /shared-root-live-write"]
		require.Equal(t, andKeyToken, r.Security, "a live write to one nested target must not kill already-live p.W")
	})

	t.Run("whole_value_private_and_live", func(t *testing.T) {
		require.Contains(t, got, "GET /shared-root-whole-value")
		r := got["GET /shared-root-whole-value"]
		require.Equal(t, tokenOnly, r.Security, "whole-value replacement with a private nested writer must drop the API-key gate")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("whole_value_both_live", func(t *testing.T) {
		require.Contains(t, got, "GET /shared-root-whole-value-live")
		r := got["GET /shared-root-whole-value-live"]
		require.Equal(t, andKeyToken, r.Security, "whole-value replacement that keeps both nested writers live must keep the API-key gate")
	})

	t.Run("separate_root_private_control", func(t *testing.T) {
		require.Contains(t, got, "GET /separate-root-private")
		r := got["GET /separate-root-private"]
		require.Equal(t, tokenOnly, r.Security, "private overwrite of one separate-root target must drop the API-key gate")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}

func TestExtract_Issue140EffectiveWriteMethod(t *testing.T) {
	spec := extractStdlibSrc(t, issue140Src)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("discarding_write_override", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-write")
		r := got["GET /discard-write"]
		require.Equal(t, tokenOnly, r.Security, "WriteHeader that calls a discarding Write override must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("promoted_write_control", func(t *testing.T) {
		require.Contains(t, got, "GET /promoted-write")
		r := got["GET /promoted-write"]
		require.Equal(t, andKeyToken, r.Security, "WriteHeader that calls a promoted Write must keep apiKeyAuth")
	})

	t.Run("forwarding_write_override", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-write")
		r := got["GET /forward-write"]
		require.Equal(t, andKeyToken, r.Security, "Write override that forwards to the embedded writer must keep apiKeyAuth")
	})

	t.Run("discarding_fprint", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-fprint")
		r := got["GET /discard-fprint"]
		require.Equal(t, tokenOnly, r.Security, "fmt.Fprint to a discarding Write override must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("promoted_fprint_control", func(t *testing.T) {
		require.Contains(t, got, "GET /promoted-fprint")
		r := got["GET /promoted-fprint"]
		require.Equal(t, andKeyToken, r.Security, "fmt.Fprint through a promoted Write must keep apiKeyAuth")
	})

	t.Run("discarding_writestring", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-writestring")
		r := got["GET /discard-writestring"]
		require.Equal(t, tokenOnly, r.Security, "io.WriteString to a discarding Write override must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("discarding_encode", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-encode")
		r := got["GET /discard-encode"]
		require.Equal(t, tokenOnly, r.Security, "json.Encoder to a discarding Write override must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("promoted_encode_control", func(t *testing.T) {
		require.Contains(t, got, "GET /promoted-encode")
		r := got["GET /promoted-encode"]
		require.Equal(t, andKeyToken, r.Security, "json.Encoder through a promoted Write must keep apiKeyAuth")
	})
}
