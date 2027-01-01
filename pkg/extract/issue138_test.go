package extract_test

import (
	"go/token"
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

// Issue 138: a handler that calls a function stored in a struct field must
// follow that field when it has a single known function or method value.
const issue138Src = `package main

import (
	"encoding/json"
	"net/http"
)

type Info struct {
	Version int ` + "`json:\"version\"`" + `
}

type Other struct {
	Name string ` + "`json:\"name\"`" + `
}

func writeInfo(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Info{Version: 1})
}

func writeOther(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Other{Name: "n"})
}

type litCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func newLit() *litCtrl {
	return &litCtrl{info: writeInfo}
}

func (c *litCtrl) serve(w http.ResponseWriter, r *http.Request) {
	_ = c.info(w, r)
}

type factoryCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func makeInfo() func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		return writeInfo(w, r)
	}
}

func newFactory() *factoryCtrl {
	return &factoryCtrl{info: makeInfo()}
}

func (c *factoryCtrl) serve(w http.ResponseWriter, r *http.Request) {
	handler := c.info
	_ = handler(w, r)
}

type methCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func (c *methCtrl) write(w http.ResponseWriter, r *http.Request) error {
	return writeInfo(w, r)
}

func newMeth() *methCtrl {
	c := &methCtrl{}
	c.info = c.write
	return c
}

func (c *methCtrl) serve(w http.ResponseWriter, r *http.Request) {
	_ = c.info(w, r)
}

type assignCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func newAssign() *assignCtrl {
	c := &assignCtrl{}
	c.info = writeInfo
	return c
}

func (c *assignCtrl) serve(w http.ResponseWriter, r *http.Request) {
	_ = c.info(w, r)
}

type otherCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func newOther() *otherCtrl {
	return &otherCtrl{info: writeOther}
}

func (c *otherCtrl) serve(w http.ResponseWriter, r *http.Request) {
	_ = c.info(w, r)
}

type ambCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func newAmbA() *ambCtrl {
	return &ambCtrl{info: writeInfo}
}

func newAmbB() *ambCtrl {
	return &ambCtrl{info: writeOther}
}

func (c *ambCtrl) serve(w http.ResponseWriter, r *http.Request) {
	handler := c.info
	_ = handler(w, r)
}

type unkCtrl struct {
	info func(http.ResponseWriter, *http.Request) error
}

func bindUnknown(fn func(http.ResponseWriter, *http.Request) error) *unkCtrl {
	return &unkCtrl{info: fn}
}

func (c *unkCtrl) serve(w http.ResponseWriter, r *http.Request) {
	_ = c.info(w, r)
}

func main() {
	var unknown func(http.ResponseWriter, *http.Request) error
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lit", newLit().serve)
	mux.HandleFunc("GET /factory", newFactory().serve)
	mux.HandleFunc("GET /method", newMeth().serve)
	mux.HandleFunc("GET /assign", newAssign().serve)
	mux.HandleFunc("GET /other", newOther().serve)
	mux.HandleFunc("GET /amb", newAmbA().serve)
	mux.HandleFunc("GET /amb-b", newAmbB().serve)
	mux.HandleFunc("GET /unknown", bindUnknown(unknown).serve)
	_ = http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue138StructFieldFuncs(t *testing.T) {
	spec := extractStdlibSrc(t, issue138Src)
	got := indexRoutes(spec)

	for _, key := range []string{"GET /lit", "GET /factory", "GET /method", "GET /assign"} {
		assertIssue138JSON(t, spec, got[key], "Info", key)
	}
	assertIssue138JSON(t, spec, got["GET /other"], "Other", "GET /other")

	assertIssue138Generic(t, got["GET /amb"], "GET /amb")
	assertIssue138Generic(t, got["GET /amb-b"], "GET /amb-b")
	assertIssue138Generic(t, got["GET /unknown"], "GET /unknown")
}

func assertIssue138JSON(t *testing.T, spec *extract.Spec, r extract.Route, schema, key string) {
	t.Helper()
	require.True(t, hasStatus(r, http.StatusOK), "%s 200", key)
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok, "%s 200", key)
	require.NotNil(t, ok.Body, "%s 200 body", key)
	require.Equal(t, "application/json", ok.Body.ContentType, key)
	require.Equal(t, schema, schemaRef(ok.Body), key)
	require.Contains(t, spec.Schemas, schema, key)
}

func assertIssue138Generic(t *testing.T, r extract.Route, key string) {
	t.Helper()
	require.True(t, hasStatus(r, http.StatusOK), "%s stays generic 200", key)
	require.False(t, responseHasJSON(r, http.StatusOK), "%s must not follow an ambiguous or unknown field", key)
	ok := responseByStatus(r, http.StatusOK)
	if ok != nil && ok.Body != nil {
		require.NotEqual(t, "Info", schemaRef(ok.Body), key)
		require.NotEqual(t, "Other", schemaRef(ok.Body), key)
	}
}

// Additional writes (positional literals, taking the address of a field,
// range assignment) must participate in uniqueness. Instance-local inits
// must not hide another instance's assignment of a different function.
const issue138WriteSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Info struct {
	Version int ` + "`json:\"version\"`" + `
}

type Other struct {
	Name string ` + "`json:\"name\"`" + `
}

type fn func(http.ResponseWriter, *http.Request) error

func writeInfo(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Info{Version: 1})
}

func writeOther(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Other{Name: "n"})
}

type posConflict struct {
	info fn
}

type posOnly struct {
	info fn
}

type addrCtrl struct {
	info fn
}

type rangeCtrl struct {
	info fn
}

type localCtrl struct {
	info fn
}

func main() {
	pc := &posConflict{info: writeInfo}
	_ = &posConflict{writeOther}

	po := &posOnly{writeInfo}

	ac := &addrCtrl{info: writeInfo}
	ptr := &ac.info
	*ptr = writeOther

	rc := &rangeCtrl{info: writeInfo}
	for _, rc.info = range []fn{writeOther} {
	}

	lc := &localCtrl{info: writeInfo}
	_ = &localCtrl{info: writeOther}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /pos-conflict", func(w http.ResponseWriter, r *http.Request) {
		_ = pc.info(w, r)
	})
	mux.HandleFunc("GET /pos-only", func(w http.ResponseWriter, r *http.Request) {
		_ = po.info(w, r)
	})
	mux.HandleFunc("GET /address", func(w http.ResponseWriter, r *http.Request) {
		_ = ac.info(w, r)
	})
	mux.HandleFunc("GET /range", func(w http.ResponseWriter, r *http.Request) {
		_ = rc.info(w, r)
	})
	mux.HandleFunc("GET /local", func(w http.ResponseWriter, r *http.Request) {
		_ = lc.info(w, r)
	})
	_ = http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue138FieldWritesStayGeneric(t *testing.T) {
	spec := extractStdlibSrc(t, issue138WriteSrc)
	got := indexRoutes(spec)

	assertIssue138JSON(t, spec, got["GET /pos-only"], "Info", "GET /pos-only")
	assertIssue138Generic(t, got["GET /pos-conflict"], "GET /pos-conflict")
	assertIssue138Generic(t, got["GET /address"], "GET /address")
	assertIssue138Generic(t, got["GET /range"], "GET /range")
	assertIssue138Generic(t, got["GET /local"], "GET /local")
}

const issue138ReviewSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Info struct {
	Version int ` + "`json:\"version\"`" + `
}

type Other struct {
	Name string ` + "`json:\"name\"`" + `
}

type fn func(http.ResponseWriter, *http.Request) error

func writeInfo(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Info{Version: 1})
}

func writeOther(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Other{Name: "n"})
}

type aliasCtrl struct {
	info fn
}

var target fn = writeInfo

func init() {
	target = writeOther
}

type nilFactoryCtrl struct {
	info fn
}

func nilFactory(b bool) fn {
	if b {
		return writeInfo
	}
	return nil
}

type paramFactoryCtrl struct {
	info fn
}

func paramFactory(b bool, h fn) fn {
	if b {
		return writeInfo
	}
	return h
}

type replaceCtrl struct {
	info fn
}

type tupleCtrl struct {
	info fn
}

func pair2() (fn, fn) {
	var unknown fn
	return unknown, writeInfo
}

func main() {
	var unknown fn
	ac := &aliasCtrl{info: target}
	nc := &nilFactoryCtrl{info: nilFactory(true)}
	pc := &paramFactoryCtrl{info: paramFactory(true, unknown)}
	rc := &replaceCtrl{info: writeInfo}
	*rc = replaceCtrl{}
	tc := &tupleCtrl{}
	var ignored fn
	tc.info, ignored = pair2()
	_ = ignored

	mux := http.NewServeMux()
	mux.HandleFunc("GET /alias", func(w http.ResponseWriter, r *http.Request) {
		_ = ac.info(w, r)
	})
	mux.HandleFunc("GET /factory-nil", func(w http.ResponseWriter, r *http.Request) {
		_ = nc.info(w, r)
	})
	mux.HandleFunc("GET /factory-param", func(w http.ResponseWriter, r *http.Request) {
		_ = pc.info(w, r)
	})
	mux.HandleFunc("GET /replace", func(w http.ResponseWriter, r *http.Request) {
		_ = rc.info(w, r)
	})
	mux.HandleFunc("GET /tuple", func(w http.ResponseWriter, r *http.Request) {
		_ = tc.info(w, r)
	})
	_ = http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue138StrictFieldValuesStayGeneric(t *testing.T) {
	spec := extractStdlibSrc(t, issue138ReviewSrc)
	got := indexRoutes(spec)

	assertIssue138Generic(t, got["GET /alias"], "GET /alias")
	assertIssue138Generic(t, got["GET /factory-nil"], "GET /factory-nil")
	assertIssue138Generic(t, got["GET /factory-param"], "GET /factory-param")
	assertIssue138Generic(t, got["GET /replace"], "GET /replace")
	assertIssue138Generic(t, got["GET /tuple"], "GET /tuple")
}

const issue138Round2Src = `package main

import (
	"encoding/json"
	"net/http"
)

type Info struct {
	Version int ` + "`json:\"version\"`" + `
}

type Other struct {
	Name string ` + "`json:\"name\"`" + `
}

type fn func(http.ResponseWriter, *http.Request) error

func writeInfo(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Info{Version: 1})
}

func writeOther(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(Other{Name: "n"})
}

func pair2() (fn, fn) {
	return writeInfo, writeOther
}

func tupleFactory() fn {
	_, h := pair2()
	return h
}

type aliasCtrl struct {
	info fn
}

type litCtrl struct {
	info fn
}

type factoryCtrl struct {
	info fn
}

type Outer struct {
	c nestedCtrl
}

type nestedCtrl struct {
	info fn
}

func (o *Outer) serve(w http.ResponseWriter, r *http.Request) {
	_ = o.c.info(w, r)
}

type slotCtrl struct {
	info fn
}

func main() {
	_, h := pair2()
	ac := &aliasCtrl{}
	ac.info = h
	lc := &litCtrl{info: h}
	fc := &factoryCtrl{info: tupleFactory()}

	o := Outer{c: nestedCtrl{info: writeInfo}}
	o.c = nestedCtrl{}

	arr := [1]slotCtrl{{info: writeInfo}}
	arr[0] = slotCtrl{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /tuple-alias", func(w http.ResponseWriter, r *http.Request) {
		_ = ac.info(w, r)
	})
	mux.HandleFunc("GET /tuple-literal", func(w http.ResponseWriter, r *http.Request) {
		_ = lc.info(w, r)
	})
	mux.HandleFunc("GET /tuple-factory", func(w http.ResponseWriter, r *http.Request) {
		_ = fc.info(w, r)
	})
	mux.HandleFunc("GET /nested", o.serve)
	mux.HandleFunc("GET /array", func(w http.ResponseWriter, r *http.Request) {
		_ = arr[0].info(w, r)
	})
	_ = http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue138TupleAliasAndStructReplace(t *testing.T) {
	spec := extractStdlibSrc(t, issue138Round2Src)
	got := indexRoutes(spec)

	assertIssue138Generic(t, got["GET /tuple-alias"], "GET /tuple-alias")
	assertIssue138Generic(t, got["GET /tuple-literal"], "GET /tuple-literal")
	assertIssue138Generic(t, got["GET /tuple-factory"], "GET /tuple-factory")
	assertIssue138Generic(t, got["GET /nested"], "GET /nested")
	assertIssue138Generic(t, got["GET /array"], "GET /array")
}

func TestExtract_Issue138FixturesTypeCheck(t *testing.T) {
	for i, src := range []string{issue138Src, issue138WriteSrc, issue138ReviewSrc, issue138Round2Src} {
		dir := writeTempModule(t, map[string]string{"main.go": src})
		restore, _ := extract.PinGoCommandForTest()
		cfg := &packages.Config{
			Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax,
			Fset: token.NewFileSet(),
			Dir:  dir,
		}
		pkgs, err := packages.Load(cfg, ".")
		restore()
		require.NoError(t, err, "fixture %d", i)
		require.NotEmpty(t, pkgs, "fixture %d", i)
		for _, pkg := range pkgs {
			require.Empty(t, pkg.Errors, "load errors in fixture %d (%s): %v", i, pkg.PkgPath, pkg.Errors)
		}
	}
}
