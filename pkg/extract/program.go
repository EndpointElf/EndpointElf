package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// Program is a type-checked set of user packages to extract routes from.
type Program struct {
	fset       *token.FileSet
	pkgs       []*packages.Package
	roots      []string
	objs       map[types.Object]*objectState
	loadErrors []packages.Error
	// schemaKeys maps pkgPath.name to the OpenAPI component name we assigned.
	schemaKeys map[string]string
	// schemaDisplay maps a schema cache key to the Go type's display name.
	schemaDisplay map[string]string
	// ginRequestComps records JSON components built for Gin request bodies
	// whose required set differs from the default/response schema.
	ginRequestComps map[string]ginRequestComp
	// ginSkipComps records recursive skip-mode components (binding:"-") so
	// finalization can move them off Type names used by response schemas.
	ginSkipComps map[string]ginRequestComp
	// marshalJSONRecv is the stack of named types whose MarshalJSON bodies
	// are being inferred. type Alias T (local or package-level) is expanded
	// as T's underlying fields so json.Marshal(Alias(x)) cannot recurse.
	marshalJSONRecv []*types.Named
	// extraRouters holds additional gorilla router identities when a variable
	// or function parameter is bound to more than one *mux.Router (e.g. a
	// helper invoked with two different subrouters).
	extraRouters map[types.Object][]objectState
	// extraCallStates holds extra router identities for Group/Subrouter calls
	// whose receiver is bound to more than one parent.
	extraCallStates map[string][]objectState
	// routerParent maps a gorilla subrouter identity to its parent router.
	routerParent map[string]string
	// routerUses maps a gorilla router identity to middleware registered via Use.
	routerUses map[string][]gorillaMW
	// chiUsesCollected is set after collectChiUses fills routerUses so a later
	// detector does not append the same chi Use/With entries twice.
	chiUsesCollected bool
	// chiInline marks With/Group routers. Chi copies an inline parent's
	// middleware stack at With() time; later Use on that parent must not
	// apply to the child. Mux-wide Use still applies through the shared tree.
	chiInline map[string]bool
	// chiCtor marks identities created by chi.NewRouter/NewMux so factory
	// call sites can clone a distinct instance of that constructor.
	chiCtor map[string]bool
	// chiFactoryProto marks a chi identity returned from a factory that
	// created it (local NewRouter/Route/Group/With). Call sites clone a
	// distinct instance. A factory that returns a package-level router is
	// not marked, so every call shares that router.
	chiFactoryProto map[string]bool
	// gorillaCallState is the first Path/PathPrefix state computed at a call
	// position (cached evaluation). Later index passes reuse it instead of
	// joining the path onto a receiver that already holds this result.
	gorillaCallState map[string]objectState
	// gorillaCallRecv is the receiver state used for that first computation
	// (the route as it was before the mutation wrote the template).
	gorillaCallRecv map[string]objectState
	// gorillaMutApplied marks Path/PathPrefix call keys whose mutation has
	// already been applied to the original *mux.Route (or skipped as a
	// self-assignment / later segment). Distinct from gorillaCallState, which
	// only caches evaluation.
	gorillaMutApplied map[string]bool
	// gorillaPathMutated marks *mux.Route objects whose Path/PathPrefix was
	// updated after the initializer so later index passes do not restore the
	// pre-mutation template from the assignment unless that initializer
	// itself changed (a helper parameter bound after the first pass).
	gorillaPathMutated map[types.Object]bool
	// gorillaInit is the last applied Path/PathPrefix initializer template
	// for a *mux.Route ident, before later Path/PathPrefix mutations.
	gorillaInit map[types.Object]string
	// gorillaMutKeys are Path/PathPrefix mutation call keys on a route ident
	// so a refreshed initializer can drop cached snapshots and replay them.
	gorillaMutKeys map[types.Object][]string

	// chiPrototype maps a factory call-site instance to the router identity
	// returned inside the factory (usually the NewRouter inside it).
	chiPrototype map[string]string
	// chiInstances is the inverse of chiPrototype: constructor/prototype →
	// call-site instances that inherit its routes and middleware.
	chiInstances map[string][]string
	// inspectingFactories tracks *mux.Router factory functions currently being
	// inspected so recursive factories cannot overflow the stack.
	inspectingFactories map[types.Object]bool

	// statusBindStack holds integer parameter bindings for the helper currently
	// being inspected. intValue reads the top map so every status sink sees
	// call-site constants passed into response helpers.
	statusBindStack []map[types.Object]int
	// statusHandlerArgStack binds factory handler parameters while walking
	// returned statuses without inspecting those handlers for schemas.
	statusHandlerArgStack []map[types.Object]handlerArgBind
	// factoryStrStack binds string parameters of factories currently being
	// unwrapped (monkey(fn, "") → handle's prefix → stripPrefix's prefix)
	// so dead prefix-wrapper branches are not collected as handlers.
	factoryStrStack []map[types.Object]string

	opts         Options
	skipped      map[*packages.Package]bool
	warnings     []string
	flagDefaults map[types.Object]string
	varInits     map[types.Object][]varInit
	// fieldInits indexes struct-field initializers (composite-lit keys and
	// assignments) by named type and field. Built lazily once from p.pkgs.
	fieldInits map[fieldInitKey][]fieldInit
	// varMuts records field, index, pointer, and address-taken writes
	// against a variable so JSON examples can refuse stale aggregate
	// contents after a mutation.
	varMuts map[types.Object][]varMut
	// ifaceAddrTaken records &x of local interface variables for io.Copy
	// source analysis. It is separate from varMuts so example and route
	// mutation results stay unchanged.
	ifaceAddrTaken map[types.Object][]varMut
	// funcRanges maps function bodies so mutation checks can tell same-
	// function writes from writes in other functions.
	funcRanges []funcRange
	// loopRanges records for and range body spans so io.Copy source
	// analysis can treat address-taking after a use as reachable through
	// a loop backedge when the initializer is outside that body. Lookups
	// filter by enclosing function.
	loopRanges []loopRange
	// ctorDeclPkgs caches same-module imported packages loaded on demand so
	// query-wrapper constructor bodies can be inspected. findFuncDecl, pkgOf,
	// and route detection still use p.pkgs (analyzed roots) only.
	ctorDeclPkgs map[string]*packages.Package
	// ctorLoadFailed caches import paths that constructor lookup should not
	// retry, including third-party modules and load failures.
	ctorLoadFailed map[string]bool
	// ctorDeclCache caches findQueryCtorDecl results, including misses.
	ctorDeclCache map[*types.Func]ctorDeclHit
	// funcDeclByObj maps TypesInfo.Defs objects of function declarations to
	// the first matching *ast.FuncDecl in p.pkgs file order. Built once.
	funcDeclByObj map[types.Object]funcDeclHit
	// funcDeclByPos maps declaration-name positions for the same decls.
	funcDeclByPos map[token.Pos]funcDeclHit
	// handlerInspectCache memoizes inspectHandlerRawFilterIn within one
	// Extract. Reset each Extract because results embed Schema pointers
	// owned by that call's schemas map.
	handlerInspectCache map[handlerInspectKey]handlerInfo
	// mcpSDK is set after the first usesMCPSDK scan of p.pkgs.
	mcpSDKChecked bool
	mcpSDK        bool
	// queryHelperCache memoizes followQueryHelper across handlers in one
	// Extract. Reset each Extract because results embed Param schema
	// pointers owned by that call's schemas map.
	queryHelperCache map[string]queryHelperResult
	// chiHandlerInitCache memoizes chiHandlerInitExpr lookups within one
	// Extract. Reset each Extract because misses search userPackages and
	// therefore depend on the current package filters.
	chiHandlerInitCache map[types.Object]chiHandlerInitHit
	// importMeta indexes the initial load's import graph for module-path checks.
	importMeta map[string]*packages.Package
	// rootModules is the set of module paths of analyzed root packages.
	rootModules map[string]bool
	// ctorLoadReady is set after Load returns so constructor lookup can fetch
	// imported syntax without nesting packages.Load under the go-command pin.
	ctorLoadReady bool

	// httpCtxCache records whether a named struct is a user HTTP context
	// (exposes both *http.Request and http.ResponseWriter). sync.Map so
	// concurrent handler inspection cannot race on the cache.
	httpCtxCache sync.Map // types.Type -> bool

	// writeHeaderFwd caches whether a user WriteHeader or Write method
	// forwards to an embedded live writer. Only completed walks are stored;
	// a truncated false from the depth limit is not cached. A negative that
	// depends on a method-cycle cutoff is also left uncached.
	writeHeaderFwd map[*types.Func]bool
	// writeHeaderCycleCut is set when methodForwardsWriteHeaderAt hits a
	// method already on the visiting stack. Nested analyses save and restore
	// it so a sibling walk does not inherit another walk's cutoff. A top-level
	// analysis clears it on the way out. helperWritesThroughWriter isolates
	// the flag per helper invocation so an earlier sibling's cutoff does not
	// reject an otherwise complete negative cache entry; incompleteness is
	// still propagated to the parent.
	writeHeaderCycleCut bool
	// helperWriteThru caches helper functions that write through a given
	// set of live writer/encoder parameters. Completed negatives are stored
	// as found=false; truncated or cycle-cut walks are left uncached.
	// A positive entry is reused only when the remaining depth budget is
	// at least the remain recorded when the write was found.
	helperWriteThru map[helperWriteKey]helperWriteCache

	// depPkgs and depFnParams cache syntax-only inspection of imported
	// non-stdlib packages when a tracked *http.Request, *url.URL, or
	// url.Values is passed to a function defined there.
	depPkgs     map[string]*depPackage
	depFnParams map[string]depFnResult

	// Route-registration wrappers (user helpers that call mux.Handle on a
	// path parameter). Rebuilt each Extract because package filters change.
	wrappers         map[types.Object]*routeWrapper
	wrapperDecl      map[*ast.FuncDecl]*routeWrapper
	wrapperLit       map[*ast.FuncLit]*routeWrapper
	wrapperHitsCache []wrapperHit
	wrapperHitsDone  bool

	// chiWraps are user structs that hold a chi router field and forward
	// registration through their own methods. Rebuilt each Extract.
	chiWraps           map[types.Object]*chiWrap
	chiWrapMeth        map[types.Object]*chiWrapReg
	chiWrapGroup       map[types.Object]*chiWrapGroup
	chiWrapMount       map[types.Object]*chiWrapMount
	chiWrapMountedFns  map[types.Object]bool
	chiWrapNonMountFns map[types.Object]bool
	chiWrapArgBinds    []chiWrapArgBind
	chiWrapsDone       bool
}

// chiWrapArgBind maps a helper's parameters to call-site strings and handlers
// while chiwrap walks that helper's body.
type chiWrapArgBind struct {
	str      map[string]string
	handlers map[types.Object]ast.Expr
}

type varInit struct {
	expr ast.Expr
	pos  token.Pos
	tok  token.Token
}

type varMut struct {
	pos token.Pos
	fn  token.Pos
}

type funcRange struct {
	start, end, fn token.Pos
}

type loopRange struct {
	start, end, fn token.Pos
}

type gorillaMW struct {
	pkg  *packages.Package
	expr ast.Expr
	pos  token.Pos
}

type objectState struct {
	kind   objKind
	prefix string
	path   string
	// muxID is a stable identity for a *http.ServeMux, copied across aliases
	// (api := mux) so sub-mux mounts can be joined onto the right registrations.
	muxID string
	// routerID is a stable identity for a *mux.Router, copied across aliases
	// and helper parameters so middleware and prefixes stay attached.
	routerID string
	// unresolved is true when a gin group prefix could not be resolved.
	// Routes on unresolved groups are omitted so we do not emit a wrong root path.
	unresolved bool
	// unresolvedExpr is the Group prefix (or other path) that could not be
	// resolved. Warnings should name this expression, not the router variable.
	unresolvedExpr ast.Expr
	// hasPath is true when this *mux.Route received Path or PathPrefix, even
	// if the stored remainder is empty because the full template equals an
	// inherited subrouter prefix.
	hasPath bool
}

type objKind int

const (
	kindUnknown objKind = iota
	kindRouter
	kindRoute
	kindServeMux
	kindGin
	kindChi
	kindHttpRouter
)

// Options control extraction.
type Options struct {
	// Engine selects which detectors to run: "auto" (default), "stdlib", "gorilla", "gin", "chi", or "httprouter".
	Engine string
	// IncludeTests includes *_test.go files when loading packages.
	IncludeTests bool
	// ExcludePaths are prefixes or globs relative to the analyzed directory.
	// Matching packages are skipped.
	ExcludePaths []string
	// IncludePaths re-includes directories that default skip rules would omit.
	IncludePaths []string
}

// Load type-checks the Go packages under the given file or directory paths.
func Load(paths []string) (*Program, error) {
	return LoadWithOptions(paths, Options{})
}

// LoadWithOptions type-checks the Go packages under the given paths.
func LoadWithOptions(paths []string, opts Options) (*Program, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("no source paths provided")
	}

	roots, patterns, err := resolveLoadTargets(paths)
	if err != nil {
		return nil, err
	}

	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedTypes |
			packages.NeedTypesInfo |
			packages.NeedSyntax |
			packages.NeedModule,
		Tests: opts.IncludeTests,
		Dir:   roots[0],
	}

	// go/packages resolves `go` with exec.LookPath against this process's PATH,
	// not Config.Env. Pin the process environment for the duration of the load
	// so a newer `go` on PATH, or a module toolchain line, cannot make
	// go/packages log.Fatalf ("package without types was imported").
	restoreGo, userSetToolchain := pinGoCommand()
	defer restoreGo()

	// When loading multiple roots, pass absolute patterns so Dir is only a default.
	pkgs, err := packages.Load(cfg, patterns...)
	var origErr error
	var origPkgs []*packages.Package
	if !userSetToolchain && shouldRetryToolchain(err, pkgs) {
		// Process env is unset. Honor a saved GOTOOLCHAIN from `go env -w`
		// (or default auto) before overriding it with GOTOOLCHAIN=auto.
		if val, ok := configuredGoToolchain(); ok && !allowsAutoToolchainRetry(val) {
			userSetToolchain = true
		} else {
			origErr, origPkgs = err, pkgs
			_ = os.Setenv("GOTOOLCHAIN", "auto")
			retryPkgs, retryErr := packages.Load(cfg, patterns...)
			if isGoToolchainError(retryErr, retryPkgs) && (retryErr != nil || !hasTypeCheckable(retryPkgs)) {
				return nil, toolchainLoadError(origErr, origPkgs, retryErr, retryPkgs)
			}
			// Successful retry (or a non-toolchain failure) replaces the pinned load.
			pkgs, err = retryPkgs, retryErr
		}
	}
	if err != nil {
		return nil, fmt.Errorf("loading packages: %w", err)
	}

	p := &Program{
		fset:                token.NewFileSet(),
		roots:               roots,
		objs:                make(map[types.Object]*objectState),
		extraRouters:        make(map[types.Object][]objectState),
		extraCallStates:     make(map[string][]objectState),
		gorillaCallState:    make(map[string]objectState),
		gorillaCallRecv:     make(map[string]objectState),
		gorillaMutApplied:   make(map[string]bool),
		gorillaPathMutated:  make(map[types.Object]bool),
		gorillaInit:         make(map[types.Object]string),
		gorillaMutKeys:      make(map[types.Object][]string),
		routerParent:        make(map[string]string),
		routerUses:          make(map[string][]gorillaMW),
		inspectingFactories: make(map[types.Object]bool),
		opts:                opts,
		flagDefaults:        make(map[types.Object]string),
		varInits:            make(map[types.Object][]varInit),
		varMuts:             make(map[types.Object][]varMut),
		ifaceAddrTaken:      make(map[types.Object][]varMut),
		ctorDeclPkgs:        make(map[string]*packages.Package),
		ctorLoadFailed:      make(map[string]bool),
		ctorDeclCache:       make(map[*types.Func]ctorDeclHit),
		importMeta:          make(map[string]*packages.Package),
		rootModules:         make(map[string]bool),
	}
	if len(pkgs) > 0 && pkgs[0].Fset != nil {
		p.fset = pkgs[0].Fset
	}

	for _, pkg := range pkgs {
		if pkg.Fset != nil {
			p.fset = pkg.Fset
		}
		p.loadErrors = append(p.loadErrors, pkg.Errors...)
		if !p.inRoots(pkg) {
			continue
		}
		if pkg.TypesInfo == nil || pkg.Syntax == nil {
			continue
		}
		p.pkgs = append(p.pkgs, pkg)
	}
	p.indexCtorImports(pkgs)
	p.collectRootModules()
	if len(p.pkgs) == 0 {
		if !userSetToolchain && isGoToolchainError(nil, pkgs) {
			return nil, toolchainLoadError(origErr, origPkgs, nil, pkgs)
		}
		var b strings.Builder
		for _, e := range p.loadErrors {
			fmt.Fprintf(&b, "\n  %s", e)
		}
		if b.Len() == 0 {
			return nil, fmt.Errorf("no Go packages found in %s", strings.Join(paths, ", "))
		}
		return nil, fmt.Errorf("no type-checkable Go packages found in %s:%s", strings.Join(paths, ", "), b.String())
	}

	p.indexStringSources()
	p.indexObjects()
	p.indexFuncDecls()
	p.ctorLoadReady = true
	return p, nil
}

// pinGoCommand points this process at the Go toolchain that compiled it so
// go/packages cannot be crashed by a newer `go` on PATH. It sets
// GOTOOLCHAIN=local unless the user already set a non-empty GOTOOLCHAIN, in
// which case that value is left unchanged. An empty GOTOOLCHAIN= is treated as
// unset, matching the go command.
//
// userSetToolchain is captured after goPinMu is acquired and before any env
// change, so a concurrent load's temporary GOTOOLCHAIN=local (or auto) is not
// mistaken for a user override.
//
// The returned function restores the previous environment (including after a
// GOTOOLCHAIN=auto retry) and must be called. It also releases the pin mutex.
//
// go/packages runs `exec.Command("go")`, which resolves the binary with
// LookPath against the process PATH. Config.Env is applied only after that
// lookup, so PATH has to change on the process itself.
func pinGoCommand() (restore func(), userSetToolchain bool) {
	goPinMu.Lock()
	oldPath, hadPath := os.LookupEnv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	oldTC, hadTC := os.LookupEnv("GOTOOLCHAIN")
	userSetToolchain = hadTC && oldTC != ""

	restore = func() {
		restoreEnv("PATH", oldPath, hadPath)
		restoreEnv("GOROOT", oldRoot, hadRoot)
		restoreEnv("GOTOOLCHAIN", oldTC, hadTC)
		goPinMu.Unlock()
	}

	goBin := compiledGoBinary()
	if goBin == "" {
		return restore, userSetToolchain
	}
	goroot := compiledGOROOT()
	bin := filepath.Dir(goBin)
	path := bin
	if hadPath && oldPath != "" {
		path = bin + string(os.PathListSeparator) + oldPath
	}
	_ = os.Setenv("PATH", path)
	_ = os.Setenv("GOROOT", goroot)
	if !userSetToolchain {
		_ = os.Setenv("GOTOOLCHAIN", "local")
	}
	return restore, userSetToolchain
}

// configuredGoToolchain returns the effective GOTOOLCHAIN from the compiled go
// binary and the user's environment file, not this process's temporary pin.
// The second return is false if the value cannot be determined; callers then
// keep the GOTOOLCHAIN=auto retry so a missing binary does not regress #61.
//
// The caller must hold goPinMu. GOTOOLCHAIN is cleared for the query so
// `go env` sees GOENV/defaults rather than GOTOOLCHAIN=local.
func configuredGoToolchain() (string, bool) {
	goBin := compiledGoBinary()
	if goBin == "" {
		return "", false
	}
	old, had := os.LookupEnv("GOTOOLCHAIN")
	_ = os.Unsetenv("GOTOOLCHAIN")
	defer restoreEnv("GOTOOLCHAIN", old, had)

	out, err := exec.Command(goBin, "env", "GOTOOLCHAIN").Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// allowsAutoToolchainRetry reports whether an effective GOTOOLCHAIN value
// permits automatic toolchain upgrades.
func allowsAutoToolchainRetry(val string) bool {
	val = strings.TrimSpace(val)
	return val == "auto" || strings.HasSuffix(val, "+auto")
}

func restoreEnv(key, val string, had bool) {
	if had {
		_ = os.Setenv(key, val)
		return
	}
	_ = os.Unsetenv(key)
}

var goPinMu sync.Mutex

func hasTypeCheckable(pkgs []*packages.Package) bool {
	for _, pkg := range pkgs {
		if pkg != nil && pkg.TypesInfo != nil && pkg.Syntax != nil {
			return true
		}
	}
	return false
}

func shouldRetryToolchain(err error, pkgs []*packages.Package) bool {
	if !isGoToolchainError(err, pkgs) {
		return false
	}
	return err != nil || !hasTypeCheckable(pkgs)
}

func toolchainErrorText(err error, pkgs []*packages.Package) string {
	var b strings.Builder
	if err != nil {
		b.WriteString(err.Error())
		b.WriteByte('\n')
	}
	for _, pkg := range pkgs {
		if pkg == nil {
			continue
		}
		for _, e := range pkg.Errors {
			b.WriteString(e.Msg)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func isGoToolchainError(err error, pkgs []*packages.Package) bool {
	return isGoToolchainErrorText(toolchainErrorText(err, pkgs))
}

func isGoToolchainErrorText(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "gotoolchain=local"),
		strings.Contains(lower, "gotoolchain=off"),
		strings.Contains(lower, "requires go >="),
		strings.Contains(lower, "requires go 1."),
		strings.Contains(lower, "requires go1."),
		strings.Contains(lower, "requires toolchain"),
		strings.Contains(lower, "downloading go1."),
		strings.Contains(lower, "download go1."),
		strings.Contains(lower, "toolchain not available"),
		strings.Contains(lower, "golang.org/toolchain"):
		return true
	default:
		return false
	}
}

var requiredGoRe = regexp.MustCompile(`(?i)requires go(?:\s*>=\s*|\s+)(1\.\d+(?:\.\d+)?)|requires go(1\.\d+(?:\.\d+)?)|download(?:ing)? go(1\.\d+(?:\.\d+)?)`)

func parseRequiredGoVersion(text string) string {
	m := requiredGoRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	for _, g := range m[1:] {
		if g != "" {
			return g
		}
	}
	return ""
}

func toolchainLoadError(firstErr error, firstPkgs []*packages.Package, retryErr error, retryPkgs []*packages.Package) error {
	firstText := toolchainErrorText(firstErr, firstPkgs)
	retryText := toolchainErrorText(retryErr, retryPkgs)
	required := parseRequiredGoVersion(firstText + "\n" + retryText)
	built := runtime.Version()

	underlying := strings.TrimSpace(retryText)
	if underlying == "" {
		underlying = strings.TrimSpace(firstText)
	}

	reqLabel := required
	if reqLabel == "" {
		reqLabel = "a newer version than " + built
	}

	specific := " or a specific version"
	if required != "" {
		specific = " or GOTOOLCHAIN=go" + required
	}

	msg := fmt.Sprintf("loading packages: this module requires Go %s, but EndpointElf was built with %s. A newer Go toolchain is not available. Install or allow a newer Go toolchain, set GOTOOLCHAIN=auto%s, or upgrade/rebuild EndpointElf with a newer Go.", reqLabel, built, specific)
	if underlying != "" {
		msg += "\n" + underlying
	}
	return fmt.Errorf("%s", msg)
}

// compiledGOROOT is the GOROOT baked into this binary. runtime.GOROOT honors
// the GOROOT environment variable, which may name a different toolchain than
// the one go/packages was compiled with.
func compiledGOROOT() string {
	compiledGOROOTOnce.Do(func() {
		saved, had := os.LookupEnv("GOROOT")
		_ = os.Unsetenv("GOROOT")
		compiledGOROOTValue = runtime.GOROOT()
		if had {
			_ = os.Setenv("GOROOT", saved)
		}
	})
	return compiledGOROOTValue
}

// compiledGoBinary is the go command in the compiled GOROOT (go.exe on Windows).
func compiledGoBinary() string {
	goroot := compiledGOROOT()
	if goroot == "" {
		return ""
	}
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	p := filepath.Join(goroot, "bin", name)
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return ""
	}
	return p
}

var (
	compiledGOROOTOnce  sync.Once
	compiledGOROOTValue string
)

func resolveLoadTargets(paths []string) (roots, patterns []string, err error) {
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, nil, fmt.Errorf("resolving %s: %w", p, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("stat %s: %w", p, err)
		}
		if info.IsDir() {
			roots = append(roots, abs)
			// testdata is ignored by go list ./... so load each package dir
			// explicitly, including subpackages such as e2e helpers.
			if isTestdataPath(abs) {
				dirs, walkErr := collectPackageDirs(abs)
				if walkErr != nil {
					return nil, nil, fmt.Errorf("walking %s: %w", p, walkErr)
				}
				patterns = append(patterns, dirs...)
			} else {
				patterns = append(patterns, abs+"/...")
			}
			continue
		}
		dir := filepath.Dir(abs)
		roots = append(roots, dir)
		patterns = append(patterns, dir)
	}
	if len(roots) == 0 {
		return nil, nil, fmt.Errorf("no source paths provided")
	}
	return roots, patterns, nil
}

func isTestdataPath(abs string) bool {
	parts := strings.Split(filepath.ToSlash(abs), "/")
	for _, p := range parts {
		if p == "testdata" {
			return true
		}
	}
	return false
}

type ctorDeclHit struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
	ok   bool
}

type funcDeclHit struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
}

type chiHandlerInitHit struct {
	expr ast.Expr
	pkg  *packages.Package
	ok   bool
}

func (p *Program) indexFuncDecls() {
	p.funcDeclByObj = make(map[types.Object]funcDeclHit)
	p.funcDeclByPos = make(map[token.Pos]funcDeclHit)
	for _, pkg := range p.pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			if file == nil {
				continue
			}
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Name == nil {
					continue
				}
				hit := funcDeclHit{pkg: pkg, decl: fd}
				if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
					if _, exists := p.funcDeclByObj[obj]; !exists {
						p.funcDeclByObj[obj] = hit
					}
				}
				if pos := fd.Name.Pos(); pos.IsValid() {
					if _, exists := p.funcDeclByPos[pos]; !exists {
						p.funcDeclByPos[pos] = hit
					}
				}
			}
		}
	}
}

func (p *Program) ensureFuncDeclIndex() {
	if p == nil {
		return
	}
	if p.funcDeclByObj != nil && p.funcDeclByPos != nil {
		return
	}
	p.indexFuncDecls()
}

func funcDeclPkgOK(pkg *packages.Package, fn *types.Func) bool {
	if pkg == nil || fn == nil {
		return false
	}
	if fn.Pkg() == nil {
		return true
	}
	return pkg.Types == fn.Pkg() || pkg.PkgPath == fn.Pkg().Path()
}

func (p *Program) indexCtorImports(roots []*packages.Package) {
	if p.importMeta == nil {
		p.importMeta = make(map[string]*packages.Package)
	}
	packages.Visit(roots, nil, func(pkg *packages.Package) {
		if pkg == nil || pkg.PkgPath == "" {
			return
		}
		if _, ok := p.importMeta[pkg.PkgPath]; !ok {
			p.importMeta[pkg.PkgPath] = pkg
		}
	})
}

func (p *Program) collectRootModules() {
	if p.rootModules == nil {
		p.rootModules = make(map[string]bool)
	}
	for _, pkg := range p.pkgs {
		if pkg != nil && pkg.Module != nil && pkg.Module.Path != "" {
			p.rootModules[pkg.Module.Path] = true
		}
	}
}

func isStdlibPackage(pkg *packages.Package) bool {
	if pkg == nil {
		return true
	}
	if pkg.Module != nil && (pkg.Module.Path == "std" || pkg.Module.Path == "cmd") {
		return true
	}
	return isStdlibPath(pkg.PkgPath)
}

func isStdlibPath(path string) bool {
	if path == "" || path == "unsafe" || path == "builtin" || path == "C" {
		return true
	}
	i := strings.IndexByte(path, '/')
	if i < 0 {
		i = len(path)
	}
	return !strings.Contains(path[:i], ".")
}

func (p *Program) sameModuleAsRoots(path string) bool {
	if p == nil || path == "" || isStdlibPath(path) || len(p.rootModules) == 0 {
		return false
	}
	if meta := p.importMeta[path]; meta != nil && meta.Module != nil && meta.Module.Path != "" {
		return p.rootModules[meta.Module.Path]
	}
	for mod := range p.rootModules {
		if path == mod || strings.HasPrefix(path, mod+"/") {
			return true
		}
	}
	return false
}

// findQueryCtorDecl returns the declaration of fn when it is a query-wrapper
// constructor in a same-module imported package. findFuncDecl does not use
// this path: other callers never see imported syntax.
func (p *Program) findQueryCtorDecl(fn *types.Func) (*packages.Package, *ast.FuncDecl) {
	if p == nil || fn == nil {
		return nil, nil
	}
	if hit, ok := p.ctorDeclCache[fn]; ok {
		if !hit.ok {
			return nil, nil
		}
		return hit.pkg, hit.decl
	}
	pkg, decl := p.lookupQueryCtorDecl(fn)
	if p.ctorDeclCache == nil {
		p.ctorDeclCache = map[*types.Func]ctorDeclHit{}
	}
	if decl == nil || decl.Body == nil {
		p.ctorDeclCache[fn] = ctorDeclHit{}
		return nil, nil
	}
	p.ctorDeclCache[fn] = ctorDeclHit{pkg: pkg, decl: decl, ok: true}
	return pkg, decl
}

func (p *Program) lookupQueryCtorDecl(fn *types.Func) (*packages.Package, *ast.FuncDecl) {
	if fn.Pkg() == nil {
		return nil, nil
	}
	pkg := p.ensureCtorDeclPkg(fn.Pkg().Path())
	if pkg == nil {
		return nil, nil
	}
	if decl := funcDeclInPkg(pkg, fn); decl != nil {
		return pkg, decl
	}
	if decl := funcDeclByNameRecv(pkg, fn); decl != nil {
		return pkg, decl
	}
	return nil, nil
}

func (p *Program) ensureCtorDeclPkg(path string) *packages.Package {
	if p == nil || !p.ctorLoadReady || path == "" {
		return nil
	}
	if pkg := p.ctorDeclPkgs[path]; pkg != nil && pkg.TypesInfo != nil && len(pkg.Syntax) > 0 {
		return pkg
	}
	if p.ctorLoadFailed[path] {
		return nil
	}
	if !p.sameModuleAsRoots(path) {
		if p.ctorLoadFailed == nil {
			p.ctorLoadFailed = map[string]bool{}
		}
		p.ctorLoadFailed[path] = true
		return nil
	}
	pkg := p.loadCtorDeclPkg(path)
	if pkg == nil || pkg.TypesInfo == nil || len(pkg.Syntax) == 0 {
		if p.ctorLoadFailed == nil {
			p.ctorLoadFailed = map[string]bool{}
		}
		p.ctorLoadFailed[path] = true
		return nil
	}
	if p.ctorDeclPkgs == nil {
		p.ctorDeclPkgs = map[string]*packages.Package{}
	}
	p.ctorDeclPkgs[path] = pkg
	return pkg
}

func (p *Program) loadCtorDeclPkg(path string) *packages.Package {
	dir := ""
	if len(p.roots) > 0 {
		dir = p.roots[0]
	}
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedTypes |
			packages.NeedTypesInfo |
			packages.NeedSyntax |
			packages.NeedModule,
		Tests: p.opts.IncludeTests,
		Dir:   dir,
	}
	restore, _ := pinGoCommand()
	defer restore()
	pkgs, err := packages.Load(cfg, path)
	if err != nil || len(pkgs) == 0 {
		return nil
	}
	for _, pkg := range pkgs {
		if pkg != nil && pkg.PkgPath == path {
			return pkg
		}
	}
	return pkgs[0]
}

func funcDeclInPkg(pkg *packages.Package, fn *types.Func) *ast.FuncDecl {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if obj := pkg.TypesInfo.Defs[fd.Name]; obj == fn {
				return fd
			}
			if fn.Pos().IsValid() && fd.Name.Pos() == fn.Pos() {
				return fd
			}
		}
	}
	return nil
}

func funcDeclByNameRecv(pkg *packages.Package, fn *types.Func) *ast.FuncDecl {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	wantRecv := funcReceiverKey(fn)
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Name == nil || fd.Name.Name != fn.Name() {
				continue
			}
			obj := pkg.TypesInfo.Defs[fd.Name]
			f, ok := obj.(*types.Func)
			if !ok {
				continue
			}
			if funcReceiverKey(f) == wantRecv {
				return fd
			}
		}
	}
	return nil
}

func funcReceiverKey(fn *types.Func) string {
	if fn == nil {
		return ""
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return ""
	}
	return types.TypeString(sig.Recv().Type(), func(pkg *types.Package) string {
		if pkg == nil {
			return ""
		}
		return pkg.Path()
	})
}

func (p *Program) inRoots(pkg *packages.Package) bool {
	files := pkg.GoFiles
	if len(files) == 0 {
		files = pkg.CompiledGoFiles
	}
	for _, f := range files {
		abs, err := filepath.Abs(f)
		if err != nil {
			abs = f
		}
		for _, root := range p.roots {
			rel, err := filepath.Rel(root, abs)
			if err != nil {
				continue
			}
			if !strings.HasPrefix(rel, "..") {
				return true
			}
		}
	}
	return false
}

func (p *Program) userPackages() []*packages.Package {
	if len(p.skipped) == 0 {
		return p.pkgs
	}
	out := make([]*packages.Package, 0, len(p.pkgs))
	for _, pkg := range p.pkgs {
		if p.skipped[pkg] {
			continue
		}
		out = append(out, pkg)
	}
	return out
}

func (p *Program) fileContaining(pkg *packages.Package, pos token.Pos) *ast.File {
	if !pos.IsValid() {
		return nil
	}
	for _, file := range pkg.Syntax {
		if file.Pos() <= pos && pos <= file.End() {
			return file
		}
	}
	return nil
}

func (p *Program) position(pos token.Pos) Source {
	if !pos.IsValid() || p.fset == nil {
		return Source{}
	}
	fp := p.fset.Position(pos)
	return Source{File: fp.Filename, Line: fp.Line}
}

func (p *Program) objectOf(pkg *packages.Package, expr ast.Expr) types.Object {
	if pkg.TypesInfo == nil {
		return nil
	}
	switch e := unwrapGenericInstantiation(pkg, expr).(type) {
	case *ast.Ident:
		return pkg.TypesInfo.ObjectOf(e)
	case *ast.SelectorExpr:
		return pkg.TypesInfo.ObjectOf(e.Sel)
	}
	return nil
}

func (p *Program) setState(obj types.Object, st objectState) {
	if obj == nil {
		return
	}
	cur := p.objs[obj]
	if cur == nil {
		cp := st
		p.objs[obj] = &cp
		p.rememberGorillaInit(obj, st)
		return
	}
	if st.kind != kindUnknown {
		cur.kind = st.kind
	}
	if p.gorillaPathMutated[obj] {
		initTmpl := templateOfState(st)
		if initTmpl != "" && initTmpl != p.gorillaInit[obj] {
			cur.prefix = st.prefix
			cur.path = st.path
			cur.hasPath = st.hasPath
			p.gorillaInit[obj] = initTmpl
			p.clearGorillaRouteMutations(obj)
		}
	} else {
		if st.prefix != "" {
			cur.prefix = st.prefix
		}
		if st.path != "" {
			cur.path = st.path
		}
		if st.hasPath {
			cur.hasPath = true
		}
		p.rememberGorillaInit(obj, *cur)
	}
	if st.muxID != "" {
		cur.muxID = st.muxID
	}
	if st.routerID != "" {
		cur.routerID = st.routerID
	}
	if !st.unresolved {
		cur.unresolved = false
	}
}

func (p *Program) indexObjects() {
	// Multiple passes so assignments like
	//   api := r.PathPrefix("/api")
	//   sub := api.Subrouter()
	// and helper bindings like
	//   registerRoutes(r.PathPrefix("/v1").Subrouter())
	// see the earlier binding.
	for range 8 {
		changed := false
		for _, pkg := range p.pkgs {
			for _, file := range pkg.Syntax {
				ast.Inspect(file, func(n ast.Node) bool {
					switch stmt := n.(type) {
					case *ast.AssignStmt:
						if p.indexAssign(pkg, stmt) {
							changed = true
						}
					case *ast.ValueSpec:
						if p.indexValueSpec(pkg, stmt) {
							changed = true
						}
					}
					if call, ok := n.(*ast.CallExpr); ok {
						if p.indexCallArgs(pkg, call) {
							changed = true
						}
						if p.indexGorillaRouteMutation(pkg, call) {
							changed = true
						}
					}
					return true
				})
			}
		}
		if !changed {
			break
		}
	}
}

func (p *Program) indexAssign(pkg *packages.Package, stmt *ast.AssignStmt) bool {
	if len(stmt.Rhs) == 1 {
		if call, ok := unparen(stmt.Rhs[0]).(*ast.CallExpr); ok && len(stmt.Lhs) > 1 {
			if results := p.returnedRouterStates(pkg, call); hasRouterResults(results) {
				changed := false
				for i, lhs := range stmt.Lhs {
					obj := p.objectOf(pkg, lhs)
					if obj == nil || i >= len(results) {
						continue
					}
					for _, st := range results[i] {
						if p.bindRouterState(obj, st) {
							changed = true
						}
					}
				}
				return changed
			}
		}
	}
	changed := false
	for i, lhs := range stmt.Lhs {
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		obj := p.objectOf(pkg, lhs)
		if obj == nil {
			continue
		}
		st, ok := p.stateFromExpr(pkg, rhs)
		if !ok {
			// Fall back to the assigned type.
			if t := p.typeOf(pkg, lhs); t != nil {
				switch {
				case isMuxRouter(t):
					st, ok = objectState{kind: kindRouter}, true
				case isMuxRoute(t):
					st, ok = objectState{kind: kindRoute}, true
				case isServeMux(t):
					st, ok = objectState{kind: kindServeMux, muxID: p.objectKey(obj)}, true
				case isGinRouter(t):
					st, ok = objectState{kind: kindGin, routerID: p.objectKey(obj)}, true
				case isChiRouter(t):
					st, ok = objectState{kind: kindChi, routerID: p.objectKey(obj)}, true
				case isHttpRouter(t):
					st, ok = objectState{kind: kindHttpRouter, routerID: p.objectKey(obj)}, true
				}
			}
		}
		if !ok {
			continue
		}
		prev := p.objs[obj]
		if prev == nil || *prev != st {
			p.setState(obj, st)
			changed = true
		}
		if rhsObj := p.objectOf(pkg, rhs); rhsObj != nil {
			for _, extra := range p.extraRouters[rhsObj] {
				if p.bindRouterState(obj, extra) {
					changed = true
				}
			}
		}
		if p.bindExtraCallStates(obj, rhs) {
			changed = true
		}
	}
	return changed
}

func (p *Program) indexValueSpec(pkg *packages.Package, spec *ast.ValueSpec) bool {
	if len(spec.Values) == 1 {
		if call, ok := unparen(spec.Values[0]).(*ast.CallExpr); ok && len(spec.Names) > 1 {
			if results := p.returnedRouterStates(pkg, call); hasRouterResults(results) {
				changed := false
				for i, name := range spec.Names {
					obj := pkg.TypesInfo.ObjectOf(name)
					if obj == nil || i >= len(results) {
						continue
					}
					for _, st := range results[i] {
						if p.bindRouterState(obj, st) {
							changed = true
						}
					}
				}
				return changed
			}
		}
	}
	changed := false
	for i, name := range spec.Names {
		obj := pkg.TypesInfo.ObjectOf(name)
		if obj == nil {
			continue
		}
		var st objectState
		var ok bool
		var rhs ast.Expr
		if i < len(spec.Values) {
			rhs = spec.Values[i]
			st, ok = p.stateFromExpr(pkg, rhs)
		}
		if !ok {
			if t := p.typeOf(pkg, name); t != nil {
				switch {
				case isMuxRouter(t):
					st, ok = objectState{kind: kindRouter}, true
				case isServeMux(t):
					st, ok = objectState{kind: kindServeMux, muxID: p.objectKey(obj)}, true
				case isGinRouter(t):
					st, ok = objectState{kind: kindGin, routerID: p.objectKey(obj)}, true
				case isChiRouter(t):
					st, ok = objectState{kind: kindChi, routerID: p.objectKey(obj)}, true
				case isHttpRouter(t):
					st, ok = objectState{kind: kindHttpRouter, routerID: p.objectKey(obj)}, true
				}
			}
		}
		if !ok {
			continue
		}
		prev := p.objs[obj]
		if prev == nil || *prev != st {
			p.setState(obj, st)
			changed = true
		}
		if rhs != nil {
			if rhsObj := p.objectOf(pkg, rhs); rhsObj != nil {
				for _, extra := range p.extraRouters[rhsObj] {
					if p.bindRouterState(obj, extra) {
						changed = true
					}
				}
			}
			if p.bindExtraCallStates(obj, rhs) {
				changed = true
			}
		}
	}
	return changed
}

func (p *Program) stateFromExpr(pkg *packages.Package, expr ast.Expr) (objectState, bool) {
	switch e := expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, e); obj != nil {
			if st := p.objs[obj]; st != nil {
				return *st, true
			}
		}
		if t := p.typeOf(pkg, e); t != nil {
			switch {
			case isMuxRouter(t):
				return objectState{kind: kindRouter}, true
			case isMuxRoute(t):
				return objectState{kind: kindRoute}, true
			case isServeMux(t):
				return objectState{kind: kindServeMux, muxID: p.serveMuxKey(pkg, e)}, true
			case isGinRouter(t):
				return objectState{kind: kindGin}, true
			case isChiRouter(t):
				return objectState{kind: kindChi}, true
			case isHttpRouter(t):
				return objectState{kind: kindHttpRouter}, true
			}
		}
	case *ast.UnaryExpr:
		return p.stateFromExpr(pkg, e.X)
	case *ast.ParenExpr:
		return p.stateFromExpr(pkg, e.X)
	case *ast.CallExpr:
		return p.stateFromCall(pkg, e)
	case *ast.CompositeLit:
		t := p.typeOf(pkg, e)
		if t == nil && e.Type != nil {
			t = p.typeOf(pkg, e.Type)
		}
		if isHttpRouter(t) {
			return objectState{kind: kindHttpRouter, routerID: p.posKey(e.Pos())}, true
		}
	}
	if t := p.typeOf(pkg, expr); t != nil {
		switch {
		case isMuxRouter(t):
			return objectState{kind: kindRouter}, true
		case isMuxRoute(t):
			return objectState{kind: kindRoute}, true
		case isServeMux(t):
			return objectState{kind: kindServeMux, muxID: p.serveMuxKey(pkg, expr)}, true
		case isGinRouter(t):
			return objectState{kind: kindGin}, true
		case isChiRouter(t):
			return objectState{kind: kindChi}, true
		case isHttpRouter(t):
			return objectState{kind: kindHttpRouter}, true
		}
	}
	return objectState{}, false
}

func (p *Program) stateFromCall(pkg *packages.Package, call *ast.CallExpr) (objectState, bool) {
	sc := p.resolveCall(pkg, call)
	if st, ok := p.stateFromGinCall(pkg, call, sc); ok {
		return st, true
	}
	if st, ok := p.stateFromChiCall(pkg, call, sc); ok {
		return st, true
	}
	if st, ok := p.stateFromHttpRouterCall(pkg, call); ok {
		return st, true
	}
	switch {
	case sc.is(pkgGorillaMux, "", "NewRouter") || (sc.Name == "NewRouter" && sc.Recv == "" && (sc.RecvExpr == nil || !p.isChiPkgName(pkg, sc.RecvExpr))):
		return objectState{kind: kindRouter, routerID: p.posKey(call.Pos())}, true
	case sc.is(pkgNetHTTP, "", "NewServeMux") || sc.Name == "NewServeMux":
		return objectState{kind: kindServeMux, muxID: p.posKey(call.Pos())}, true
	case sc.Name == "Subrouter":
		recv, _ := p.stateFromExpr(pkg, sc.RecvExpr)
		prefix := templateOfState(recv)
		if prefix == "/" {
			prefix = ""
		}
		id := p.posKey(call.Pos())
		if recv.routerID != "" && recv.routerID != id {
			p.routerParent[id] = recv.routerID
		}
		return objectState{kind: kindRouter, prefix: prefix, routerID: id, unresolved: recv.unresolved}, true
	case (sc.Name == "PathPrefix" || sc.Name == "Path") && len(sc.Args) > 0 && (sc.PkgPath == pkgGorillaMux || sc.PkgPath == ""):
		// gorilla concatenates each Path/PathPrefix onto the route template
		// accumulated so far (including a parent subrouter or PathPrefix).
		key := p.gorillaCallKey(call)
		recv, _ := p.stateFromExpr(pkg, sc.RecvExpr)
		if cached, ok := p.gorillaCallState[key]; ok && recv.kind == kindRoute {
			// Reuse the first join for this call. Router.Path/PathPrefix
			// (kindRouter) recompute so a later-bound parent is not frozen.
			// The ident may already hold this call's result (self-assignment
			// on a later pass) or a later segment on the same route.
			recvTmpl := templateOfState(recv)
			cachedTmpl := templateOfState(cached)
			if recvTmpl == cachedTmpl {
				return cached, true
			}
			if prev, ok := p.gorillaCallRecv[key]; ok && (prev == recv || templateOfState(prev) == recvTmpl) {
				return cached, true
			}
			if gorillaPathExtends(cachedTmpl, recvTmpl) {
				return cached, true
			}
			if gorillaSlashOnlyDiff(cachedTmpl, recvTmpl) {
				return cached, true
			}
			delete(p.gorillaCallState, key)
			delete(p.gorillaCallRecv, key)
		}
		parent := templateOfState(recv)
		if parent == "/" {
			parent = ""
		}
		parentID := recv.routerID
		file := p.fileContaining(pkg, call.Pos())
		env := localEnvAround(pkg, file, call.Pos())
		seg, ok := p.stringValueEnv(pkg, sc.Args[0], env)
		st := objectState{kind: kindRoute, routerID: parentID, unresolved: recv.unresolved, hasPath: true}
		if !ok {
			st.unresolved = true
		} else {
			st.path = joinGorillaPaths(parent, seg)
		}
		// Cached evaluation is distinct from applying the mutation onto
		// the original receiver; indexGorillaRouteMutation does that once.
		if recv.kind == kindRoute {
			p.recordGorillaPathCall(call, recv, st)
		}
		return st, true
	case sc.Name == "NewRoute":
		if st, ok := p.stateFromExpr(pkg, sc.RecvExpr); ok {
			st.kind = kindRoute
			return st, true
		}
		return objectState{kind: kindRoute}, true
	case sc.Name == "Methods" || sc.Name == "Headers" || sc.Name == "HeadersRegexp" ||
		sc.Name == "Queries" || sc.Name == "Host" || sc.Name == "Schemes" || sc.Name == "Name" ||
		sc.Name == "MatcherFunc":
		st, ok := p.stateFromExpr(pkg, sc.RecvExpr)
		if ok {
			st.kind = kindRoute
			return st, true
		}
		if tmpl := p.templateOfExpr(pkg, sc.RecvExpr); tmpl != "" {
			return objectState{kind: kindRoute, path: tmpl}, true
		}
		return objectState{kind: kindRoute}, true
	case isMuxRouterOpt(sc.Name):
		if st, ok := p.stateFromExpr(pkg, sc.RecvExpr); ok {
			return st, true
		}
		return objectState{}, false
	}
	if st, ok := p.returnedRouterState(pkg, call); ok {
		return p.chiCallInstance(call, st), true
	}
	return objectState{}, false
}

// chiCallInstance gives each call site of a factory that returns a fresh chi
// or httprouter router its own identity. Routes and Use registered inside the
// factory stay on the prototype (the NewRouter/NewMux/httprouter.New inside it)
// and are inherited by every instance. Caller-added Use/Get/Mount on r1 then
// cannot bleed onto r2.
func (p *Program) chiCallInstance(call *ast.CallExpr, st objectState) objectState {
	if (st.kind != kindChi && st.kind != kindHttpRouter) || st.routerID == "" || call == nil {
		return st
	}
	proto := st.routerID
	seen := map[string]bool{}
	for next := p.chiPrototype[proto]; next != "" && !seen[next]; next = p.chiPrototype[next] {
		seen[next] = true
		proto = next
	}
	if p.chiFactoryProto == nil || !p.chiFactoryProto[proto] {
		return st
	}
	inst := p.posKey(call.Pos())
	if inst == "" || inst == st.routerID {
		return st
	}
	if p.chiPrototype == nil {
		p.chiPrototype = make(map[string]string)
	}
	if p.chiInstances == nil {
		p.chiInstances = make(map[string][]string)
	}
	if existing := p.chiPrototype[inst]; existing != "" {
		st.routerID = inst
		return st
	}
	p.chiPrototype[inst] = st.routerID
	found := false
	for _, id := range p.chiInstances[st.routerID] {
		if id == inst {
			found = true
			break
		}
	}
	if !found {
		p.chiInstances[st.routerID] = append(p.chiInstances[st.routerID], inst)
	}
	st.routerID = inst
	return st
}

func isMuxRouterOpt(name string) bool {
	switch name {
	case "StrictSlash", "UseEncodedPath", "SkipClean":
		return true
	default:
		return false
	}
}

// templateOfExpr is the path template already accumulated on expr.
// Empty prefix and path (a bare router) stay empty so a later segment is not
// joined onto "/".
func (p *Program) templateOfExpr(pkg *packages.Package, expr ast.Expr) string {
	st, ok := p.stateFromExpr(pkg, expr)
	if !ok {
		return ""
	}
	return templateOfState(st)
}

func templateOfState(st objectState) string {
	if st.prefix == "" {
		return st.path
	}
	if st.path == "" {
		return st.prefix
	}
	return joinPaths(st.prefix, st.path)
}

func (p *Program) indexCallArgs(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "" {
		return false
	}
	if changed := p.indexChiCallback(pkg, call, sc); changed {
		return true
	}
	if p.isResolvedFrameworkCall(pkg, sc) {
		return false
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if fn.Pkg() != nil && (fn.Pkg().Path() == pkgGorillaMux || fn.Pkg().Path() == pkgNetHTTP || fn.Pkg().Path() == pkgGin || fn.Pkg().Path() == pkgHttpRouter || isChiPkgPath(fn.Pkg().Path())) {
			return false
		}
	}
	decls := p.calleeFuncDecls(pkg, call)
	if len(decls) == 0 {
		return false
	}
	changed := false
	for _, ref := range decls {
		decl := ref.decl
		if decl == nil || decl.Type == nil || decl.Type.Params == nil {
			continue
		}
		pkg2 := ref.pkg
		if pkg2 == nil {
			pkg2 = pkg
		}
		var params []*ast.Ident
		for _, field := range decl.Type.Params.List {
			params = append(params, field.Names...)
		}
		for i, arg := range sc.Args {
			if i >= len(params) {
				break
			}
			if params[i] == nil || params[i].Name == "_" {
				continue
			}
			st, ok := p.stateFromExpr(pkg, arg)
			if !ok || !isTrackedRouter(st) {
				continue
			}
			paramObj := pkg2.TypesInfo.Defs[params[i]]
			if paramObj == nil {
				paramObj = pkg2.TypesInfo.ObjectOf(params[i])
			}
			if p.bindRouterState(paramObj, st) {
				changed = true
			}
			if argObj := p.objectOf(pkg, arg); argObj != nil {
				for _, extra := range p.extraRouters[argObj] {
					if p.bindRouterState(paramObj, extra) {
						changed = true
					}
				}
			}
			if p.bindExtraCallStates(paramObj, arg) {
				changed = true
			}
		}
	}
	return changed
}

// isResolvedFrameworkCall reports whether call is a net/http or gorilla/mux
// operation, based on the resolved package or receiver type rather than the
// method name alone.
func (p *Program) isResolvedFrameworkCall(pkg *packages.Package, sc staticCall) bool {
	if sc.PkgPath == pkgGorillaMux || sc.PkgPath == pkgNetHTTP || sc.PkgPath == pkgGin || sc.PkgPath == pkgHttpRouter || isChiPkgPath(sc.PkgPath) {
		return true
	}
	if sc.RecvExpr == nil {
		return false
	}
	t := p.typeOf(pkg, sc.RecvExpr)
	return isMuxRouter(t) || isMuxRoute(t) || isServeMux(t) || isGinRouter(t) || isChiRouter(t) || isHttpRouter(t)
}

func isTrackedRouter(st objectState) bool {
	return st.kind == kindRouter || st.kind == kindRoute || st.kind == kindGin || st.kind == kindChi || st.kind == kindHttpRouter
}

// indexGorillaRouteMutation records Path/PathPrefix applied to a *mux.Route
// variable after it was created, e.g.
//
//	rt := r.NewRoute()
//	rt.Path("/reassign")
//
// Router.Path/PathPrefix create a new *Route and must not write the template
// onto the router. Later Path/PathPrefix calls on the same route join onto
// the stored template with gorilla's rules, including an empty tpl.
//
// The joined template is stored as a path remainder when a subrouter prefix
// is already on the route, so templateOfState still joins that prefix once.
// Cached evaluation (gorillaCallState) is distinct from applying that result
// onto the original receiver. mux mutates the receiver and returns it, so
// alias := rt.Path("/x") still changes rt. Each call is applied once
// (gorillaMutApplied). Self-assignment already wrote the result via setState;
// a later Path/PathPrefix on the same ident is left in place.
func (p *Program) indexGorillaRouteMutation(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if sc.Name != "Path" && sc.Name != "PathPrefix" {
		return false
	}
	if sc.PkgPath != "" && sc.PkgPath != pkgGorillaMux {
		return false
	}
	if sc.RecvExpr == nil {
		return false
	}
	if len(sc.Args) == 0 {
		return false
	}
	key := p.gorillaCallKey(call)
	if key != "" && p.gorillaMutApplied[key] {
		return false
	}
	obj := p.gorillaRouteRecvObj(pkg, call)
	if obj == nil {
		return false
	}
	cur := p.objs[obj]
	if cur == nil || cur.kind != kindRoute {
		return false
	}
	file := p.fileContaining(pkg, call.Pos())
	env := localEnvAround(pkg, file, call.Pos())
	seg, segOK := p.stringValueEnv(pkg, sc.Args[0], env)
	if !segOK {
		return false
	}
	recvSnap := *cur
	if key != "" {
		if prev, ok := p.gorillaCallRecv[key]; ok {
			recvSnap = prev
		}
	}
	st, ok := p.stateFromCall(pkg, call)
	if !ok {
		st = objectState{
			kind:       kindRoute,
			path:       joinGorillaPaths(templateOfState(recvSnap), seg),
			routerID:   recvSnap.routerID,
			unresolved: recvSnap.unresolved,
			hasPath:    true,
		}
	}
	p.recordGorillaPathCall(call, recvSnap, st)
	p.markGorillaMutApplied(obj, key)
	joined := templateOfState(st)
	curTmpl := templateOfState(*cur)
	if gorillaPathExtends(joined, curTmpl) && curTmpl != joined {
		if cur.hasPath {
			return false
		}
		cur.hasPath = true
		if p.gorillaPathMutated != nil {
			p.gorillaPathMutated[obj] = true
		}
		return true
	}
	if gorillaSlashOnlyDiff(curTmpl, joined) && cur.hasPath {
		if templateOfState(recvSnap) != curTmpl {
			// Outer Path/PathPrefix already changed only the trailing slash
			// (Path("") or Path("/")). Keep that result; do not reapply the
			// inner PathPrefix snapshot.
			return false
		}
	}
	changed := applyGorillaJoinedPath(cur, joined)
	if changed && p.gorillaPathMutated != nil {
		p.gorillaPathMutated[obj] = true
	}
	return changed
}

func (p *Program) rememberGorillaInit(obj types.Object, st objectState) {
	if p.gorillaInit == nil || obj == nil {
		return
	}
	if tmpl := templateOfState(st); tmpl != "" {
		p.gorillaInit[obj] = tmpl
	}
}

func (p *Program) clearGorillaRouteMutations(obj types.Object) {
	if p.gorillaMutKeys != nil {
		for _, key := range p.gorillaMutKeys[obj] {
			delete(p.gorillaCallState, key)
			delete(p.gorillaCallRecv, key)
			if p.gorillaMutApplied != nil {
				delete(p.gorillaMutApplied, key)
			}
		}
		delete(p.gorillaMutKeys, obj)
	}
	if p.gorillaPathMutated != nil {
		delete(p.gorillaPathMutated, obj)
	}
}

// applyGorillaJoinedPath writes a gorilla-joined template onto cur. An
// inherited subrouter prefix stays on cur.prefix; path holds only the
// remainder. Path("") that trims a trailing slash stored on prefix updates
// the prefix itself.
func applyGorillaJoinedPath(cur *objectState, joined string) bool {
	changed := !cur.hasPath
	cur.hasPath = true
	if cur.prefix == "" {
		if cur.path == joined {
			return changed
		}
		cur.path = joined
		return true
	}
	rest := gorillaPathAfterPrefix(cur.prefix, joined)
	if rest == "" && joined != cur.prefix {
		cur.prefix = joined
		cur.path = ""
		return true
	}
	if cur.path == rest {
		return changed
	}
	cur.path = rest
	return true
}

func (p *Program) recordGorillaPathCall(call *ast.CallExpr, recv, st objectState) {
	if call == nil || p.gorillaCallState == nil {
		return
	}
	key := p.gorillaCallKey(call)
	if key == "" {
		return
	}
	if _, ok := p.gorillaCallState[key]; ok {
		return
	}
	p.gorillaCallState[key] = st
	p.gorillaCallRecv[key] = recv
}

func (p *Program) markGorillaMutApplied(obj types.Object, key string) {
	if key == "" {
		return
	}
	if p.gorillaMutApplied != nil {
		p.gorillaMutApplied[key] = true
	}
	if obj == nil || p.gorillaMutKeys == nil {
		return
	}
	for _, k := range p.gorillaMutKeys[obj] {
		if k == key {
			return
		}
	}
	p.gorillaMutKeys[obj] = append(p.gorillaMutKeys[obj], key)
}

// gorillaRouteRecvObj is the *mux.Route ident Path/PathPrefix mutates.
// Path, PathPrefix, Methods, and similar return the same *Route; Subrouter
// and NewRoute create a new object, so the walk stops there.
func (p *Program) gorillaRouteRecvObj(pkg *packages.Package, call *ast.CallExpr) types.Object {
	if call == nil {
		return nil
	}
	sc := p.resolveCall(pkg, call)
	expr := unparen(sc.RecvExpr)
	for expr != nil {
		if obj := p.objectOf(pkg, expr); obj != nil {
			return obj
		}
		inner := unwrapCall(expr)
		if inner == nil {
			return nil
		}
		innerSc := p.resolveCall(pkg, inner)
		if !gorillaPreservesRoute(innerSc.Name) {
			return nil
		}
		expr = unparen(innerSc.RecvExpr)
	}
	return nil
}

func gorillaPreservesRoute(name string) bool {
	if name == "Subrouter" || name == "NewRoute" {
		return false
	}
	if isMuxChainName(name) {
		return true
	}
	return isMuxRouterOpt(name)
}

// gorillaPathExtends reports whether later is earlier or a gorilla join of
// earlier with additional path segments. A trailing-slash-only difference
// (Path("") trimming /trim/ to /trim) is not an extension.
func gorillaPathExtends(earlier, later string) bool {
	if later == earlier {
		return true
	}
	if earlier == "" {
		return later != "" && later != "/"
	}
	rest := gorillaPathAfterPrefix(earlier, later)
	return rest != "" && rest != "/" && rest != later
}

func gorillaSlashOnlyDiff(a, b string) bool {
	if a == b {
		return false
	}
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/")
}

// gorillaCallKey identifies a Path/PathPrefix CallExpr. CallExpr.Pos() is the
// leftmost identifier, so r.PathPrefix("/api").Path("/x") would collide;
// Lparen is unique per call.
func (p *Program) gorillaCallKey(call *ast.CallExpr) string {
	if call == nil {
		return ""
	}
	if call.Lparen.IsValid() {
		return p.posKey(call.Lparen)
	}
	return p.posKey(call.Pos())
}

// gorillaRecvBeforeInChainPath returns the receiver state from before a
// Path/PathPrefix in call's chain mutated the chain-root ident. Extraction
// joins that snapshot with the chain's Path argument so the mutation is not
// applied twice.
func (p *Program) gorillaRecvBeforeInChainPath(pkg *packages.Package, call *ast.CallExpr) (objectState, bool) {
	if p.gorillaCallRecv == nil || call == nil {
		return objectState{}, false
	}
	pathCall := p.gorillaPathCallOnRootIdent(pkg, call)
	if pathCall == nil {
		return objectState{}, false
	}
	st, ok := p.gorillaCallRecv[p.gorillaCallKey(pathCall)]
	return st, ok
}

// gorillaPathCallOnRootIdent returns the Path/PathPrefix in the chain closest
// to the root whose receiver is the same ident as muxChainRoot.
func (p *Program) gorillaPathCallOnRootIdent(pkg *packages.Package, expr ast.Expr) *ast.CallExpr {
	rootObj := p.objectOf(pkg, p.muxChainRoot(pkg, expr))
	if rootObj == nil {
		return nil
	}
	var found *ast.CallExpr
	for expr != nil {
		c := unwrapCall(expr)
		if c == nil {
			break
		}
		sc := p.resolveCall(pkg, c)
		if (sc.Name == "Path" || sc.Name == "PathPrefix") && (sc.PkgPath == "" || sc.PkgPath == pkgGorillaMux) {
			if p.objectOf(pkg, unparen(sc.RecvExpr)) == rootObj {
				found = c
			}
		}
		if sc.RecvExpr == nil {
			break
		}
		expr = unparen(sc.RecvExpr)
	}
	return found
}

func (p *Program) bindRouterState(obj types.Object, st objectState) bool {
	if obj == nil {
		return false
	}
	cur := p.objs[obj]
	if cur == nil {
		p.setState(obj, st)
		return true
	}
	if sameRouterState(*cur, st) {
		return false
	}
	changed := false
	if cur.kind == kindUnknown && st.kind != kindUnknown {
		cur.kind = st.kind
		changed = true
	}
	if cur.prefix == "" && st.prefix != "" {
		cur.prefix = st.prefix
		changed = true
	}
	if cur.path == "" && st.path != "" {
		cur.path = st.path
		changed = true
	}
	if cur.routerID == "" && st.routerID != "" {
		cur.routerID = st.routerID
		changed = true
	}
	if cur.unresolved && !st.unresolved {
		cur.unresolved = false
		if st.prefix != "" {
			cur.prefix = st.prefix
		}
		if st.path != "" {
			cur.path = st.path
		}
		if st.hasPath {
			cur.hasPath = true
		}
		changed = true
	}
	if !cur.hasPath && st.hasPath {
		cur.hasPath = true
		changed = true
	}
	if sameRouterState(*cur, st) {
		return changed
	}
	for _, ex := range p.extraRouters[obj] {
		if sameRouterState(ex, st) {
			return changed
		}
	}
	p.extraRouters[obj] = append(p.extraRouters[obj], st)
	return true
}

func sameRouterState(a, b objectState) bool {
	return templateOfState(a) == templateOfState(b) && a.routerID == b.routerID && a.kind == b.kind && a.unresolved == b.unresolved && a.hasPath == b.hasPath
}

func (p *Program) bindExtraCallStates(obj types.Object, expr ast.Expr) bool {
	if obj == nil || expr == nil {
		return false
	}
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || p.extraCallStates == nil {
		return false
	}
	changed := false
	for _, extra := range p.extraCallStates[p.posKey(call.Pos())] {
		if p.bindRouterState(obj, extra) {
			changed = true
		}
	}
	return changed
}

func (p *Program) returnedRouterState(pkg *packages.Package, call *ast.CallExpr) (objectState, bool) {
	results := p.returnedRouterStates(pkg, call)
	var last objectState
	found := false
	for _, sts := range results {
		for _, st := range sts {
			last = st
			found = true
		}
	}
	return last, found
}

func hasRouterResults(results [][]objectState) bool {
	for _, sts := range results {
		if len(sts) > 0 {
			return true
		}
	}
	return false
}

// returnedRouterStates inspects a user router factory and returns the router
// state found at each result index across return statements. Recursive
// re-entry into the same factory is ignored so a factory that calls itself
// cannot overflow the stack; non-recursive return paths are still collected.
func (p *Program) returnedRouterStates(pkg *packages.Package, call *ast.CallExpr) [][]objectState {
	return p.inspectReturnedRouters(pkg, call, funcReturnsRouter)
}

func (p *Program) returnedChiHandlerStates(pkg *packages.Package, call *ast.CallExpr) [][]objectState {
	return p.inspectReturnedRouters(pkg, call, funcReturnsHTTPHandler)
}

func funcReturnsHTTPHandler(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Results() == nil {
		return false
	}
	for i := 0; i < sig.Results().Len(); i++ {
		if isHTTPHandlerType(sig.Results().At(i).Type()) {
			return true
		}
	}
	return false
}

func (p *Program) inspectReturnedRouters(pkg *packages.Package, call *ast.CallExpr, allow func(*types.Func) bool) [][]objectState {
	sc := p.resolveCall(pkg, call)
	if sc.PkgPath == pkgGorillaMux || sc.PkgPath == pkgNetHTTP || sc.PkgPath == pkgGin || sc.PkgPath == pkgHttpRouter || isChiPkgPath(sc.PkgPath) {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, ok := obj.(*types.Func)
	if !ok || allow == nil || !allow(fn) {
		return nil
	}
	if p.inspectingFactories[fn] {
		return nil
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return nil
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	if p.inspectingFactories == nil {
		p.inspectingFactories = make(map[types.Object]bool)
	}
	p.inspectingFactories[fn] = true
	defer delete(p.inspectingFactories, fn)

	n := 0
	if sig, ok := fn.Type().(*types.Signature); ok && sig.Results() != nil {
		n = sig.Results().Len()
	}
	if n == 0 {
		return nil
	}
	out := make([][]objectState, n)
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		ret, ok := node.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		for i, r := range ret.Results {
			if i >= n {
				break
			}
			if !p.safeRouterReturn(pkg2, r) {
				if call, ok := unparen(r).(*ast.CallExpr); ok {
					p.mergeReturnedRouterIndex(&out[i], p.inspectReturnedRouters(pkg2, call, allow))
				}
				continue
			}
			st, ok := p.stateFromExpr(pkg2, r)
			if !ok || !isTrackedRouter(st) {
				if call, ok := unparen(r).(*ast.CallExpr); ok {
					p.mergeReturnedRouterIndex(&out[i], p.inspectReturnedRouters(pkg2, call, allow))
				}
				continue
			}
			p.appendUniqueRouter(&out[i], st)
			if (st.kind == kindChi || st.kind == kindHttpRouter) && st.routerID != "" && p.chiExprCreatedIn(pkg2, r, decl) {
				if p.chiFactoryProto == nil {
					p.chiFactoryProto = make(map[string]bool)
				}
				p.chiFactoryProto[st.routerID] = true
			}
		}
		return true
	})
	return out
}

// chiExprCreatedIn reports whether expr names a chi router constructed in
// decl (a local NewRouter/Route/Group/With), not a package-level binding.
func (p *Program) chiExprCreatedIn(pkg *packages.Package, expr ast.Expr, decl *ast.FuncDecl) bool {
	if decl == nil || decl.Body == nil || expr == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		obj := p.objectOf(pkg, e)
		if obj == nil || !obj.Pos().IsValid() {
			return false
		}
		return decl.Body.Pos() <= obj.Pos() && obj.Pos() < decl.Body.End()
	case *ast.CallExpr:
		if p.isHttpRouterNew(pkg, e) {
			return true
		}
		sc := p.resolveCall(pkg, e)
		switch sc.Name {
		case "NewRouter", "NewMux":
			return p.isChiFactoryCall(pkg, e)
		case "With", "Group", "Route":
			// A subrouter is a fresh mux only when its receiver was
			// constructed in this factory. r.Route on a parameter mounts
			// onto the caller's router and must not be cloned.
			if sc.RecvExpr == nil {
				return false
			}
			return p.chiExprCreatedIn(pkg, sc.RecvExpr, decl)
		default:
			return false
		}
	default:
		return decl.Body.Pos() <= expr.Pos() && expr.Pos() < decl.Body.End()
	}
}

func (p *Program) mergeReturnedRouterIndex(dst *[]objectState, nested [][]objectState) {
	if dst == nil {
		return
	}
	for _, sts := range nested {
		for _, st := range sts {
			if isTrackedRouter(st) {
				p.appendUniqueRouter(dst, st)
			}
		}
	}
}

func (p *Program) appendUniqueRouter(dst *[]objectState, st objectState) {
	if dst == nil {
		return
	}
	for _, ex := range *dst {
		if sameRouterState(ex, st) {
			return
		}
	}
	*dst = append(*dst, st)
}

func (p *Program) safeRouterReturn(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return true
	case *ast.CallExpr:
		sc := p.resolveCall(pkg, e)
		if isMuxChainName(sc.Name) || isMuxRouterOpt(sc.Name) || sc.Name == "NewRouter" {
			return true
		}
		if p.isGinFactoryCall(pkg, e) {
			return true
		}
		if p.isChiFactoryCall(pkg, e) {
			return true
		}
		if p.isHttpRouterNew(pkg, e) {
			return true
		}
		obj := p.objectOf(pkg, e.Fun)
		if fn, ok := obj.(*types.Func); ok && funcReturnsRouter(fn) {
			return true
		}
		return false
	default:
		return true
	}
}

func funcReturnsRouter(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Results() == nil {
		return false
	}
	for i := 0; i < sig.Results().Len(); i++ {
		t := sig.Results().At(i).Type()
		if isMuxRouter(t) || isGinRouter(t) || isChiRouter(t) || isHttpRouter(t) {
			return true
		}
	}
	return false
}

const defaultServeMuxKey = "net/http.DefaultServeMux"

func (p *Program) objectKey(obj types.Object) string {
	if obj == nil {
		return ""
	}
	pkgPath := ""
	if obj.Pkg() != nil {
		pkgPath = obj.Pkg().Path()
	}
	return fmt.Sprintf("%s.%s#%d", pkgPath, obj.Name(), int(obj.Pos()))
}

func (p *Program) posKey(pos token.Pos) string {
	if !pos.IsValid() || p.fset == nil {
		return ""
	}
	fp := p.fset.Position(pos)
	return fmt.Sprintf("%s:%d", fp.Filename, fp.Offset)
}

// serveMuxKey is a stable identity for a ServeMux expression. Aliases such as
// `sub := api` share the muxID stored on objectState so mounts still match.
func (p *Program) serveMuxKey(pkg *packages.Package, expr ast.Expr) string {
	expr = unparen(expr)
	if expr == nil {
		return ""
	}
	if obj := p.objectOf(pkg, expr); obj != nil {
		if obj.Pkg() != nil && obj.Pkg().Path() == pkgNetHTTP && obj.Name() == "DefaultServeMux" {
			return defaultServeMuxKey
		}
		if st := p.objs[obj]; st != nil && st.kind == kindServeMux && st.muxID != "" {
			return st.muxID
		}
		if isServeMux(obj.Type()) {
			return p.objectKey(obj)
		}
	}
	if t := p.typeOf(pkg, expr); isServeMux(t) {
		if call, ok := expr.(*ast.CallExpr); ok {
			return p.posKey(call.Pos())
		}
		return p.posKey(expr.Pos())
	}
	return ""
}
