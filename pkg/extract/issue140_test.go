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
	"strings"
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
	mux.HandleFunc("GET /alias-writer-fprint", aliasWriterFprint)
	mux.HandleFunc("GET /alias-discard-fprint", aliasDiscardFprint)
	mux.HandleFunc("GET /alias-embedded-fprint", aliasEmbeddedFprint)
	mux.HandleFunc("GET /forward-writestring-method", forwardWriteStringMethod)
	mux.HandleFunc("GET /discard-writestring-method", discardWriteStringMethod)
	mux.HandleFunc("GET /forward-writestring-direct", forwardWriteStringDirect)
	mux.HandleFunc("GET /forward-readfrom", forwardReadFrom)
	mux.HandleFunc("GET /discard-readfrom", discardReadFrom)
	mux.HandleFunc("GET /discard-copy-write", discardCopyWrite)
	mux.HandleFunc("GET /writeto-before-readfrom", writeToBeforeReadFrom)
	mux.HandleFunc("GET /copy-reader-alias-writeto", copyReaderAliasWriteTo)
	mux.HandleFunc("GET /copy-reader-alias-only", copyReaderAliasOnly)
	mux.HandleFunc("GET /copy-reader-opaque", copyReaderOpaque)
	mux.HandleFunc("GET /helper-writer-param", helperWriterParam)
	mux.HandleFunc("GET /helper-writer-drop", helperWriterDrop)
	mux.HandleFunc("GET /discard-writestring-live-write", discardWriteStringLiveWrite)
	mux.HandleFunc("GET /discard-writestring-live-write-alias", discardWriteStringLiveWriteAlias)
	mux.HandleFunc("GET /absent-writestring-live-write", absentWriteStringLiveWrite)
	mux.HandleFunc("GET /copy-concrete-conv-strip-writeto", copyConcreteConvStripWriteTo)
	mux.HandleFunc("GET /copy-concrete-conv-strip-writeto-drop-rf", copyConcreteConvStripWriteToDropRF)
	mux.HandleFunc("GET /copy-iface-conv-writeto", copyIfaceConvWriteTo)
	mux.HandleFunc("GET /writestring-join-both-fwd", writeStringJoinBothFwd)
	mux.HandleFunc("GET /writestring-join-discard-ws", writeStringJoinDiscardWS)
	mux.HandleFunc("GET /writestring-iface-alias", writeStringIfaceAlias)
	mux.HandleFunc("GET /writestring-iface-alias-discard", writeStringIfaceAliasDiscard)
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

type loudAlias struct{ http.ResponseWriter }

func (l loudAlias) WriteHeader(int) {
	var out io.Writer = l.ResponseWriter
	fmt.Fprint(out, "ok")
}

func aliasWriterFprint(w http.ResponseWriter, r *http.Request) {
	requireKey(loudAlias{w}, r)
	requireToken(w, r)
}

type muteAlias struct{ http.ResponseWriter }

func (m muteAlias) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteAlias) WriteHeader(int) {
	var out io.Writer = m
	fmt.Fprint(out, "dropped")
}

func aliasDiscardFprint(w http.ResponseWriter, r *http.Request) {
	requireKey(muteAlias{w}, r)
	requireToken(w, r)
}

type muteEmbedAlias struct{ http.ResponseWriter }

func (m muteEmbedAlias) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteEmbedAlias) WriteHeader(int) {
	var out io.Writer = m.ResponseWriter
	fmt.Fprint(out, "ok")
}

func aliasEmbeddedFprint(w http.ResponseWriter, r *http.Request) {
	requireKey(muteEmbedAlias{w}, r)
	requireToken(w, r)
}

type muteStringFwd struct{ http.ResponseWriter }

func (m muteStringFwd) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteStringFwd) WriteString(s string) (int, error) {
	return m.ResponseWriter.Write([]byte(s))
}

func (m muteStringFwd) WriteHeader(int) {
	var out io.Writer = m
	_, _ = io.WriteString(out, "ok")
}

func forwardWriteStringMethod(w http.ResponseWriter, r *http.Request) {
	requireKey(muteStringFwd{w}, r)
	requireToken(w, r)
}

type muteStringDrop struct{ http.ResponseWriter }

func (m muteStringDrop) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteStringDrop) WriteString(s string) (int, error) {
	return len(s), nil
}

func (m muteStringDrop) WriteHeader(int) {
	var out io.Writer = m
	_, _ = io.WriteString(out, "dropped")
}

type muteStringDirect struct{ http.ResponseWriter }

func (m muteStringDirect) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteStringDirect) WriteString(s string) (int, error) {
	return m.ResponseWriter.Write([]byte(s))
}

func (m muteStringDirect) WriteHeader(int) {
	_, _ = io.WriteString(m, "ok")
}

func forwardWriteStringDirect(w http.ResponseWriter, r *http.Request) {
	requireKey(muteStringDirect{w}, r)
	requireToken(w, r)
}

func discardWriteStringMethod(w http.ResponseWriter, r *http.Request) {
	requireKey(muteStringDrop{w}, r)
	requireToken(w, r)
}

type onlyReader struct{}

func (onlyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'x'
	return 1, io.EOF
}

type muteReadFrom struct{ http.ResponseWriter }

func (m muteReadFrom) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteReadFrom) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := m.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (m muteReadFrom) WriteHeader(int) {
	_, _ = io.Copy(m, onlyReader{})
}

func forwardReadFrom(w http.ResponseWriter, r *http.Request) {
	requireKey(muteReadFrom{w}, r)
	requireToken(w, r)
}

type muteReadFromDrop struct{ http.ResponseWriter }

func (m muteReadFromDrop) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteReadFromDrop) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (m muteReadFromDrop) WriteHeader(int) {
	_, _ = io.Copy(m, onlyReader{})
}

func discardReadFrom(w http.ResponseWriter, r *http.Request) {
	requireKey(muteReadFromDrop{w}, r)
	requireToken(w, r)
}

type muteCopyWrite struct{ http.ResponseWriter }

func (m muteCopyWrite) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteCopyWrite) WriteHeader(int) {
	_, _ = io.Copy(m, onlyReader{})
}

func discardCopyWrite(w http.ResponseWriter, r *http.Request) {
	requireKey(muteCopyWrite{w}, r)
	requireToken(w, r)
}

type muteReadFromWriteTo struct{ http.ResponseWriter }

func (m muteReadFromWriteTo) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteReadFromWriteTo) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := m.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (m muteReadFromWriteTo) WriteHeader(int) {
	_, _ = io.Copy(m, strings.NewReader("ok"))
}

func writeToBeforeReadFrom(w http.ResponseWriter, r *http.Request) {
	requireKey(muteReadFromWriteTo{w}, r)
	requireToken(w, r)
}

type dropRF struct{ http.ResponseWriter }

func (d dropRF) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

type loudDropRFAlias struct{ dropRF }

func (l loudDropRFAlias) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	_, _ = io.Copy(l, src)
}

func copyReaderAliasWriteTo(w http.ResponseWriter, r *http.Request) {
	requireKey(loudDropRFAlias{dropRF{w}}, r)
	requireToken(w, r)
}

type loudDropRFOnly struct{ dropRF }

func (l loudDropRFOnly) WriteHeader(int) {
	var src io.Reader = onlyReader{}
	_, _ = io.Copy(l, src)
}

func copyReaderAliasOnly(w http.ResponseWriter, r *http.Request) {
	requireKey(loudDropRFOnly{dropRF{w}}, r)
	requireToken(w, r)
}

func opaqueReader() io.Reader { return onlyReader{} }

type loudDropRFOpaque struct{ dropRF }

func (l loudDropRFOpaque) WriteHeader(int) {
	var src io.Reader = opaqueReader()
	_, _ = io.Copy(l, src)
}

func copyReaderOpaque(w http.ResponseWriter, r *http.Request) {
	requireKey(loudDropRFOpaque{dropRF{w}}, r)
	requireToken(w, r)
}

func sendBytes(out io.Writer, b []byte) (int, error) {
	return out.Write(b)
}

func dropBytes(out io.Writer, b []byte) (int, error) {
	return len(b), nil
}

type echoSend struct{ http.ResponseWriter }

func (e echoSend) Write(b []byte) (int, error) {
	return sendBytes(e.ResponseWriter, b)
}

func (e echoSend) WriteHeader(int) {
	_, _ = e.Write([]byte("ok"))
}

func helperWriterParam(w http.ResponseWriter, r *http.Request) {
	requireKey(echoSend{w}, r)
	requireToken(w, r)
}

type muteDrop struct{ http.ResponseWriter }

func (m muteDrop) Write(b []byte) (int, error) {
	return dropBytes(m, b)
}

func (m muteDrop) WriteHeader(int) {
	_, _ = m.Write([]byte("dropped"))
}

func helperWriterDrop(w http.ResponseWriter, r *http.Request) {
	requireKey(muteDrop{w}, r)
	requireToken(w, r)
}

type dropStringLiveWrite struct{ http.ResponseWriter }

func (m dropStringLiveWrite) Write(b []byte) (int, error) {
	return m.ResponseWriter.Write(b)
}

func (m dropStringLiveWrite) WriteString(s string) (int, error) {
	return len(s), nil
}

func (m dropStringLiveWrite) WriteHeader(int) {
	_, _ = io.WriteString(m, "dropped")
}

func discardWriteStringLiveWrite(w http.ResponseWriter, r *http.Request) {
	requireKey(dropStringLiveWrite{w}, r)
	requireToken(w, r)
}

type dropStringLiveWriteAlias struct{ http.ResponseWriter }

func (m dropStringLiveWriteAlias) Write(b []byte) (int, error) {
	return m.ResponseWriter.Write(b)
}

func (m dropStringLiveWriteAlias) WriteString(s string) (int, error) {
	return len(s), nil
}

func (m dropStringLiveWriteAlias) WriteHeader(int) {
	var out io.Writer = m
	_, _ = io.WriteString(out, "dropped")
}

func discardWriteStringLiveWriteAlias(w http.ResponseWriter, r *http.Request) {
	requireKey(dropStringLiveWriteAlias{w}, r)
	requireToken(w, r)
}

type loudNoString struct{ http.ResponseWriter }

func (l loudNoString) WriteHeader(int) {
	_, _ = io.WriteString(l, "ok")
}

func absentWriteStringLiveWrite(w http.ResponseWriter, r *http.Request) {
	requireKey(loudNoString{w}, r)
	requireToken(w, r)
}

type withWT struct{ s string }

func (w withWT) Read(p []byte) (int, error) {
	if w.s == "" {
		return 0, io.EOF
	}
	n := copy(p, w.s)
	return n, io.EOF
}

func (w withWT) WriteTo(dst io.Writer) (int64, error) {
	n, err := dst.Write([]byte(w.s))
	return int64(n), err
}

type noWT withWT

func (n noWT) Read(p []byte) (int, error) {
	return withWT(n).Read(p)
}

type muteRFConcreteConv struct{ http.ResponseWriter }

func (m muteRFConcreteConv) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteRFConcreteConv) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := m.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (m muteRFConcreteConv) WriteHeader(int) {
	_, _ = io.Copy(m, noWT(withWT{s: "ok"}))
}

func copyConcreteConvStripWriteTo(w http.ResponseWriter, r *http.Request) {
	requireKey(muteRFConcreteConv{w}, r)
	requireToken(w, r)
}

type loudDropRFConcreteConv struct{ dropRF }

func (l loudDropRFConcreteConv) WriteHeader(int) {
	_, _ = io.Copy(l, noWT(withWT{s: "ok"}))
}

func copyConcreteConvStripWriteToDropRF(w http.ResponseWriter, r *http.Request) {
	requireKey(loudDropRFConcreteConv{dropRF{w}}, r)
	requireToken(w, r)
}

type loudDropRFIfaceConv struct{ dropRF }

func (l loudDropRFIfaceConv) WriteHeader(int) {
	_, _ = io.Copy(l, io.Reader(strings.NewReader("ok")))
}

func copyIfaceConvWriteTo(w http.ResponseWriter, r *http.Request) {
	requireKey(loudDropRFIfaceConv{dropRF{w}}, r)
	requireToken(w, r)
}

type muteWSFwd struct{ http.ResponseWriter }

func (m muteWSFwd) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteWSFwd) WriteString(s string) (int, error) {
	return m.ResponseWriter.Write([]byte(s))
}

func (m muteWSFwd) WriteHeader(code int) {
	var out io.Writer = m
	if code > 0 {
		out = m.ResponseWriter
	}
	_, _ = io.WriteString(out, "ok")
}

func writeStringJoinBothFwd(w http.ResponseWriter, r *http.Request) {
	requireKey(muteWSFwd{w}, r)
	requireToken(w, r)
}

type muteWSJoinDrop struct{ http.ResponseWriter }

func (m muteWSJoinDrop) Write(b []byte) (int, error) {
	return len(b), nil
}

func (m muteWSJoinDrop) WriteString(s string) (int, error) {
	return len(s), nil
}

func (m muteWSJoinDrop) WriteHeader(code int) {
	var out io.Writer = m
	if code > 0 {
		out = m.ResponseWriter
	}
	_, _ = io.WriteString(out, "ok")
}

func writeStringJoinDiscardWS(w http.ResponseWriter, r *http.Request) {
	requireKey(muteWSJoinDrop{w}, r)
	requireToken(w, r)
}

type echoWS struct{ http.ResponseWriter }

func (e echoWS) Write(b []byte) (int, error) {
	return e.ResponseWriter.Write(b)
}

func (e echoWS) WriteString(s string) (int, error) {
	return e.ResponseWriter.Write([]byte(s))
}

func (e echoWS) WriteHeader(int) {
	var out interface {
		io.Writer
		io.StringWriter
	} = e
	_, _ = io.WriteString(out, "ok")
}

func writeStringIfaceAlias(w http.ResponseWriter, r *http.Request) {
	requireKey(echoWS{w}, r)
	requireToken(w, r)
}

type dropWSIface struct{ http.ResponseWriter }

func (m dropWSIface) Write(b []byte) (int, error) {
	return m.ResponseWriter.Write(b)
}

func (m dropWSIface) WriteString(s string) (int, error) {
	return len(s), nil
}

func (m dropWSIface) WriteHeader(int) {
	var out interface {
		io.Writer
		io.StringWriter
	} = m
	_, _ = io.WriteString(out, "ok")
}

func writeStringIfaceAliasDiscard(w http.ResponseWriter, r *http.Request) {
	requireKey(dropWSIface{w}, r)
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

func TestExtract_Issue140WriterAliasAndIODispatch(t *testing.T) {
	spec := extractStdlibSrc(t, issue140Src)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("io_writer_alias_of_live_dest", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-writer-fprint")
		r := got["GET /alias-writer-fprint"]
		require.Equal(t, andKeyToken, r.Security, "fmt.Fprint through an io.Writer alias of a live ResponseWriter must keep apiKeyAuth")
	})

	t.Run("io_writer_alias_of_discarding_wrapper", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-discard-fprint")
		r := got["GET /alias-discard-fprint"]
		require.Equal(t, tokenOnly, r.Security, "fmt.Fprint through an io.Writer alias of a discarding writer must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("io_writer_alias_of_embedded_live_writer", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-embedded-fprint")
		r := got["GET /alias-embedded-fprint"]
		require.Equal(t, andKeyToken, r.Security, "fmt.Fprint through an io.Writer alias of the embedded live writer must keep apiKeyAuth")
	})

	t.Run("forwarding_writestring_method", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-writestring-method")
		r := got["GET /forward-writestring-method"]
		require.Equal(t, andKeyToken, r.Security, "io.WriteString through an io.Writer alias must keep forwarding WriteString provenance")
	})

	t.Run("discarding_writestring_method", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-writestring-method")
		r := got["GET /discard-writestring-method"]
		require.Equal(t, tokenOnly, r.Security, "a discarding WriteString method must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("forwarding_writestring_direct", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-writestring-direct")
		r := got["GET /forward-writestring-direct"]
		require.Equal(t, andKeyToken, r.Security, "io.WriteString on a concrete dest with WriteString must keep apiKeyAuth")
	})

	t.Run("forwarding_readfrom_reader_only_source", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-readfrom")
		r := got["GET /forward-readfrom"]
		require.Equal(t, andKeyToken, r.Security, "io.Copy must follow ReadFrom when the source has no WriteTo")
	})

	t.Run("discarding_readfrom_reader_only_source", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-readfrom")
		r := got["GET /discard-readfrom"]
		require.Equal(t, tokenOnly, r.Security, "a discarding ReadFrom method must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("copy_write_fallback_reader_only_source", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-copy-write")
		r := got["GET /discard-copy-write"]
		require.Equal(t, tokenOnly, r.Security, "io.Copy through a discarding Write with no ReadFrom must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("writeto_before_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /writeto-before-readfrom")
		r := got["GET /writeto-before-readfrom"]
		require.Equal(t, tokenOnly, r.Security, "io.Copy must use WriteTo before ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("copy_reader_alias_hides_writeto", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-reader-alias-writeto")
		r := got["GET /copy-reader-alias-writeto"]
		require.Equal(t, andKeyToken, r.Security, "io.Copy must resolve WriteTo through an io.Reader alias of strings.NewReader")
	})

	t.Run("copy_reader_alias_only_reader", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-reader-alias-only")
		r := got["GET /copy-reader-alias-only"]
		require.Equal(t, tokenOnly, r.Security, "io.Copy through discarding ReadFrom with a reader-only source must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("copy_reader_opaque_conservative", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-reader-opaque")
		r := got["GET /copy-reader-opaque"]
		require.Equal(t, andKeyToken, r.Security, "unknown Copy source must not drop live Write forwarding")
	})

	t.Run("helper_io_writer_param_forwards", func(t *testing.T) {
		require.Contains(t, got, "GET /helper-writer-param")
		r := got["GET /helper-writer-param"]
		require.Equal(t, andKeyToken, r.Security, "Write helper taking io.Writer must keep apiKeyAuth")
	})

	t.Run("helper_io_writer_param_discards", func(t *testing.T) {
		require.Contains(t, got, "GET /helper-writer-drop")
		r := got["GET /helper-writer-drop"]
		require.Equal(t, tokenOnly, r.Security, "io.Writer helper that discards must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("discarding_writestring_live_write", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-writestring-live-write")
		r := got["GET /discard-writestring-live-write"]
		require.Equal(t, tokenOnly, r.Security, "io.WriteString must not fall back to Write when WriteString exists")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("discarding_writestring_live_write_alias", func(t *testing.T) {
		require.Contains(t, got, "GET /discard-writestring-live-write-alias")
		r := got["GET /discard-writestring-live-write-alias"]
		require.Equal(t, tokenOnly, r.Security, "a discarding WriteString alias must not fall back to Write")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("absent_writestring_live_write", func(t *testing.T) {
		require.Contains(t, got, "GET /absent-writestring-live-write")
		r := got["GET /absent-writestring-live-write"]
		require.Equal(t, andKeyToken, r.Security, "io.WriteString must use Write when WriteString is absent")
	})

	t.Run("copy_concrete_conv_strips_writeto", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-concrete-conv-strip-writeto")
		r := got["GET /copy-concrete-conv-strip-writeto"]
		require.Equal(t, andKeyToken, r.Security, "concrete conversion that drops WriteTo must use forwarding ReadFrom")
	})

	t.Run("copy_concrete_conv_strips_writeto_drop_rf", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-concrete-conv-strip-writeto-drop-rf")
		r := got["GET /copy-concrete-conv-strip-writeto-drop-rf"]
		require.Equal(t, tokenOnly, r.Security, "concrete conversion that drops WriteTo must use discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("copy_iface_conv_keeps_writeto", func(t *testing.T) {
		require.Contains(t, got, "GET /copy-iface-conv-writeto")
		r := got["GET /copy-iface-conv-writeto"]
		require.Equal(t, andKeyToken, r.Security, "interface conversion must still recover WriteTo provenance")
	})

	t.Run("writestring_join_both_forward", func(t *testing.T) {
		require.Contains(t, got, "GET /writestring-join-both-fwd")
		r := got["GET /writestring-join-both-fwd"]
		require.Equal(t, andKeyToken, r.Security, "joined io.WriteString dispatch must keep forwarding when each branch forwards")
	})

	t.Run("writestring_join_discard_exclusive", func(t *testing.T) {
		require.Contains(t, got, "GET /writestring-join-discard-ws")
		r := got["GET /writestring-join-discard-ws"]
		require.Equal(t, tokenOnly, r.Security, "a discarding WriteString branch must not fall back to Write after join")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("writestring_iface_alias_forwards", func(t *testing.T) {
		require.Contains(t, got, "GET /writestring-iface-alias")
		r := got["GET /writestring-iface-alias"]
		require.Equal(t, andKeyToken, r.Security, "io.WriteString through a Writer+StringWriter alias must keep forwarding WriteString")
	})

	t.Run("writestring_iface_alias_discard", func(t *testing.T) {
		require.Contains(t, got, "GET /writestring-iface-alias-discard")
		r := got["GET /writestring-iface-alias-discard"]
		require.Equal(t, tokenOnly, r.Security, "tracked discarding WriteString on a Writer+StringWriter alias must stay exclusive")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}
