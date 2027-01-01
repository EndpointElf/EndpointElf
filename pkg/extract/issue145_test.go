package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

// Issue 145: handlers that take a custom context struct wrapping
// *http.Request and http.ResponseWriter must be analyzed like net/http.
const issue145Src = `package main

import (
	"encoding/json"
	"io"
	"net/http"
)

type Widget struct {
	Name string
}

type Ctx struct {
	Req  *http.Request
	Resp http.ResponseWriter
}

func (c *Ctx) Query(k string) string { return c.Req.URL.Query().Get(k) }
func (c *Ctx) Bind(v any) error {
	b, err := io.ReadAll(c.Req.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func wrap(h func(*Ctx) Widget) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := h(&Ctx{Req: r, Resp: w})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
}

func create(c *Ctx) Widget {
	var v Widget
	c.Bind(&v)
	q := c.Query("filter")
	h := c.Req.Header.Get("X-Filter")
	_ = q
	_ = h
	return v
}

type AppContext struct {
	Req  *http.Request
	Resp http.ResponseWriter
}

func (c *AppContext) Query(k string) string { return c.Req.URL.Query().Get(k) }
func (c *AppContext) Bind(v any) error {
	b, err := io.ReadAll(c.Req.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func (c *AppContext) JSON(code int, v any) {
	c.Resp.Header().Set("Content-Type", "application/json")
	c.Resp.WriteHeader(code)
	json.NewEncoder(c.Resp).Encode(v)
}

func adapt(h func(*AppContext) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = h(&AppContext{Req: r, Resp: w})
	})
}

func save(c *AppContext) error {
	var v Widget
	c.Bind(&v)
	_ = c.Query("q")
	_ = c.Req.Header.Get("X-App")
	c.JSON(http.StatusCreated, v)
	return nil
}

type EmbedReq struct {
	*http.Request
	W http.ResponseWriter
}

func embedReq(c *EmbedReq) error {
	var v Widget
	b, _ := io.ReadAll(c.Body)
	_ = json.Unmarshal(b, &v)
	_ = c.URL.Query().Get("embed")
	_ = c.Header.Get("X-Embed")
	c.W.Header().Set("Content-Type", "application/json")
	c.W.WriteHeader(http.StatusAccepted)
	return json.NewEncoder(c.W).Encode(v)
}

func wrapEmbedReq(h func(*EmbedReq) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = h(&EmbedReq{Request: r, W: w})
	}
}

type EmbedWriter struct {
	http.ResponseWriter
	R *http.Request
}

func embedWriter(c *EmbedWriter) error {
	var v Widget
	b, _ := io.ReadAll(c.R.Body)
	_ = json.Unmarshal(b, &v)
	_ = c.R.URL.Query().Get("ew")
	_ = c.R.Header.Get("X-EW")
	c.Header().Set("Content-Type", "application/json")
	c.WriteHeader(http.StatusNoContent)
	return json.NewEncoder(c).Encode(v)
}

func wrapEmbedWriter(h func(*EmbedWriter) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = h(&EmbedWriter{ResponseWriter: w, R: r})
	}
}

type AccessCtx struct {
	req  *http.Request
	resp http.ResponseWriter
}

func (c *AccessCtx) Request() *http.Request          { return c.req }
func (c *AccessCtx) Writer() http.ResponseWriter     { return c.resp }

func accessH(c *AccessCtx) error {
	var v Widget
	b, _ := io.ReadAll(c.Request().Body)
	_ = json.Unmarshal(b, &v)
	_ = c.Request().URL.Query().Get("access")
	_ = c.Request().Header.Get("X-Access")
	c.Writer().Header().Set("Content-Type", "application/json")
	c.Writer().WriteHeader(http.StatusOK)
	return json.NewEncoder(c.Writer()).Encode(v)
}

func wrapAccess(h func(*AccessCtx) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = h(&AccessCtx{req: r, resp: w})
	}
}

type NotCtx struct {
	Name string
}

func (c *NotCtx) Query(k string) string { return k }

func notH(c *NotCtx) Widget {
	_ = c.Query("nope")
	return Widget{Name: c.Name}
}

func wrapNot(h func(*NotCtx) Widget) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := h(&NotCtx{})
		json.NewEncoder(w).Encode(v)
	}
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /widgets", wrap(create))
	m.Handle("POST /app", adapt(save))
	m.HandleFunc("POST /embed", wrapEmbedReq(embedReq))
	m.HandleFunc("POST /embedw", wrapEmbedWriter(embedWriter))
	m.HandleFunc("POST /access", wrapAccess(accessH))
	m.HandleFunc("POST /not", wrapNot(notH))
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue145CustomContext(t *testing.T) {
	spec := extractStdlibSrc(t, issue145Src)
	got := indexRoutes(spec)

	widgets := got["POST /widgets"]
	require.NotNil(t, widgets.RequestBody, "POST /widgets must have a request body")
	require.Equal(t, "application/json", widgets.RequestBody.ContentType)
	require.Equal(t, "Widget", schemaRef(widgets.RequestBody))
	require.True(t, hasParam(widgets, extract.InQuery, "filter"))
	require.True(t, hasParam(widgets, extract.InHeader, "X-Filter"))
	ok := responseByStatus(widgets, http.StatusOK)
	require.NotNil(t, ok, "POST /widgets Widget response")
	require.NotNil(t, ok.Body)
	require.Equal(t, "Widget", schemaRef(ok.Body))

	app := got["POST /app"]
	require.NotNil(t, app.RequestBody, "POST /app must have a request body")
	require.Equal(t, "application/json", app.RequestBody.ContentType)
	require.Equal(t, "Widget", schemaRef(app.RequestBody))
	require.True(t, hasParam(app, extract.InQuery, "q"))
	require.True(t, hasParam(app, extract.InHeader, "X-App"))
	created := responseByStatus(app, http.StatusCreated)
	require.NotNil(t, created, "AppContext.JSON should emit 201")
	require.NotNil(t, created.Body)
	require.Equal(t, "Widget", schemaRef(created.Body))

	embed := got["POST /embed"]
	require.NotNil(t, embed.RequestBody, "embedded *http.Request body")
	require.Equal(t, "Widget", schemaRef(embed.RequestBody))
	require.True(t, hasParam(embed, extract.InQuery, "embed"))
	require.True(t, hasParam(embed, extract.InHeader, "X-Embed"))
	require.True(t, hasStatus(embed, http.StatusAccepted))

	embedw := got["POST /embedw"]
	require.NotNil(t, embedw.RequestBody, "named request field with embedded writer")
	require.Equal(t, "Widget", schemaRef(embedw.RequestBody))
	require.True(t, hasParam(embedw, extract.InQuery, "ew"))
	require.True(t, hasParam(embedw, extract.InHeader, "X-EW"))
	require.True(t, hasStatus(embedw, http.StatusNoContent))

	access := got["POST /access"]
	require.NotNil(t, access.RequestBody, "accessor methods should expose the request body")
	require.Equal(t, "Widget", schemaRef(access.RequestBody))
	require.True(t, hasParam(access, extract.InQuery, "access"))
	require.True(t, hasParam(access, extract.InHeader, "X-Access"))
	accessOK := responseByStatus(access, http.StatusOK)
	require.NotNil(t, accessOK)
	require.NotNil(t, accessOK.Body)
	require.Equal(t, "Widget", schemaRef(accessOK.Body))

	not := got["POST /not"]
	require.False(t, hasParam(not, extract.InQuery, "nope"),
		"unrelated structs must not be treated as HTTP contexts")
	require.Nil(t, not.RequestBody, "NotCtx must not invent a request body")
}

// Context helper methods that read headers must document the bound header
// name, the same way Query helpers document query parameters.
const issue145HeaderHelperSrc = `package main

import "net/http"

type Ctx struct {
	Req  *http.Request
	Resp http.ResponseWriter
}

func (c *Ctx) Header(k string) string { return c.Req.Header.Get(k) }
func (c *Ctx) Query(k string) string  { return c.Req.URL.Query().Get(k) }

func wrap(h func(*Ctx)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(&Ctx{Req: r, Resp: w})
	}
}

func handler(c *Ctx) {
	_ = c.Header("X-Custom")
	_ = c.Query("filter")
}

func main() {
	http.HandleFunc("GET /x", wrap(handler))
}
`

func TestExtract_Issue145ContextHeaderHelper(t *testing.T) {
	spec := extractStdlibSrc(t, issue145HeaderHelperSrc)
	got := indexRoutes(spec)

	rt := got["GET /x"]
	require.True(t, hasParam(rt, extract.InHeader, "X-Custom"),
		"c.Header(\"X-Custom\") must document the header parameter")
	require.True(t, hasParam(rt, extract.InQuery, "filter"),
		"c.Query(\"filter\") must still document the query parameter")
}

// Adapter that writes http.Error on the handler's error, plus Decode helpers
// on both an adapted handler and a locally constructed context.
const issue145AdapterSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Input struct{ Name string }
type Result struct{ ID int }

type AppContext struct {
	Req  *http.Request
	Resp http.ResponseWriter
}

func (c *AppContext) Decode(v any) error { return json.NewDecoder(c.Req.Body).Decode(v) }
func (c *AppContext) Done()              { c.Resp.WriteHeader(http.StatusNoContent) }

func adapt(h func(*AppContext) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(&AppContext{Req: r, Resp: w}); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
}

func direct(c *AppContext) error {
	var in Input
	if err := json.NewDecoder(c.Req.Body).Decode(&in); err != nil {
		http.Error(c.Resp, "bad", http.StatusBadRequest)
		return err
	}
	c.Resp.Header().Set("Content-Type", "application/json")
	c.Resp.WriteHeader(http.StatusCreated)
	return json.NewEncoder(c.Resp).Encode(Result{})
}

func helper(c *AppContext) error {
	var in Input
	_ = c.Decode(&in)
	c.Done()
	return nil
}

func wrapper(w http.ResponseWriter, r *http.Request) {
	c := &AppContext{Req: r, Resp: w}
	var in Input
	_ = c.Decode(&in)
	c.Resp.WriteHeader(http.StatusCreated)
	json.NewEncoder(c.Resp).Encode(Result{})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /direct", adapt(direct))
	m.HandleFunc("POST /helper", adapt(helper))
	m.HandleFunc("POST /inline", wrapper)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue145AdapterErrorAndDecodeHelper(t *testing.T) {
	spec := extractStdlibSrc(t, issue145AdapterSrc)
	got := indexRoutes(spec)

	direct := got["POST /direct"]
	require.NotNil(t, direct.RequestBody, "direct json.NewDecoder must document Input")
	require.Equal(t, "Input", schemaRef(direct.RequestBody))
	require.True(t, hasStatus(direct, http.StatusCreated))
	require.True(t, hasStatus(direct, http.StatusBadRequest))
	err500 := responseByStatus(direct, http.StatusInternalServerError)
	require.NotNil(t, err500, "adapter http.Error must still document 500")
	require.NotNil(t, err500.Body, "adapter 500 must keep text/plain content")
	require.Equal(t, "text/plain", err500.Body.ContentType)
	require.Equal(t, "text/plain", contentTypeHeaderDesc(err500),
		"adapter 500 must keep the Content-Type header")

	helper := got["POST /helper"]
	require.NotNil(t, helper.RequestBody, "adapted c.Decode(&in) must document Input")
	require.Equal(t, "application/json", helper.RequestBody.ContentType)
	require.Equal(t, "Input", schemaRef(helper.RequestBody))
	require.True(t, hasStatus(helper, http.StatusNoContent))
	helper500 := responseByStatus(helper, http.StatusInternalServerError)
	require.NotNil(t, helper500, "adapter http.Error on helper must document 500")
	require.NotNil(t, helper500.Body, "adapter 500 must keep text/plain content")
	require.Equal(t, "text/plain", helper500.Body.ContentType)
	require.Equal(t, "text/plain", contentTypeHeaderDesc(helper500))

	inline := got["POST /inline"]
	require.NotNil(t, inline.RequestBody, "local AppContext.Decode must document Input")
	require.Equal(t, "application/json", inline.RequestBody.ContentType)
	require.Equal(t, "Input", schemaRef(inline.RequestBody))
	created := responseByStatus(inline, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.Equal(t, "Result", schemaRef(created.Body))
}

// writeJSON(w, status, v any) is used for both an unresolved error status and
// a constant 200 success body. 200 must document Success (alone or in a union).
const issue145WriteJSONSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Failure struct{ Error string }
type Success struct{ Name string }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, Failure{Error: msg})
}

func decode(r *http.Request) (int, error) { return 400, nil }

func handler(w http.ResponseWriter, r *http.Request) {
	if status, err := decode(r); err != nil {
		fail(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Success{Name: "ok"})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("POST /items", handler)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue145WriteJSONSuccessOn200(t *testing.T) {
	spec := extractStdlibSrc(t, issue145WriteJSONSrc)
	got := indexRoutes(spec)

	items := got["POST /items"]
	require.NotNil(t, items)
	ok := responseByStatus(items, http.StatusOK)
	require.NotNil(t, ok, "POST /items 200")
	require.NotNil(t, ok.Body)
	require.True(t, schemaIncludesRef(ok.Body.Schema, "Success"),
		"200 must document Success (got ref %q)", schemaRef(ok.Body))
}

func schemaIncludesRef(s *extract.Schema, name string) bool {
	if s == nil || name == "" {
		return false
	}
	if s.Ref == name {
		return true
	}
	for _, p := range s.AnyOf {
		if schemaIncludesRef(p, name) {
			return true
		}
	}
	for _, p := range s.OneOf {
		if schemaIncludesRef(p, name) {
			return true
		}
	}
	return false
}
