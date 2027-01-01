package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const issue198ReviewSrc = `package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type Box struct{ dst io.Writer }

func NewBox(w io.Writer) *Box { return &Box{dst: w} }

func NewSinkBox() *Box { return &Box{dst: bytes.NewBuffer(nil)} }

func NewSinkNamedW(out io.Writer) *Box {
	w := bytes.NewBuffer(nil)
	_ = out
	return &Box{dst: w}
}

func NewThenDrop(w io.Writer) *Box {
	x := &Box{dst: w}
	x.dst = bytes.NewBuffer(nil)
	return x
}

func NewReassignW(w io.Writer) *Box {
	w = bytes.NewBuffer(nil)
	return &Box{dst: w}
}

func NewCondDrop(w io.Writer, drop bool) *Box {
	if drop {
		w = bytes.NewBuffer(nil)
	}
	return &Box{dst: w}
}

func NewSwitchDrop(w io.Writer, n int) *Box {
	switch n {
	case 1:
		w = bytes.NewBuffer(nil)
	}
	return &Box{dst: w}
}

func NewSwitchDefaultDrop(w io.Writer, n int) *Box {
	switch n {
	case 1:
		w = bytes.NewBuffer(nil)
	default:
		w = bytes.NewBuffer(nil)
	}
	return &Box{dst: w}
}

func NewSelectDrop(w io.Writer, ch <-chan int) *Box {
	select {
	case <-ch:
		w = bytes.NewBuffer(nil)
	}
	return &Box{dst: w}
}

func NewFallthrough(w io.Writer, n int) *Box {
	tmp := io.Discard
	switch n {
	case 1:
		tmp = w
		w = io.Discard
		fallthrough
	default:
		w = tmp
	}
	return &Box{dst: w}
}

func NewLoopDrop(w io.Writer) *Box {
	for i := 0; i < 0; i++ {
		w = bytes.NewBuffer(nil)
	}
	return &Box{dst: w}
}

func (x *Box) Put() {
	var s string
	_, _ = x.dst.Write([]byte(s))
}

func (x *Box) DropIf(flag string) {
	if flag == "1" {
		x.dst = bytes.NewBuffer(nil)
		return
	}
	_, _ = x.dst.Write([]byte("ok"))
}

func (x *Box) Print() { _, _ = fmt.Fprintf(x.dst, "hello") }

func (x *Box) WriteStr() { _, _ = io.WriteString(x.dst, "hello") }

func (x *Box) CopyFrom(r io.Reader) { _, _ = io.Copy(x.dst, r) }

type Head struct{ dst http.ResponseWriter }

func NewHead(w http.ResponseWriter) *Head { return &Head{dst: w} }

func (x *Head) WriteCSV() {
	x.dst.Header().Set("Content-Type", "text/csv")
	_, _ = x.dst.Write([]byte("a,b"))
}

type Prefetch struct{ src io.Reader }

func NewPrefetch(r io.Reader) *Prefetch {
	b, _ := io.ReadAll(r)
	return &Prefetch{src: bytes.NewReader(b)}
}

func (x *Prefetch) Drain() { _, _ = io.ReadAll(x.src) }

type Slot struct{ src, other io.Reader }

func (s *Slot) Drain() { _, _ = io.ReadAll(s.src) }

type ScanR struct{ src io.Reader }

func NewScanR(r io.Reader) *ScanR { return &ScanR{src: r} }

func (x *ScanR) Drain() {
	s := bufio.NewScanner(x.src)
	for s.Scan() {
		_ = s.Text()
	}
}

type SwapW struct{ w io.Writer }

func NewSwapW(w io.Writer) *SwapW { return &SwapW{w: w} }

func NewSwapSink() *SwapW { return &SwapW{w: bytes.NewBuffer(nil)} }

func (x *SwapW) Put() { _, _ = x.w.Write([]byte("x")) }

var NewWriter = func(w io.Writer) io.Writer { return bytes.NewBuffer(nil) }

var Fprintf = func(w io.Writer, format string, a ...any) (int, error) { return 0, nil }

var WriteString = func(w io.Writer, s string) (int, error) { return 0, nil }

var Copy = func(dst io.Writer, src io.Reader) (int64, error) { return 0, nil }

func put(w http.ResponseWriter, r *http.Request) {
	NewBox(w).Put()
}

func fprintf(w http.ResponseWriter, r *http.Request) {
	NewBox(w).Print()
}

func writeString(w http.ResponseWriter, r *http.Request) {
	NewBox(w).WriteStr()
}

func copyW(w http.ResponseWriter, r *http.Request) {
	NewBox(w).CopyFrom(strings.NewReader("hi"))
}

func csv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	NewHead(w).WriteCSV()
}

func prefetch(w http.ResponseWriter, r *http.Request) {
	NewPrefetch(r.Body).Drain()
}

func slotBoth(w http.ResponseWriter, r *http.Request) {
	(&Slot{other: r.Body}).Drain()
	(&Slot{src: r.Body}).Drain()
}

func slotOther(w http.ResponseWriter, r *http.Request) {
	(&Slot{other: r.Body}).Drain()
}

func scan(w http.ResponseWriter, r *http.Request) {
	NewScanR(r.Body).Drain()
}

func localW(w http.ResponseWriter, r *http.Request) {
	NewSinkNamedW(w).Put()
}

func fakeBufio(w http.ResponseWriter, r *http.Request) {
	x := NewWriter(w)
	_, _ = x.Write([]byte("no"))
}

func swap(w http.ResponseWriter, r *http.Request) {
	a := NewSwapW(w)
	b := NewSwapSink()
	a, b = b, a
	b.Put()
}

func leak(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	if r.Header.Get("X") == "1" {
		wr = NewBox(w)
		return
	}
	wr.Put()
}

func retarget(w http.ResponseWriter, r *http.Request) {
	x := NewBox(w)
	x.dst = bytes.NewBuffer(nil)
	x.Put()
}

func ctorDrop(w http.ResponseWriter, r *http.Request) {
	NewThenDrop(w).Put()
}

func reassignW(w http.ResponseWriter, r *http.Request) {
	NewReassignW(w).Put()
}

func fakeFprintf(w http.ResponseWriter, r *http.Request) {
	x := NewBox(w)
	_, _ = Fprintf(x.dst, "hello")
}

func fakeWriteString(w http.ResponseWriter, r *http.Request) {
	x := NewBox(w)
	_, _ = WriteString(x.dst, "hello")
}

func fakeCopy(w http.ResponseWriter, r *http.Request) {
	x := NewBox(w)
	_, _ = Copy(x.dst, strings.NewReader("hi"))
}

func breakWrap(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	for r.Header.Get("X") != "" {
		if r.Header.Get("Y") == "1" {
			wr = NewBox(w)
			break
		}
		return
	}
	wr.Put()
}

func continueWrap(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	for range r.Header.Values("X") {
		if r.Header.Get("Y") == "1" {
			wr = NewBox(w)
			continue
		}
		return
	}
	wr.Put()
}

func infContinueBreak(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	for {
		if r.Header.Get("Y") == "1" {
			wr = NewBox(w)
			continue
		}
		wr = NewSinkBox()
		break
	}
	wr.Put()
}

func continuePostDrop(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	i := 0
	for ; i < 1; wr = NewBox(io.Discard) {
		wr = NewBox(w)
		i++
		continue
	}
	wr.Put()
}

func continuePostKeep(w http.ResponseWriter, r *http.Request) {
	wr := NewSinkBox()
	i := 0
	for ; i < 1; i++ {
		wr = NewBox(w)
		continue
	}
	wr.Put()
}

func condCtor(w http.ResponseWriter, r *http.Request) {
	NewCondDrop(w, r.Header.Get("X") == "1").Put()
}

func switchCtor(w http.ResponseWriter, r *http.Request) {
	NewSwitchDrop(w, len(r.Header["X"])).Put()
}

func switchDefaultCtor(w http.ResponseWriter, r *http.Request) {
	NewSwitchDefaultDrop(w, len(r.Header["X"])).Put()
}

func selectCtor(w http.ResponseWriter, r *http.Request) {
	ch := make(chan int, 1)
	ch <- 0
	NewSelectDrop(w, ch).Put()
}

func fallthroughCtor(w http.ResponseWriter, r *http.Request) {
	NewFallthrough(w, len(r.Header["X"])).Put()
}

func loopCtor(w http.ResponseWriter, r *http.Request) {
	NewLoopDrop(w).Put()
}

func fieldCont(w http.ResponseWriter, r *http.Request) {
	NewBox(w).DropIf(r.Header.Get("X"))
}

func bufioReset(w http.ResponseWriter, r *http.Request) {
	b := bufio.NewWriter(w)
	b.Reset(io.Discard)
	_, _ = b.WriteString("x")
}

func bufioReaderReset(w http.ResponseWriter, r *http.Request) {
	b := bufio.NewReader(r.Body)
	b.Reset(bytes.NewBuffer(nil))
	_, _ = io.ReadAll(b)
}

func bufioResetBack(w http.ResponseWriter, r *http.Request) {
	b := bufio.NewWriter(w)
	b.Reset(io.Discard)
	b.Reset(w)
	_, _ = b.WriteString("x")
}

func bufioReaderResetBack(w http.ResponseWriter, r *http.Request) {
	b := bufio.NewReader(r.Body)
	b.Reset(bytes.NewBuffer(nil))
	b.Reset(r.Body)
	_, _ = io.ReadAll(b)
}

func main() {
	http.HandleFunc("GET /put", put)
	http.HandleFunc("GET /fprintf", fprintf)
	http.HandleFunc("GET /writestring", writeString)
	http.HandleFunc("GET /copy", copyW)
	http.HandleFunc("GET /csv", csv)
	http.HandleFunc("POST /prefetch", prefetch)
	http.HandleFunc("POST /slot-both", slotBoth)
	http.HandleFunc("POST /slot-other", slotOther)
	http.HandleFunc("POST /scan", scan)
	http.HandleFunc("GET /local-w", localW)
	http.HandleFunc("GET /fake-bufio", fakeBufio)
	http.HandleFunc("GET /swap", swap)
	http.HandleFunc("GET /leak", leak)
	http.HandleFunc("GET /retarget", retarget)
	http.HandleFunc("GET /ctor-drop", ctorDrop)
	http.HandleFunc("GET /reassign-w", reassignW)
	http.HandleFunc("GET /fake-fprintf", fakeFprintf)
	http.HandleFunc("GET /fake-writestring", fakeWriteString)
	http.HandleFunc("GET /fake-copy", fakeCopy)
	http.HandleFunc("GET /break-wrap", breakWrap)
	http.HandleFunc("GET /continue-wrap", continueWrap)
	http.HandleFunc("GET /inf-continue-break", infContinueBreak)
	http.HandleFunc("GET /continue-post-drop", continuePostDrop)
	http.HandleFunc("GET /continue-post-keep", continuePostKeep)
	http.HandleFunc("GET /cond-ctor", condCtor)
	http.HandleFunc("GET /switch-ctor", switchCtor)
	http.HandleFunc("GET /switch-default-ctor", switchDefaultCtor)
	http.HandleFunc("GET /select-ctor", selectCtor)
	http.HandleFunc("GET /fallthrough-ctor", fallthroughCtor)
	http.HandleFunc("GET /loop-ctor", loopCtor)
	http.HandleFunc("GET /field-cont", fieldCont)
	http.HandleFunc("GET /bufio-reset", bufioReset)
	http.HandleFunc("POST /bufio-reader-reset", bufioReaderReset)
	http.HandleFunc("GET /bufio-reset-back", bufioResetBack)
	http.HandleFunc("POST /bufio-reader-reset-back", bufioReaderResetBack)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue198ReviewFixes(t *testing.T) {
	spec := extractStdlibSrc(t, issue198ReviewSrc)
	got := indexRoutes(spec)

	assertPlainOK := func(t *testing.T, route extract.Route, name string) {
		t.Helper()
		require.True(t, hasStatus(route, http.StatusOK), "%s: missing 200", name)
		resp := responseByStatus(route, http.StatusOK)
		require.NotNil(t, resp, "%s: 200 response", name)
		require.NotNil(t, resp.Body, "%s: 200 body", name)
		require.Equal(t, "text/plain", resp.Body.ContentType, "%s: 200 content type", name)
	}

	assertNoPlainOK := func(t *testing.T, route extract.Route, name string) {
		t.Helper()
		if !hasStatus(route, http.StatusOK) {
			return
		}
		resp := responseByStatus(route, http.StatusOK)
		if resp != nil && resp.Body != nil {
			require.NotEqual(t, "text/plain", resp.Body.ContentType, "%s: must not record text/plain", name)
		}
	}

	assertPlainOK(t, got["GET /put"], "wrap field Write([]byte(s)) default body")
	assertPlainOK(t, got["GET /fprintf"], "fmt.Fprintf to wrap field")
	assertPlainOK(t, got["GET /writestring"], "io.WriteString to wrap field")
	assertPlainOK(t, got["GET /copy"], "io.Copy to wrap field")
	assertPlainOK(t, got["GET /swap"], "parallel assignment a, b = b, a")
	assertPlainOK(t, got["GET /break-wrap"], "break-exit wrap assignment documents the body")
	assertPlainOK(t, got["GET /continue-wrap"], "continue wrap assignment documents the body")
	assertPlainOK(t, got["GET /continue-post-keep"], "for-post that does not replace the writer keeps continue wrap")
	assertPlainOK(t, got["GET /cond-ctor"], "constructor if-drop keeps the skip-path writer")
	assertPlainOK(t, got["GET /switch-ctor"], "constructor switch drop keeps the unmatched-path writer")
	assertPlainOK(t, got["GET /fallthrough-ctor"], "constructor fallthrough restores writer from tmp")
	assertPlainOK(t, got["GET /loop-ctor"], "constructor loop drop keeps the live writer")
	assertPlainOK(t, got["GET /field-cont"], "returned field retarget must not clear the continuing path")
	assertPlainOK(t, got["GET /bufio-reset-back"], "bufio Writer.Reset back to the live writer")

	csv := got["GET /csv"]
	require.True(t, hasStatus(csv, http.StatusOK), "csv: missing 200")
	resp := responseByStatus(csv, http.StatusOK)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	require.Equal(t, "text/csv", resp.Body.ContentType, "explicit Header().Set on wrap field replaces inherited text/plain")
	require.Equal(t, "text/csv", contentTypeHeaderDesc(resp))

	prefetch := got["POST /prefetch"]
	require.NotNil(t, prefetch.RequestBody)
	require.True(t, hasBodyContentType(prefetch.RequestBody, "text/plain"),
		"prefetch ReadAll + bytes.NewReader must still document the request body")

	both := got["POST /slot-both"]
	require.NotNil(t, both.RequestBody)
	require.True(t, hasBodyContentType(both.RequestBody, "text/plain"),
		"visit key must distinguish wrappers whose src field holds the body")

	require.Contains(t, got, "POST /slot-other")
	other := got["POST /slot-other"]
	if other.RequestBody != nil {
		require.False(t, hasBodyContentType(other.RequestBody, "text/plain"),
			"Drain of a wrapper whose other field holds the body must not document text")
	}

	scan := got["POST /scan"]
	require.NotNil(t, scan.RequestBody)
	require.True(t, hasBodyContentType(scan.RequestBody, "text/plain"),
		"bufio.Scanner over a wrapped body field must document the request body")

	for _, key := range []string{
		"GET /local-w",
		"GET /fake-bufio",
		"GET /leak",
		"GET /retarget",
		"GET /ctor-drop",
		"GET /reassign-w",
		"GET /fake-fprintf",
		"GET /fake-writestring",
		"GET /fake-copy",
		"GET /bufio-reset",
		"GET /switch-default-ctor",
		"GET /select-ctor",
		"GET /inf-continue-break",
		"GET /continue-post-drop",
	} {
		require.Contains(t, got, key)
	}
	assertNoPlainOK(t, got["GET /local-w"], "constructor-local buffer named w")
	assertNoPlainOK(t, got["GET /fake-bufio"], "unresolved NewWriter is not bufio")
	assertNoPlainOK(t, got["GET /leak"], "returned-arm wrap must not leak to continuation")
	assertNoPlainOK(t, got["GET /retarget"], "reassigned wrap field")
	assertNoPlainOK(t, got["GET /ctor-drop"], "constructor field reassignment")
	assertNoPlainOK(t, got["GET /reassign-w"], "constructor param named w reassigned to a buffer")
	assertNoPlainOK(t, got["GET /fake-fprintf"], "function variable Fprintf to a wrap field")
	assertNoPlainOK(t, got["GET /fake-writestring"], "function variable WriteString to a wrap field")
	assertNoPlainOK(t, got["GET /fake-copy"], "function variable Copy to a wrap field")
	assertNoPlainOK(t, got["GET /bufio-reset"], "bufio Writer.Reset to Discard")
	assertNoPlainOK(t, got["GET /switch-default-ctor"], "constructor switch with default drop has no live path")
	assertNoPlainOK(t, got["GET /select-ctor"], "constructor select clause drop has no live path")
	assertNoPlainOK(t, got["GET /inf-continue-break"], "condition-less for continue wrap must not become the break-exit writer")
	assertNoPlainOK(t, got["GET /continue-post-drop"], "for-post that replaces the writer drops continue wrap")

	require.Contains(t, got, "POST /bufio-reader-reset")
	resetR := got["POST /bufio-reader-reset"]
	if resetR.RequestBody != nil {
		require.False(t, hasBodyContentType(resetR.RequestBody, "text/plain"),
			"bufio Reader.Reset away from r.Body must not document text")
	}

	require.Contains(t, got, "POST /bufio-reader-reset-back")
	resetBack := got["POST /bufio-reader-reset-back"]
	require.NotNil(t, resetBack.RequestBody)
	require.True(t, hasBodyContentType(resetBack.RequestBody, "text/plain"),
		"bufio Reader.Reset back to r.Body must document the request body")
}

func TestExtract_Issue198NestedCtorOtherPackage(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"wrap/wrap.go": `package wrap

import "io"

type Writer struct{ dst io.Writer }

func New(w io.Writer) *Writer { return inner(w) }

func inner(w io.Writer) *Writer { return &Writer{dst: w} }

func (x *Writer) Write(p []byte) (int, error) {
	return x.dst.Write(p)
}
`,
		"main.go": `package main

import (
	"net/http"

	"example.com/app/wrap"
)

func contents(w http.ResponseWriter, r *http.Request) {
	_, _ = wrap.New(w).Write([]byte("ok"))
}

func main() {
	http.HandleFunc("GET /nested", contents)
	http.ListenAndServe(":8080", nil)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	route := got["GET /nested"]
	require.True(t, hasStatus(route, http.StatusOK), "nested wrap.New(w) must record 200")
	resp := responseByStatus(route, http.StatusOK)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	require.Equal(t, "text/plain", resp.Body.ContentType)
}
