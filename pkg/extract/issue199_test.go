package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 199: io.Copy must keep destination ReadFrom provenance through
// io.Writer aliases and helper parameters, and must not trust a source
// initializer after the variable may have been replaced through a pointer.
const issue199Src = `package main

import (
	"io"
	"net/http"
	"strings"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /alias-pipe", aliasPipe)
	mux.HandleFunc("GET /alias-mute", aliasMute)
	mux.HandleFunc("GET /alias-echo", aliasEcho)
	mux.HandleFunc("GET /helper-pipe", helperPipe)
	mux.HandleFunc("GET /helper-mute", helperMute)
	mux.HandleFunc("GET /ptr-pipe", ptrPipe)
	mux.HandleFunc("GET /ptr-mute", ptrMute)
	mux.HandleFunc("GET /paren-pipe", parenPipe)
	mux.HandleFunc("GET /comp-pipe", compPipe)
	mux.HandleFunc("GET /comp-mute", compMute)
	mux.HandleFunc("GET /alias-odd", aliasOdd)
	mux.HandleFunc("GET /alias-odd-mute", aliasOddMute)
	mux.HandleFunc("GET /dest-ptr-echo", destPtrEcho)
	mux.HandleFunc("GET /dest-ptr-mute", destPtrMute)
	mux.HandleFunc("GET /field-src-echo", fieldSrcEcho)
	http.ListenAndServe(":8080", mux)
}

func needKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func needToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type leafReader struct{}

func (leafReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'x'
	return 1, io.EOF
}

type pipeSink struct{ http.ResponseWriter }

func (s pipeSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s pipeSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s pipeSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasPipe(w http.ResponseWriter, r *http.Request) {
	needKey(pipeSink{w}, r)
	needToken(w, r)
}

type muteSink struct{ http.ResponseWriter }

func (s muteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s muteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s muteSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasMute(w http.ResponseWriter, r *http.Request) {
	needKey(muteSink{w}, r)
	needToken(w, r)
}

type echoSink struct{ http.ResponseWriter }

func (s echoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s echoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s echoSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasEcho(w http.ResponseWriter, r *http.Request) {
	needKey(echoSink{w}, r)
	needToken(w, r)
}

func relayCopy(dst io.Writer, src io.Reader) (int64, error) {
	return io.Copy(dst, src)
}

type helperPipeSink struct{ http.ResponseWriter }

func (s helperPipeSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s helperPipeSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s helperPipeSink) WriteHeader(int) {
	_, _ = relayCopy(s, leafReader{})
}

func helperPipe(w http.ResponseWriter, r *http.Request) {
	needKey(helperPipeSink{w}, r)
	needToken(w, r)
}

type helperMuteSink struct{ http.ResponseWriter }

func (s helperMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s helperMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s helperMuteSink) WriteHeader(int) {
	_, _ = relayCopy(s, leafReader{})
}

func helperMute(w http.ResponseWriter, r *http.Request) {
	needKey(helperMuteSink{w}, r)
	needToken(w, r)
}

type ptrPipeSink struct{ http.ResponseWriter }

func (s ptrPipeSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s ptrPipeSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s ptrPipeSink) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	ptr := &src
	*ptr = leafReader{}
	_, _ = io.Copy(s, src)
}

func ptrPipe(w http.ResponseWriter, r *http.Request) {
	needKey(ptrPipeSink{w}, r)
	needToken(w, r)
}

type ptrMuteSink struct{ http.ResponseWriter }

func (s ptrMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s ptrMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s ptrMuteSink) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	ptr := &src
	*ptr = leafReader{}
	_, _ = io.Copy(s, src)
}

func ptrMute(w http.ResponseWriter, r *http.Request) {
	needKey(ptrMuteSink{w}, r)
	needToken(w, r)
}

type parenPipeSink struct{ http.ResponseWriter }

func (s parenPipeSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s parenPipeSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s parenPipeSink) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	ptr := &(src)
	*ptr = leafReader{}
	_, _ = io.Copy(s, src)
}

func parenPipe(w http.ResponseWriter, r *http.Request) {
	needKey(parenPipeSink{w}, r)
	needToken(w, r)
}

type compPipeSink struct{ http.ResponseWriter }

func (s compPipeSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s compPipeSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s compPipeSink) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	hold := []*io.Reader{&src}
	*hold[0] = leafReader{}
	_, _ = io.Copy(s, src)
}

func compPipe(w http.ResponseWriter, r *http.Request) {
	needKey(compPipeSink{w}, r)
	needToken(w, r)
}

type compMuteSink struct{ http.ResponseWriter }

func (s compMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s compMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s compMuteSink) WriteHeader(int) {
	var src io.Reader = strings.NewReader("ok")
	hold := []*io.Reader{&src}
	*hold[0] = leafReader{}
	_, _ = io.Copy(s, src)
}

func compMute(w http.ResponseWriter, r *http.Request) {
	needKey(compMuteSink{w}, r)
	needToken(w, r)
}

type oddSink struct{ http.ResponseWriter }

func (s oddSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s oddSink) ReadFrom(r io.Reader) (int, error) {
	return 0, nil
}

func (s oddSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasOdd(w http.ResponseWriter, r *http.Request) {
	needKey(oddSink{w}, r)
	needToken(w, r)
}

type oddMuteSink struct{ http.ResponseWriter }

func (s oddMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s oddMuteSink) ReadFrom(r io.Reader) (int, error) {
	return 0, nil
}

func (s oddMuteSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasOddMute(w http.ResponseWriter, r *http.Request) {
	needKey(oddMuteSink{w}, r)
	needToken(w, r)
}

type destPtrEchoSink struct{ http.ResponseWriter }

func (s destPtrEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s destPtrEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destPtrEchoSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s.ResponseWriter
	_, _ = io.Copy(out, leafReader{})
}

func destPtrEcho(w http.ResponseWriter, r *http.Request) {
	needKey(destPtrEchoSink{w}, r)
	needToken(w, r)
}

type destPtrMuteSink struct{ http.ResponseWriter }

func (s destPtrMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s destPtrMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destPtrMuteSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s
	_, _ = io.Copy(out, leafReader{})
}

func destPtrMute(w http.ResponseWriter, r *http.Request) {
	needKey(destPtrMuteSink{w}, r)
	needToken(w, r)
}

type spotReader struct{ n int }

func (spotReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'x'
	return 1, io.EOF
}

type fieldSrcEchoSink struct{ http.ResponseWriter }

func (s fieldSrcEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s fieldSrcEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s fieldSrcEchoSink) WriteHeader(int) {
	src := spotReader{}
	src.n = 1
	_, _ = io.Copy(s, src)
}

func fieldSrcEcho(w http.ResponseWriter, r *http.Request) {
	needKey(fieldSrcEchoSink{w}, r)
	needToken(w, r)
}
`

func TestExtract_Issue199CopyReadFromAliasAndPointerSource(t *testing.T) {
	spec := extractStdlibSrc(t, issue199Src)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("alias_forwards_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-pipe")
		r := got["GET /alias-pipe"]
		require.Equal(t, andKeyToken, r.Security, "io.Copy through an io.Writer alias must keep forwarding ReadFrom")
	})

	t.Run("alias_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-mute")
		r := got["GET /alias-mute"]
		require.Equal(t, tokenOnly, r.Security, "io.Copy through an io.Writer alias that discards ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("alias_exclusive_discard_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-echo")
		r := got["GET /alias-echo"]
		require.Equal(t, tokenOnly, r.Security, "a discarding ReadFrom hidden by an io.Writer alias must not fall back to Write")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("helper_forwards_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /helper-pipe")
		r := got["GET /helper-pipe"]
		require.Equal(t, andKeyToken, r.Security, "io.Copy helper taking io.Writer must keep forwarding ReadFrom")
	})

	t.Run("helper_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /helper-mute")
		r := got["GET /helper-mute"]
		require.Equal(t, tokenOnly, r.Security, "io.Copy helper that discards ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("pointer_replace_source_uses_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-pipe")
		r := got["GET /ptr-pipe"]
		require.Equal(t, andKeyToken, r.Security, "io.Copy must not trust a source initializer after a pointer replacement")
	})

	t.Run("pointer_replace_source_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-mute")
		r := got["GET /ptr-mute"]
		require.Equal(t, tokenOnly, r.Security, "pointer-replaced source with discarding ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("paren_addr_replace_source_uses_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /paren-pipe")
		r := got["GET /paren-pipe"]
		require.Equal(t, andKeyToken, r.Security, "parenthesized address-of must still treat the source as replaced")
	})

	t.Run("composite_addr_replace_source_uses_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /comp-pipe")
		r := got["GET /comp-pipe"]
		require.Equal(t, andKeyToken, r.Security, "address stored in a composite literal must still treat the source as replaced")
	})

	t.Run("composite_addr_replace_source_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /comp-mute")
		r := got["GET /comp-mute"]
		require.Equal(t, tokenOnly, r.Security, "composite-literal pointer replacement with discarding ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("wrong_readfrom_signature_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-odd")
		r := got["GET /alias-odd"]
		require.Equal(t, andKeyToken, r.Security, "ReadFrom with the wrong signature must not hide a forwarding Write")
	})

	t.Run("wrong_readfrom_signature_discards_write", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-odd-mute")
		r := got["GET /alias-odd-mute"]
		require.Equal(t, tokenOnly, r.Security, "wrong-signature ReadFrom with a discarding Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("dest_ptr_replace_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-ptr-echo")
		r := got["GET /dest-ptr-echo"]
		require.Equal(t, andKeyToken, r.Security, "address-taken io.Writer dest may be replaced with a live writer")
	})

	t.Run("dest_ptr_replace_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-ptr-mute")
		r := got["GET /dest-ptr-mute"]
		require.Equal(t, tokenOnly, r.Security, "address-taken dest that still discards ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("concrete_source_field_write_keeps_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /field-src-echo")
		r := got["GET /field-src-echo"]
		require.Equal(t, tokenOnly, r.Security, "a field write on a concrete reader must not drop exclusive discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}

const issue199SigJoinAliasSrc = `package main

import (
	"io"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /err-rf", errRF)
	mux.HandleFunc("GET /err-rf-mute", errRFMute)
	mux.HandleFunc("GET /star-rf", starRF)
	mux.HandleFunc("GET /alias-rf", aliasRF)
	mux.HandleFunc("GET /variadic-rf", variadicRF)
	mux.HandleFunc("GET /join-rf-mix", joinRFMix)
	mux.HandleFunc("GET /join-rf-drop", joinRFDrop)
	mux.HandleFunc("GET /dest-alias-echo", destAliasEcho)
	mux.HandleFunc("GET /dest-alias-mute", destAliasMute)
	mux.HandleFunc("GET /dest-help-echo", destHelpEcho)
	mux.HandleFunc("GET /dest-help-mute", destHelpMute)
	http.ListenAndServe(":8080", mux)
}

func needKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func needToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type leafReader struct{}

func (leafReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'x'
	return 1, io.EOF
}

func pump(dst io.Writer, src io.Reader) (int64, error) {
	return io.Copy(dst, src)
}

type ownErr struct{}

func (ownErr) Error() string { return "e" }

type errRFSink struct{ http.ResponseWriter }

func (s errRFSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s errRFSink) ReadFrom(r io.Reader) (int64, *ownErr) {
	return 0, nil
}

func (s errRFSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func errRF(w http.ResponseWriter, r *http.Request) {
	needKey(errRFSink{w}, r)
	needToken(w, r)
}

type errRFMuteSink struct{ http.ResponseWriter }

func (s errRFMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s errRFMuteSink) ReadFrom(r io.Reader) (int64, *ownErr) {
	return 0, nil
}

func (s errRFMuteSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func errRFMute(w http.ResponseWriter, r *http.Request) {
	needKey(errRFMuteSink{w}, r)
	needToken(w, r)
}

type starRFSink struct{ http.ResponseWriter }

func (s starRFSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s starRFSink) ReadFrom(r *io.Reader) (int64, error) {
	return 0, nil
}

func (s starRFSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func starRF(w http.ResponseWriter, r *http.Request) {
	needKey(starRFSink{w}, r)
	needToken(w, r)
}

type readerAlias = io.Reader

type aliasRFSink struct{ http.ResponseWriter }

func (s aliasRFSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s aliasRFSink) ReadFrom(r readerAlias) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s aliasRFSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func aliasRF(w http.ResponseWriter, r *http.Request) {
	needKey(aliasRFSink{w}, r)
	needToken(w, r)
}

type variadicRFSink struct{ http.ResponseWriter }

func (s variadicRFSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s variadicRFSink) ReadFrom(r ...io.Reader) (int64, error) {
	return 0, nil
}

func (s variadicRFSink) WriteHeader(int) {
	var out io.Writer = s
	_, _ = io.Copy(out, leafReader{})
}

func variadicRF(w http.ResponseWriter, r *http.Request) {
	needKey(variadicRFSink{w}, r)
	needToken(w, r)
}

type joinDropSink struct{ http.ResponseWriter }

func (s joinDropSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s joinDropSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

type joinMixSink struct {
	http.ResponseWriter
	drop joinDropSink
}

func (s joinMixSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s joinMixSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	if n > 0 {
		wn, werr := s.ResponseWriter.Write(buf[:n])
		return int64(wn), werr
	}
	return 0, err
}

func (s joinMixSink) WriteHeader(code int) {
	var out io.Writer = s
	if code > 0 {
		out = s.drop
	}
	_, _ = io.Copy(out, leafReader{})
}

func joinRFMix(w http.ResponseWriter, r *http.Request) {
	needKey(joinMixSink{ResponseWriter: w, drop: joinDropSink{w}}, r)
	needToken(w, r)
}

type joinBothDropSink struct {
	http.ResponseWriter
	drop joinDropSink
}

func (s joinBothDropSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s joinBothDropSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s joinBothDropSink) WriteHeader(code int) {
	var out io.Writer = s
	if code > 0 {
		out = s.drop
	}
	_, _ = io.Copy(out, leafReader{})
}

func joinRFDrop(w http.ResponseWriter, r *http.Request) {
	needKey(joinBothDropSink{ResponseWriter: w, drop: joinDropSink{w}}, r)
	needToken(w, r)
}

type destAliasEchoSink struct{ http.ResponseWriter }

func (s destAliasEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s destAliasEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destAliasEchoSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s.ResponseWriter
	alias := out
	_, _ = io.Copy(alias, leafReader{})
}

func destAliasEcho(w http.ResponseWriter, r *http.Request) {
	needKey(destAliasEchoSink{w}, r)
	needToken(w, r)
}

type destAliasMuteSink struct{ http.ResponseWriter }

func (s destAliasMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s destAliasMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destAliasMuteSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s
	alias := out
	_, _ = io.Copy(alias, leafReader{})
}

func destAliasMute(w http.ResponseWriter, r *http.Request) {
	needKey(destAliasMuteSink{w}, r)
	needToken(w, r)
}

type destHelpEchoSink struct{ http.ResponseWriter }

func (s destHelpEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s destHelpEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destHelpEchoSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s.ResponseWriter
	_, _ = pump(out, leafReader{})
}

func destHelpEcho(w http.ResponseWriter, r *http.Request) {
	needKey(destHelpEchoSink{w}, r)
	needToken(w, r)
}

type destHelpMuteSink struct{ http.ResponseWriter }

func (s destHelpMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s destHelpMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s destHelpMuteSink) WriteHeader(int) {
	var out io.Writer = s
	ptr := &out
	*ptr = s
	_, _ = pump(out, leafReader{})
}

func destHelpMute(w http.ResponseWriter, r *http.Request) {
	needKey(destHelpMuteSink{w}, r)
	needToken(w, r)
}
`

func TestExtract_Issue199CopyReadFromSignatureJoinAndStaleAlias(t *testing.T) {
	spec := extractStdlibSrc(t, issue199SigJoinAliasSrc)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("concrete_error_result_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /err-rf")
		r := got["GET /err-rf"]
		require.Equal(t, andKeyToken, r.Security, "ReadFrom returning *ownErr must not implement io.ReaderFrom")
	})

	t.Run("concrete_error_result_discards_write", func(t *testing.T) {
		require.Contains(t, got, "GET /err-rf-mute")
		r := got["GET /err-rf-mute"]
		require.Equal(t, tokenOnly, r.Security, "non-ReaderFrom ReadFrom with discarding Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("pointer_reader_param_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /star-rf")
		r := got["GET /star-rf"]
		require.Equal(t, andKeyToken, r.Security, "ReadFrom(*io.Reader) must not implement io.ReaderFrom")
	})

	t.Run("reader_type_alias_still_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /alias-rf")
		r := got["GET /alias-rf"]
		require.Equal(t, andKeyToken, r.Security, "ReadFrom with a type alias of io.Reader must still implement io.ReaderFrom")
	})

	t.Run("variadic_readfrom_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /variadic-rf")
		r := got["GET /variadic-rf"]
		require.Equal(t, andKeyToken, r.Security, "variadic ReadFrom must not implement io.ReaderFrom")
	})

	t.Run("join_preserves_forwarding_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /join-rf-mix")
		r := got["GET /join-rf-mix"]
		require.Equal(t, andKeyToken, r.Security, "joined dest must keep a forwarding ReadFrom branch even when Write discards")
	})

	t.Run("join_both_discard_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /join-rf-drop")
		r := got["GET /join-rf-drop"]
		require.Equal(t, tokenOnly, r.Security, "joined dest with two discarding ReadFrom methods must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("stale_dest_alias_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-alias-echo")
		r := got["GET /dest-alias-echo"]
		require.Equal(t, andKeyToken, r.Security, "alias of an address-taken dest must not keep exclusive discarding ReadFrom")
	})

	t.Run("stale_dest_alias_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-alias-mute")
		r := got["GET /dest-alias-mute"]
		require.Equal(t, tokenOnly, r.Security, "alias of a discarding dest must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("stale_dest_helper_uses_write", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-help-echo")
		r := got["GET /dest-help-echo"]
		require.Equal(t, andKeyToken, r.Security, "helper param of an address-taken dest must not keep exclusive discarding ReadFrom")
	})

	t.Run("stale_dest_helper_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /dest-help-mute")
		r := got["GET /dest-help-mute"]
		require.Equal(t, tokenOnly, r.Security, "helper param of a discarding dest must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}

const issue199EarlyAliasLoopSrc = `package main

import (
	"io"
	"net/http"
	"strings"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /early-alias-echo", earlyAliasEcho)
	mux.HandleFunc("GET /early-alias-mute", earlyAliasMute)
	mux.HandleFunc("GET /loop-src-echo", loopSrcEcho)
	mux.HandleFunc("GET /loop-src-mute", loopSrcMute)
	mux.HandleFunc("GET /range-src-echo", rangeSrcEcho)
	mux.HandleFunc("GET /range-src-mute", rangeSrcMute)
	mux.HandleFunc("GET /after-src-echo", afterSrcEcho)
	mux.HandleFunc("GET /loop-plain-echo", loopPlainEcho)
	mux.HandleFunc("GET /inner-src-echo", innerSrcEcho)
	mux.HandleFunc("GET /inner-src-mute", innerSrcMute)
	http.ListenAndServe(":8080", mux)
}

func needKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func needToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type leafReader struct{}

func (leafReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = 'x'
	return 1, io.EOF
}

type earlyAliasEchoSink struct{ http.ResponseWriter }

func (s earlyAliasEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s earlyAliasEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s earlyAliasEchoSink) WriteHeader(int) {
	var out io.Writer = s
	alias := out
	ptr := &out
	*ptr = s.ResponseWriter
	_, _ = io.Copy(alias, leafReader{})
}

func earlyAliasEcho(w http.ResponseWriter, r *http.Request) {
	needKey(earlyAliasEchoSink{w}, r)
	needToken(w, r)
}

type earlyAliasMuteSink struct{ http.ResponseWriter }

func (s earlyAliasMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s earlyAliasMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s earlyAliasMuteSink) WriteHeader(int) {
	var out io.Writer = s
	alias := out
	ptr := &out
	*ptr = s
	_, _ = io.Copy(alias, leafReader{})
}

func earlyAliasMute(w http.ResponseWriter, r *http.Request) {
	needKey(earlyAliasMuteSink{w}, r)
	needToken(w, r)
}

type loopSrcEchoSink struct{ http.ResponseWriter }

func (s loopSrcEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s loopSrcEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s loopSrcEchoSink) WriteHeader(int) {
	var out io.Writer = s
	var src io.Reader = leafReader{}
	for i := 0; i < 2; i++ {
		_, _ = io.Copy(out, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func loopSrcEcho(w http.ResponseWriter, r *http.Request) {
	needKey(loopSrcEchoSink{w}, r)
	needToken(w, r)
}

type loopSrcMuteSink struct{ http.ResponseWriter }

func (s loopSrcMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s loopSrcMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s loopSrcMuteSink) WriteHeader(int) {
	var out io.Writer = s
	var src io.Reader = leafReader{}
	for i := 0; i < 2; i++ {
		_, _ = io.Copy(out, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func loopSrcMute(w http.ResponseWriter, r *http.Request) {
	needKey(loopSrcMuteSink{w}, r)
	needToken(w, r)
}

type rangeSrcEchoSink struct{ http.ResponseWriter }

func (s rangeSrcEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s rangeSrcEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s rangeSrcEchoSink) WriteHeader(int) {
	var out io.Writer = s
	var src io.Reader = leafReader{}
	for range [2]struct{}{} {
		_, _ = io.Copy(out, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func rangeSrcEcho(w http.ResponseWriter, r *http.Request) {
	needKey(rangeSrcEchoSink{w}, r)
	needToken(w, r)
}

type rangeSrcMuteSink struct{ http.ResponseWriter }

func (s rangeSrcMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s rangeSrcMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s rangeSrcMuteSink) WriteHeader(int) {
	var out io.Writer = s
	var src io.Reader = leafReader{}
	for range [2]struct{}{} {
		_, _ = io.Copy(out, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func rangeSrcMute(w http.ResponseWriter, r *http.Request) {
	needKey(rangeSrcMuteSink{w}, r)
	needToken(w, r)
}

type afterSrcEchoSink struct{ http.ResponseWriter }

func (s afterSrcEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s afterSrcEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s afterSrcEchoSink) WriteHeader(int) {
	var src io.Reader = leafReader{}
	_, _ = io.Copy(s, src)
	ptr := &src
	*ptr = strings.NewReader("ok")
}

func afterSrcEcho(w http.ResponseWriter, r *http.Request) {
	needKey(afterSrcEchoSink{w}, r)
	needToken(w, r)
}

type loopPlainEchoSink struct{ http.ResponseWriter }

func (s loopPlainEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s loopPlainEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s loopPlainEchoSink) WriteHeader(int) {
	var src io.Reader = leafReader{}
	for i := 0; i < 2; i++ {
		_, _ = io.Copy(s, src)
	}
}

func loopPlainEcho(w http.ResponseWriter, r *http.Request) {
	needKey(loopPlainEchoSink{w}, r)
	needToken(w, r)
}

type innerSrcEchoSink struct{ http.ResponseWriter }

func (s innerSrcEchoSink) Write(b []byte) (int, error) {
	return s.ResponseWriter.Write(b)
}

func (s innerSrcEchoSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s innerSrcEchoSink) WriteHeader(int) {
	for i := 0; i < 2; i++ {
		var src io.Reader = leafReader{}
		_, _ = io.Copy(s, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func innerSrcEcho(w http.ResponseWriter, r *http.Request) {
	needKey(innerSrcEchoSink{w}, r)
	needToken(w, r)
}

type innerSrcMuteSink struct{ http.ResponseWriter }

func (s innerSrcMuteSink) Write(b []byte) (int, error) {
	return len(b), nil
}

func (s innerSrcMuteSink) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 8)
	n, err := r.Read(buf)
	return int64(n), err
}

func (s innerSrcMuteSink) WriteHeader(int) {
	for i := 0; i < 2; i++ {
		var src io.Reader = leafReader{}
		_, _ = io.Copy(s, src)
		ptr := &src
		*ptr = strings.NewReader("ok")
	}
}

func innerSrcMute(w http.ResponseWriter, r *http.Request) {
	needKey(innerSrcMuteSink{w}, r)
	needToken(w, r)
}
`

func TestExtract_Issue199EarlyAliasAndLoopSource(t *testing.T) {
	spec := extractStdlibSrc(t, issue199EarlyAliasLoopSrc)
	got := indexRoutes(spec)

	andKeyToken := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	tokenOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("early_dest_alias_keeps_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /early-alias-echo")
		r := got["GET /early-alias-echo"]
		require.Equal(t, tokenOnly, r.Security, "alias copied before dest replacement must keep exclusive discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("early_dest_alias_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /early-alias-mute")
		r := got["GET /early-alias-mute"]
		require.Equal(t, tokenOnly, r.Security, "early dest alias that discards ReadFrom and Write must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_source_replace_uses_writeto", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-src-echo")
		r := got["GET /loop-src-echo"]
		require.Equal(t, andKeyToken, r.Security, "source replacement on a for-loop backedge must not keep exclusive discarding ReadFrom")
	})

	t.Run("loop_source_replace_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-src-mute")
		r := got["GET /loop-src-mute"]
		require.Equal(t, tokenOnly, r.Security, "loop-replaced source with discarding dest must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("range_source_replace_uses_writeto", func(t *testing.T) {
		require.Contains(t, got, "GET /range-src-echo")
		r := got["GET /range-src-echo"]
		require.Equal(t, andKeyToken, r.Security, "source replacement on a range-loop backedge must not keep exclusive discarding ReadFrom")
	})

	t.Run("range_source_replace_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /range-src-mute")
		r := got["GET /range-src-mute"]
		require.Equal(t, tokenOnly, r.Security, "range-replaced source with discarding dest must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("straight_line_addr_after_copy_keeps_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /after-src-echo")
		r := got["GET /after-src-echo"]
		require.Equal(t, tokenOnly, r.Security, "address-taking after io.Copy in straight-line code must keep exclusive discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_without_replace_keeps_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-plain-echo")
		r := got["GET /loop-plain-echo"]
		require.Equal(t, tokenOnly, r.Security, "a loop that does not replace the source must keep exclusive discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_inner_init_keeps_readfrom", func(t *testing.T) {
		require.Contains(t, got, "GET /inner-src-echo")
		r := got["GET /inner-src-echo"]
		require.Equal(t, tokenOnly, r.Security, "a source initialized inside the loop body must keep exclusive discarding ReadFrom")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_inner_init_discards_all", func(t *testing.T) {
		require.Contains(t, got, "GET /inner-src-mute")
		r := got["GET /inner-src-mute"]
		require.Equal(t, tokenOnly, r.Security, "in-loop source init with discarding dest must not AND apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}
