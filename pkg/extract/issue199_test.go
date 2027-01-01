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
