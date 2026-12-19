package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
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
}

type objectState struct {
	kind   objKind
	prefix string
	path   string
	// muxID is a stable identity for a *http.ServeMux, copied across aliases
	// (api := mux) so sub-mux mounts can be joined onto the right registrations.
	muxID string
}

type objKind int

const (
	kindUnknown objKind = iota
	kindRouter
	kindRoute
	kindServeMux
)

// Options control extraction.
type Options struct {
	// Engine selects which detectors to run: "auto" (default), "stdlib", or "gorilla".
	Engine string
	// IncludeTests includes *_test.go files when loading packages.
	IncludeTests bool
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
	restoreGo := pinGoCommand()
	defer restoreGo()

	// When loading multiple roots, pass absolute patterns so Dir is only a default.
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("loading packages: %w", err)
	}

	p := &Program{
		fset:  token.NewFileSet(),
		roots: roots,
		objs:  make(map[types.Object]*objectState),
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
	if len(p.pkgs) == 0 {
		var b strings.Builder
		for _, e := range p.loadErrors {
			fmt.Fprintf(&b, "\n  %s", e)
		}
		if b.Len() == 0 {
			return nil, fmt.Errorf("no Go packages found in %s", strings.Join(paths, ", "))
		}
		return nil, fmt.Errorf("no type-checkable Go packages found in %s:%s", strings.Join(paths, ", "), b.String())
	}

	p.indexObjects()
	return p, nil
}

// pinGoCommand points this process at the Go toolchain that compiled it and
// sets GOTOOLCHAIN=local. The returned function restores the previous
// environment and must be called.
//
// go/packages runs `exec.Command("go")`, which resolves the binary with
// LookPath against the process PATH. Config.Env is applied only after that
// lookup, so PATH has to change on the process itself.
func pinGoCommand() func() {
	goPinMu.Lock()
	goroot := compiledGOROOT()
	goBin := filepath.Join(goroot, "bin", "go")
	if goroot == "" {
		goPinMu.Unlock()
		return func() {}
	}
	if st, err := os.Stat(goBin); err != nil || st.IsDir() {
		goPinMu.Unlock()
		return func() {}
	}

	bin := filepath.Join(goroot, "bin")
	oldPath, hadPath := os.LookupEnv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	oldTC, hadTC := os.LookupEnv("GOTOOLCHAIN")

	path := bin
	if hadPath && oldPath != "" {
		path = bin + string(os.PathListSeparator) + oldPath
	}
	_ = os.Setenv("PATH", path)
	_ = os.Setenv("GOROOT", goroot)
	_ = os.Setenv("GOTOOLCHAIN", "local")

	return func() {
		restoreEnv("PATH", oldPath, hadPath)
		restoreEnv("GOROOT", oldRoot, hadRoot)
		restoreEnv("GOTOOLCHAIN", oldTC, hadTC)
		goPinMu.Unlock()
	}
}

func restoreEnv(key, val string, had bool) {
	if had {
		_ = os.Setenv(key, val)
		return
	}
	_ = os.Unsetenv(key)
}

var goPinMu sync.Mutex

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
			// testdata is ignored by go list ./... so load it as the package itself.
			if isTestdataPath(abs) {
				patterns = append(patterns, abs)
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
	return p.pkgs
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
	switch e := expr.(type) {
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
		return
	}
	if st.kind != kindUnknown {
		cur.kind = st.kind
	}
	if st.prefix != "" {
		cur.prefix = st.prefix
	}
	if st.path != "" {
		cur.path = st.path
	}
	if st.muxID != "" {
		cur.muxID = st.muxID
	}
}

func (p *Program) indexObjects() {
	// Multiple passes so assignments like
	//   api := r.PathPrefix("/api")
	//   sub := api.Subrouter()
	// see the earlier binding.
	for range 4 {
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
	}
	return changed
}

func (p *Program) indexValueSpec(pkg *packages.Package, spec *ast.ValueSpec) bool {
	changed := false
	for i, name := range spec.Names {
		obj := pkg.TypesInfo.ObjectOf(name)
		if obj == nil {
			continue
		}
		var st objectState
		var ok bool
		if i < len(spec.Values) {
			st, ok = p.stateFromExpr(pkg, spec.Values[i])
		}
		if !ok {
			if t := p.typeOf(pkg, name); t != nil {
				switch {
				case isMuxRouter(t):
					st, ok = objectState{kind: kindRouter}, true
				case isServeMux(t):
					st, ok = objectState{kind: kindServeMux, muxID: p.objectKey(obj)}, true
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
			}
		}
	case *ast.UnaryExpr:
		return p.stateFromExpr(pkg, e.X)
	case *ast.ParenExpr:
		return p.stateFromExpr(pkg, e.X)
	case *ast.CallExpr:
		return p.stateFromCall(pkg, e)
	}
	if t := p.typeOf(pkg, expr); t != nil {
		switch {
		case isMuxRouter(t):
			return objectState{kind: kindRouter}, true
		case isMuxRoute(t):
			return objectState{kind: kindRoute}, true
		case isServeMux(t):
			return objectState{kind: kindServeMux, muxID: p.serveMuxKey(pkg, expr)}, true
		}
	}
	return objectState{}, false
}

func (p *Program) stateFromCall(pkg *packages.Package, call *ast.CallExpr) (objectState, bool) {
	sc := p.resolveCall(pkg, call)
	switch {
	case sc.is(pkgGorillaMux, "", "NewRouter") || (sc.Name == "NewRouter" && sc.Recv == ""):
		return objectState{kind: kindRouter}, true
	case sc.is(pkgNetHTTP, "", "NewServeMux") || sc.Name == "NewServeMux":
		return objectState{kind: kindServeMux, muxID: p.posKey(call.Pos())}, true
	case sc.Name == "Subrouter":
		prefix := p.templateOfExpr(pkg, sc.RecvExpr)
		if prefix == "/" {
			prefix = ""
		}
		return objectState{kind: kindRouter, prefix: prefix}, true
	case (sc.Name == "PathPrefix" || sc.Name == "Path") && len(sc.Args) > 0:
		// gorilla concatenates each Path/PathPrefix onto the route template
		// accumulated so far (including a parent subrouter or PathPrefix).
		parent := p.templateOfExpr(pkg, sc.RecvExpr)
		if parent == "/" {
			parent = ""
		}
		seg, ok := p.stringValue(pkg, sc.Args[0])
		if !ok || seg == "" {
			if parent == "" {
				return objectState{kind: kindRoute}, true
			}
			return objectState{kind: kindRoute, path: parent}, true
		}
		return objectState{kind: kindRoute, path: joinPaths(parent, seg)}, true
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
	}
	return objectState{}, false
}

// templateOfExpr is the path template already accumulated on expr.
// Empty prefix and path (a bare router) stay empty so a later segment is not
// joined onto "/".
func (p *Program) templateOfExpr(pkg *packages.Package, expr ast.Expr) string {
	st, ok := p.stateFromExpr(pkg, expr)
	if !ok || (st.prefix == "" && st.path == "") {
		return ""
	}
	return joinPaths(st.prefix, st.path)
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
