package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	maxDepFiles       = 32
	maxDepFileBytes   = 256 * 1024
	maxDepHelperDepth = 4
)

type depPackage struct {
	path   string
	files  []*ast.File
	funcs  map[string]*ast.FuncDecl
	consts map[string]string
	failed bool
	// onPathHeaders are canonical header names observed on the executed
	// request path of the current extractFunc walk. Unused function-literal
	// bodies still contribute documented params but not this set.
	onPathHeaders []string
	skipOnPath    int
}

type depFnResult struct {
	params        []Param
	onPathHeaders []string
}

// depTrack records which variables of a dependency helper hold request-derived
// values. Variables are keyed by their parser-resolved *ast.Object so a
// shadowed inner declaration never shares state with an outer variable of the
// same name. Unresolved identifiers fall back to a name key.
type depTrack struct {
	req    map[any]bool
	url    map[any]bool
	query  map[any]bool
	header map[any]bool
	str    map[any]string
}

func skipDepPkgPath(path string) bool {
	if path == "" || isStdlibPkgPath(path) {
		return true
	}
	switch path {
	case pkgGin, pkgGorillaMux, pkgHttpRouter:
		return true
	}
	if isChiPkgPath(path) {
		return true
	}
	if strings.HasPrefix(path, pkgGin+"/") ||
		strings.HasPrefix(path, pkgGorillaMux+"/") ||
		strings.HasPrefix(path, pkgHttpRouter+"/") {
		return true
	}
	return false
}

func isStdlibPkgPath(path string) bool {
	if path == "" {
		return true
	}
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func (p *Program) isLoadedPkgPath(path string) bool {
	for _, pkg := range p.pkgs {
		if pkg != nil && pkg.PkgPath == path {
			return true
		}
	}
	return false
}

func (in *inspector) followDepParams(call *ast.CallExpr, sc staticCall) {
	if in == nil || in.p == nil || call == nil {
		return
	}
	if sc.PkgPath == "" || skipDepPkgPath(sc.PkgPath) || in.p.isLoadedPkgPath(sc.PkgPath) {
		return
	}
	if !in.callPassesDepSource(sc) {
		return
	}
	kinds := in.depArgKinds(call, sc)
	if !depKindsTracked(kinds) {
		return
	}
	params, onPath := in.p.depCallParams(in.pkg, sc, kinds)
	// Documented dependency params stay; only executed reads contribute
	// to security-inference provenance.
	in.params = mergeParams(in.params, params)
	in.onPathHeaders = mergeHeaderNames(in.onPathHeaders, onPath)
}

// callPassesDepSource reports whether a call passes a request, URL, query,
// or request-header value, any of which a dependency helper may read.
func (in *inspector) callPassesDepSource(sc staticCall) bool {
	if in.callPassesTrackedQuerySource(sc) {
		return true
	}
	if in.isPassedRequestHeader(sc.RecvExpr) {
		return true
	}
	for _, a := range sc.Args {
		if in.isPassedRequestHeader(a) {
			return true
		}
	}
	return false
}

// isPassedRequestHeader matches r.Header or gin c.Request.Header.
func (in *inspector) isPassedRequestHeader(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	return in.isRequestHeader(expr)
}

func depKindsTracked(kinds []byte) bool {
	for _, k := range kinds {
		if k == 'R' || k == 'U' || k == 'Q' || k == 'H' {
			return true
		}
	}
	return false
}

func (in *inspector) depArgKinds(call *ast.CallExpr, sc staticCall) []byte {
	offset := in.methodExprArgOffset(call)
	mapped := sc.Args
	if offset > 0 && offset <= len(mapped) {
		mapped = mapped[offset:]
	}
	out := make([]byte, len(mapped))
	for i, a := range mapped {
		switch {
		case in.isQueryValues(a):
			out[i] = 'Q'
		case in.isTrackedURL(a):
			out[i] = 'U'
		case in.isTrackedRequest(a):
			out[i] = 'R'
		case in.isPassedRequestHeader(a):
			out[i] = 'H'
		default:
			out[i] = '-'
		}
	}
	return out
}

func depFnCacheKey(pkgPath, recv, name string, kinds []byte) string {
	var b strings.Builder
	b.WriteString(pkgPath)
	b.WriteByte('\x00')
	b.WriteString(recv)
	b.WriteByte('\x00')
	b.WriteString(name)
	b.WriteByte('\x00')
	b.Write(kinds)
	return b.String()
}

func (p *Program) depCallParams(from *packages.Package, sc staticCall, kinds []byte) ([]Param, []string) {
	if p.depFnParams == nil {
		p.depFnParams = map[string]depFnResult{}
	}
	key := depFnCacheKey(sc.PkgPath, sc.Recv, sc.Name, kinds)
	if cached, ok := p.depFnParams[key]; ok {
		return cached.params, cached.onPathHeaders
	}
	dp := p.loadDepPackage(sc.PkgPath, from)
	if dp == nil || dp.failed {
		p.depFnParams[key] = depFnResult{}
		return nil, nil
	}
	fd := dp.findFunc(sc.Recv, sc.Name)
	if fd == nil {
		p.depFnParams[key] = depFnResult{}
		return nil, nil
	}
	savedHeaders, savedSkip := dp.onPathHeaders, dp.skipOnPath
	dp.onPathHeaders = nil
	dp.skipOnPath = 0
	params := dp.extractFunc(fd, kinds, nil, nil, 0)
	onPath := dp.onPathHeaders
	dp.onPathHeaders = savedHeaders
	dp.skipOnPath = savedSkip
	p.depFnParams[key] = depFnResult{params: params, onPathHeaders: onPath}
	return params, onPath
}

func (p *Program) loadDepPackage(pkgPath string, from *packages.Package) *depPackage {
	if p.depPkgs == nil {
		p.depPkgs = map[string]*depPackage{}
	}
	if dp, ok := p.depPkgs[pkgPath]; ok {
		return dp
	}
	dp := &depPackage{path: pkgPath, funcs: map[string]*ast.FuncDecl{}, consts: map[string]string{}}
	files := p.depSourceFiles(pkgPath, from)
	if len(files) == 0 {
		dp.failed = true
		p.depPkgs[pkgPath] = dp
		return dp
	}
	fset := token.NewFileSet()
	for _, path := range files {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil || f == nil {
			continue
		}
		dp.files = append(dp.files, f)
	}
	if len(dp.files) == 0 {
		dp.failed = true
		p.depPkgs[pkgPath] = dp
		return dp
	}
	dp.index()
	p.depPkgs[pkgPath] = dp
	return dp
}

func (p *Program) depSourceFiles(pkgPath string, from *packages.Package) []string {
	imp := p.importPkg(pkgPath, from)
	if imp != nil {
		files := filterDepGoFiles(imp.GoFiles)
		if len(files) == 0 {
			files = filterDepGoFiles(imp.CompiledGoFiles)
		}
		if len(files) > 0 {
			return boundDepFiles(files)
		}
		if dir := depModuleDir(imp, pkgPath); dir != "" {
			return boundDepFiles(listDepGoFiles(dir))
		}
	}
	return nil
}

func (p *Program) importPkg(pkgPath string, from *packages.Package) *packages.Package {
	if from != nil && from.Imports != nil {
		if imp := from.Imports[pkgPath]; imp != nil {
			return imp
		}
	}
	for _, pkg := range p.pkgs {
		if pkg == nil || pkg.Imports == nil {
			continue
		}
		if imp := pkg.Imports[pkgPath]; imp != nil {
			return imp
		}
	}
	return nil
}

func depModuleDir(imp *packages.Package, pkgPath string) string {
	if imp == nil || imp.Module == nil || imp.Module.Dir == "" || imp.Module.Path == "" {
		return ""
	}
	modPath := imp.Module.Path
	if pkgPath != modPath && !strings.HasPrefix(pkgPath, modPath+"/") {
		return ""
	}
	rel := strings.TrimPrefix(pkgPath, modPath)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return imp.Module.Dir
	}
	return filepath.Join(imp.Module.Dir, filepath.FromSlash(rel))
}

func filterDepGoFiles(files []string) []string {
	var out []string
	for _, f := range files {
		if !isDepGoFileName(f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func isDepGoFileName(path string) bool {
	base := filepath.Base(path)
	if !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") {
		return false
	}
	return true
}

func listDepGoFiles(dir string) []string {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() || !isDepGoFileName(e.Name()) {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out
}

func boundDepFiles(files []string) []string {
	if len(files) > maxDepFiles {
		files = files[:maxDepFiles]
	}
	var out []string
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil || info.IsDir() || info.Size() > maxDepFileBytes {
			continue
		}
		out = append(out, f)
	}
	return out
}

func (d *depPackage) index() {
	for _, f := range d.files {
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Name == nil {
				continue
			}
			d.funcs[d.funcKey(fd)] = fd
			if fd.Recv == nil {
				d.funcs[fd.Name.Name] = fd
			}
		}
	}
	for range 8 {
		changed := false
		for _, f := range d.files {
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if name == nil || name.Name == "" || name.Name == "_" {
							continue
						}
						var rhs ast.Expr
						if len(vs.Values) == 1 {
							rhs = vs.Values[0]
						} else if i < len(vs.Values) {
							rhs = vs.Values[i]
						} else {
							continue
						}
						s, ok := d.evalString(rhs, nil)
						if !ok {
							continue
						}
						if d.consts[name.Name] != s {
							d.consts[name.Name] = s
							changed = true
						}
					}
				}
			}
		}
		if !changed {
			break
		}
	}
}

func (d *depPackage) funcKey(fd *ast.FuncDecl) string {
	if fd == nil || fd.Name == nil {
		return ""
	}
	recv := depRecvTypeName(fd)
	if recv == "" {
		return fd.Name.Name
	}
	return recv + "." + fd.Name.Name
}

func depRecvTypeName(fd *ast.FuncDecl) string {
	if fd == nil || fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	return depTypeName(fd.Recv.List[0].Type)
}

func depTypeName(expr ast.Expr) string {
	switch t := unparen(expr).(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return depTypeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.IndexExpr:
		return depTypeName(t.X)
	case *ast.IndexListExpr:
		return depTypeName(t.X)
	}
	return ""
}

func (d *depPackage) findFunc(recv, name string) *ast.FuncDecl {
	if d == nil || name == "" {
		return nil
	}
	if recv != "" {
		if fd := d.funcs[recv+"."+name]; fd != nil {
			return fd
		}
	}
	if fd := d.funcs[name]; fd != nil && (recv == "" || depRecvTypeName(fd) == recv) {
		return fd
	}
	if recv != "" {
		return nil
	}
	var found *ast.FuncDecl
	for _, fd := range d.funcs {
		if fd != nil && fd.Name != nil && fd.Name.Name == name && fd.Recv != nil {
			if found != nil {
				return nil
			}
			found = fd
		}
	}
	return found
}

// depParamIdents lists parameter identifiers in order, with nil for unnamed
// parameters.
func depParamIdents(fd *ast.FuncDecl) []*ast.Ident {
	if fd == nil || fd.Type == nil || fd.Type.Params == nil {
		return nil
	}
	var out []*ast.Ident
	for _, f := range fd.Type.Params.List {
		if len(f.Names) == 0 {
			out = append(out, nil)
			continue
		}
		out = append(out, f.Names...)
	}
	return out
}

func depParamNames(fd *ast.FuncDecl) []string {
	if fd == nil || fd.Type == nil || fd.Type.Params == nil {
		return nil
	}
	var names []string
	for _, f := range fd.Type.Params.List {
		if len(f.Names) == 0 {
			names = append(names, "_")
			continue
		}
		for _, n := range f.Names {
			if n == nil {
				names = append(names, "_")
				continue
			}
			names = append(names, n.Name)
		}
	}
	return names
}

func (d *depPackage) extractFunc(fd *ast.FuncDecl, kinds []byte, strArgs map[string]string, visiting map[string]bool, depth int) []Param {
	if d == nil || fd == nil || fd.Body == nil || depth > maxDepHelperDepth {
		return nil
	}
	key := d.funcKey(fd)
	if visiting == nil {
		visiting = map[string]bool{}
	}
	if visiting[key] {
		return nil
	}
	visiting[key] = true
	defer delete(visiting, key)

	tr := newDepTrack()
	idents := depParamIdents(fd)
	n := len(idents)
	if len(kinds) < n {
		n = len(kinds)
	}
	for i := 0; i < n; i++ {
		key := depKey(idents[i])
		if key == nil {
			continue
		}
		switch kinds[i] {
		case 'R':
			tr.req[key] = true
		case 'U':
			tr.url[key] = true
		case 'Q':
			tr.query[key] = true
		case 'H':
			tr.header[key] = true
		}
	}
	names := depParamNames(fd)
	for i, name := range names {
		if i >= len(idents) || name == "" || name == "_" {
			continue
		}
		s, ok := strArgs[name]
		if !ok {
			continue
		}
		if key := depKey(idents[i]); key != nil {
			tr.str[key] = s
		}
	}
	return d.walkDepBlock(fd.Body, tr, visiting, depth)
}

func newDepTrack() *depTrack {
	return &depTrack{
		req:    map[any]bool{},
		url:    map[any]bool{},
		query:  map[any]bool{},
		header: map[any]bool{},
		str:    map[any]string{},
	}
}

func cloneDepBoolMap(m map[any]bool) map[any]bool {
	out := make(map[any]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (tr *depTrack) clone() *depTrack {
	if tr == nil {
		return newDepTrack()
	}
	out := &depTrack{
		req:    cloneDepBoolMap(tr.req),
		url:    cloneDepBoolMap(tr.url),
		query:  cloneDepBoolMap(tr.query),
		header: cloneDepBoolMap(tr.header),
		str:    make(map[any]string, len(tr.str)),
	}
	for k, v := range tr.str {
		out.str[k] = v
	}
	return out
}

func unionDepBoolMap(a, b map[any]bool) map[any]bool {
	out := cloneDepBoolMap(a)
	for k, v := range b {
		if v {
			out[k] = true
		}
	}
	return out
}

// joinDepTrack merges the tracking states that reach a join point from two
// branches: a variable counts as request-derived when either branch derives
// it, and a scalar binding survives only when both branches agree.
func joinDepTrack(a, b *depTrack) *depTrack {
	if a == nil {
		return b.clone()
	}
	if b == nil {
		return a.clone()
	}
	out := &depTrack{
		req:    unionDepBoolMap(a.req, b.req),
		url:    unionDepBoolMap(a.url, b.url),
		query:  unionDepBoolMap(a.query, b.query),
		header: unionDepBoolMap(a.header, b.header),
		str:    map[any]string{},
	}
	for k, va := range a.str {
		if vb, ok := b.str[k]; ok && va == vb {
			out.str[k] = va
		}
	}
	return out
}

// depKey returns the tracking key for an identifier: its resolved object when
// the parser linked one, otherwise its name.
func depKey(id *ast.Ident) any {
	if id == nil || id.Name == "" || id.Name == "_" {
		return nil
	}
	if id.Obj != nil {
		return id.Obj
	}
	return id.Name
}

func depExprKey(expr ast.Expr) any {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return depKey(id)
}

func (d *depPackage) walkDepBlock(block *ast.BlockStmt, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if block == nil {
		return nil
	}
	return d.walkDepStmts(block.List, tr, visiting, depth)
}

func (d *depPackage) walkDepStmts(stmts []ast.Stmt, tr *depTrack, visiting map[string]bool, depth int) []Param {
	var params []Param
	for _, stmt := range stmts {
		params = mergeParams(params, d.walkDepStmt(stmt, tr, visiting, depth))
	}
	return params
}

// walkDepStmt walks statements in execution order. Each branch of an if,
// switch, select, or loop starts from a copy of the incoming tracker, and the
// branch results are merged only at the join, so an assignment in one branch
// cannot affect reads in a sibling branch.
func (d *depPackage) walkDepStmt(stmt ast.Stmt, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if stmt == nil {
		return nil
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		return d.walkDepStmts(s.List, tr, visiting, depth)
	case *ast.AssignStmt:
		var params []Param
		for _, rhs := range s.Rhs {
			params = mergeParams(params, d.walkDepExpr(rhs, tr, visiting, depth))
		}
		for _, lhs := range s.Lhs {
			if idx, ok := unparen(lhs).(*ast.IndexExpr); ok {
				params = mergeParams(params, d.walkDepExpr(idx, tr, visiting, depth))
			}
		}
		d.depAssign(s, tr)
		return params
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok {
			return nil
		}
		var params []Param
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, v := range vs.Values {
				params = mergeParams(params, d.walkDepExpr(v, tr, visiting, depth))
			}
			if gd.Tok == token.VAR {
				d.depValueSpec(vs, tr)
			}
		}
		return params
	case *ast.ExprStmt:
		return d.walkDepExpr(s.X, tr, visiting, depth)
	case *ast.ReturnStmt:
		var params []Param
		for _, res := range s.Results {
			params = mergeParams(params, d.walkDepExpr(res, tr, visiting, depth))
		}
		return params
	case *ast.IfStmt:
		var params []Param
		if s.Init != nil {
			params = mergeParams(params, d.walkDepStmt(s.Init, tr, visiting, depth))
		}
		params = mergeParams(params, d.walkDepExpr(s.Cond, tr, visiting, depth))
		thenTr := tr.clone()
		params = mergeParams(params, d.walkDepBlock(s.Body, thenTr, visiting, depth))
		elseTr := tr.clone()
		params = mergeParams(params, d.walkDepStmt(s.Else, elseTr, visiting, depth))
		*tr = *joinDepTrack(thenTr, elseTr)
		return params
	case *ast.ForStmt:
		var params []Param
		if s.Init != nil {
			params = mergeParams(params, d.walkDepStmt(s.Init, tr, visiting, depth))
		}
		params = mergeParams(params, d.walkDepExpr(s.Cond, tr, visiting, depth))
		bodyTr := tr.clone()
		params = mergeParams(params, d.walkDepBlock(s.Body, bodyTr, visiting, depth))
		if s.Post != nil {
			params = mergeParams(params, d.walkDepStmt(s.Post, bodyTr, visiting, depth))
		}
		*tr = *joinDepTrack(tr, bodyTr)
		return params
	case *ast.RangeStmt:
		params := d.walkDepExpr(s.X, tr, visiting, depth)
		bodyTr := tr.clone()
		params = mergeParams(params, d.walkDepBlock(s.Body, bodyTr, visiting, depth))
		*tr = *joinDepTrack(tr, bodyTr)
		return params
	case *ast.SwitchStmt:
		var params []Param
		if s.Init != nil {
			params = mergeParams(params, d.walkDepStmt(s.Init, tr, visiting, depth))
		}
		params = mergeParams(params, d.walkDepExpr(s.Tag, tr, visiting, depth))
		return mergeParams(params, d.walkDepClauses(s.Body, tr, visiting, depth))
	case *ast.TypeSwitchStmt:
		var params []Param
		if s.Init != nil {
			params = mergeParams(params, d.walkDepStmt(s.Init, tr, visiting, depth))
		}
		params = mergeParams(params, d.walkDepStmt(s.Assign, tr, visiting, depth))
		return mergeParams(params, d.walkDepClauses(s.Body, tr, visiting, depth))
	case *ast.SelectStmt:
		return d.walkDepClauses(s.Body, tr, visiting, depth)
	case *ast.LabeledStmt:
		return d.walkDepStmt(s.Stmt, tr, visiting, depth)
	case *ast.SendStmt:
		params := d.walkDepExpr(s.Chan, tr, visiting, depth)
		return mergeParams(params, d.walkDepExpr(s.Value, tr, visiting, depth))
	case *ast.GoStmt:
		return d.walkDepExpr(s.Call, tr, visiting, depth)
	case *ast.DeferStmt:
		return d.walkDepExpr(s.Call, tr, visiting, depth)
	}
	return nil
}

// walkDepClauses walks switch/select clauses independently from the incoming
// tracker. When no default clause exists, the incoming state also reaches the
// join because no clause may run.
func (d *depPackage) walkDepClauses(body *ast.BlockStmt, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if body == nil {
		return nil
	}
	var params []Param
	var merged *depTrack
	hasDefault := false
	for _, c := range body.List {
		cc, ok := c.(*ast.CaseClause)
		if !ok {
			if comm, ok := c.(*ast.CommClause); ok {
				clTr := tr.clone()
				params = mergeParams(params, d.walkDepStmt(comm.Comm, clTr, visiting, depth))
				params = mergeParams(params, d.walkDepStmts(comm.Body, clTr, visiting, depth))
				if comm.Comm == nil {
					hasDefault = true
				}
				merged = joinOrInitDepTrack(merged, clTr)
			}
			continue
		}
		clTr := tr.clone()
		for _, e := range cc.List {
			params = mergeParams(params, d.walkDepExpr(e, clTr, visiting, depth))
		}
		params = mergeParams(params, d.walkDepStmts(cc.Body, clTr, visiting, depth))
		if len(cc.List) == 0 {
			hasDefault = true
		}
		merged = joinOrInitDepTrack(merged, clTr)
	}
	if !hasDefault || merged == nil {
		merged = joinOrInitDepTrack(merged, tr.clone())
	}
	*tr = *merged
	return params
}

func joinOrInitDepTrack(merged, next *depTrack) *depTrack {
	if merged == nil {
		return next
	}
	return joinDepTrack(merged, next)
}

// walkDepExpr collects parameter reads from calls and index expressions inside
// expr. Function literals are walked as statement lists so their branches are
// tracked separately too.
func (d *depPackage) walkDepExpr(expr ast.Expr, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if expr == nil {
		return nil
	}
	var params []Param
	ast.Inspect(expr, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.FuncLit:
			// Nested literals may be unused. Collect documented params
			// but do not treat their header reads as request-path evidence.
			d.skipOnPath++
			params = mergeParams(params, d.walkDepBlock(e.Body, tr, visiting, depth))
			d.skipOnPath--
			return false
		case *ast.CallExpr:
			if lit, ok := unparen(e.Fun).(*ast.FuncLit); ok {
				// Immediately invoked: the body executes.
				params = mergeParams(params, d.depCall(e, tr, visiting, depth))
				params = mergeParams(params, d.walkDepBlock(lit.Body, tr, visiting, depth))
				for _, a := range e.Args {
					params = mergeParams(params, d.walkDepExpr(a, tr, visiting, depth))
				}
				return false
			}
			params = mergeParams(params, d.depCall(e, tr, visiting, depth))
		case *ast.IndexExpr:
			params = mergeParams(params, d.depIndex(e, tr))
		}
		return true
	})
	return params
}

func (d *depPackage) depIndex(idx *ast.IndexExpr, tr *depTrack) []Param {
	if idx == nil {
		return nil
	}
	if d.isQueryExpr(idx.X, tr) {
		return d.queryParams(idx.Index, tr)
	}
	if d.isHeaderExpr(idx.X, tr) {
		return d.headerParams(idx.Index, tr)
	}
	return nil
}

type depBinding struct {
	key    any
	kind   byte
	str    string
	hasStr bool
}

func (d *depPackage) depAssign(stmt *ast.AssignStmt, tr *depTrack) {
	if stmt == nil || len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return
	}
	if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
		for _, lhs := range stmt.Lhs {
			if key := depExprKey(lhs); key != nil {
				tr.clear(key)
			}
		}
		return
	}
	var binds []depBinding
	for i, lhs := range stmt.Lhs {
		key := depExprKey(lhs)
		if key == nil {
			continue
		}
		if len(stmt.Rhs) == 1 && len(stmt.Lhs) > 1 {
			binds = append(binds, depBinding{key: key})
			continue
		}
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		binds = append(binds, d.depClassify(key, rhs, tr))
	}
	d.depApply(binds, tr)
}

func (d *depPackage) depValueSpec(vs *ast.ValueSpec, tr *depTrack) {
	if vs == nil {
		return
	}
	var binds []depBinding
	for i, name := range vs.Names {
		key := depKey(name)
		if key == nil {
			continue
		}
		if len(vs.Values) == 0 || (len(vs.Values) == 1 && len(vs.Names) > 1) {
			binds = append(binds, depBinding{key: key})
			continue
		}
		var rhs ast.Expr
		if len(vs.Values) == 1 {
			rhs = vs.Values[0]
		} else if i < len(vs.Values) {
			rhs = vs.Values[i]
		} else {
			continue
		}
		binds = append(binds, d.depClassify(key, rhs, tr))
	}
	d.depApply(binds, tr)
}

// depClassify evaluates rhs against the tracker state before the assignment.
func (d *depPackage) depClassify(key any, rhs ast.Expr, tr *depTrack) depBinding {
	b := depBinding{key: key}
	switch {
	case d.isHeaderExpr(rhs, tr):
		b.kind = 'H'
	case d.isQueryExpr(rhs, tr):
		b.kind = 'Q'
	case d.isURLExpr(rhs, tr):
		b.kind = 'U'
	case d.isReqExpr(rhs, tr):
		b.kind = 'R'
	default:
		if s, ok := d.evalString(rhs, tr); ok {
			b.str = s
			b.hasStr = true
		}
	}
	return b
}

func (d *depPackage) depApply(binds []depBinding, tr *depTrack) {
	for _, b := range binds {
		tr.clear(b.key)
		switch b.kind {
		case 'H':
			tr.header[b.key] = true
		case 'Q':
			tr.query[b.key] = true
		case 'U':
			tr.url[b.key] = true
		case 'R':
			tr.req[b.key] = true
		default:
			if b.hasStr {
				tr.str[b.key] = b.str
			}
		}
	}
}

func (tr *depTrack) clear(key any) {
	if key == nil {
		return
	}
	delete(tr.req, key)
	delete(tr.url, key)
	delete(tr.query, key)
	delete(tr.header, key)
	delete(tr.str, key)
}

func (d *depPackage) isReqExpr(expr ast.Expr, tr *depTrack) bool {
	key := depExprKey(expr)
	return key != nil && tr.req[key]
}

func (d *depPackage) isURLExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "URL" {
		return d.isReqExpr(sel.X, tr)
	}
	key := depExprKey(expr)
	return key != nil && tr.url[key]
}

func (d *depPackage) isHeaderExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "Header" {
		return d.isReqExpr(sel.X, tr)
	}
	key := depExprKey(expr)
	return key != nil && tr.header[key]
}

func (d *depPackage) isQueryExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok {
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Query" && d.isURLExpr(sel.X, tr) {
			return true
		}
	}
	key := depExprKey(expr)
	return key != nil && tr.query[key]
}

func (d *depPackage) depCall(call *ast.CallExpr, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if call == nil {
		return nil
	}
	sel, isSel := unparen(call.Fun).(*ast.SelectorExpr)
	if isSel {
		name := sel.Sel.Name
		recv := sel.X
		switch name {
		case "Get", "Values":
			if d.isHeaderExpr(recv, tr) && len(call.Args) >= 1 {
				return d.headerParams(call.Args[0], tr)
			}
			if d.isQueryExpr(recv, tr) && len(call.Args) >= 1 {
				return d.queryParams(call.Args[0], tr)
			}
		case "Has":
			if d.isQueryExpr(recv, tr) && len(call.Args) >= 1 {
				return d.queryParams(call.Args[0], tr)
			}
		case "FormValue", "PostFormValue":
			if d.isReqExpr(recv, tr) && len(call.Args) >= 1 {
				return d.queryParams(call.Args[0], tr)
			}
		case "PathValue":
			if d.isReqExpr(recv, tr) && len(call.Args) >= 1 {
				return d.pathParams(call.Args[0], tr)
			}
		}
		if ident, ok := unparen(recv).(*ast.Ident); ok && (tr.tracked(depKey(ident)) || d.isPkgIdent(ident)) {
			return nil
		}
		return d.followDepHelper(d.helperFunc(recv, name), call, tr, visiting, depth)
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || id.Name == "" {
		return nil
	}
	fd := d.depCalleeFunc(id)
	if fd == nil {
		return nil
	}
	return d.followDepHelper(fd, call, tr, visiting, depth)
}

// depCalleeFunc resolves an identifier call to a package-level function of the
// dependency. A local variable or parameter that shadows the function name
// resolves to its own object and is not followed. Cross-file references are
// left unresolved by the parser (Obj nil) and fall back to the name lookup.
func (d *depPackage) depCalleeFunc(id *ast.Ident) *ast.FuncDecl {
	if id == nil || id.Name == "" {
		return nil
	}
	if id.Obj != nil {
		fd, ok := id.Obj.Decl.(*ast.FuncDecl)
		if !ok || fd.Recv != nil {
			return nil
		}
		return fd
	}
	return d.findFunc("", id.Name)
}

func (d *depPackage) helperFunc(recv ast.Expr, name string) *ast.FuncDecl {
	if name == "" {
		return nil
	}
	typeName := d.recvTypeName(recv)
	if typeName == "" {
		// Unknown receiver: a unique method name does not establish the
		// receiver's type. The call may be a function field.
		return nil
	}
	// The receiver type is known: look up that type's method only.
	// Do not fall back to another type's method of the same name.
	return d.findFunc(typeName, name)
}

// recvTypeName returns the dependency type name of a method receiver
// expression when it can be determined from the AST: a composite literal,
// a constructor call whose result type is known, a variable whose
// declaration records a type, or a method/function parameter (including
// the enclosing method's receiver). Parser-resolved objects are used
// within a file; unresolved identifiers are left unknown.
func (d *depPackage) recvTypeName(recv ast.Expr) string {
	return d.recvTypeNameSeen(recv, map[*ast.Object]bool{})
}

func (d *depPackage) recvTypeNameSeen(recv ast.Expr, seen map[*ast.Object]bool) string {
	recv = unparen(recv)
	if recv == nil {
		return ""
	}
	switch e := recv.(type) {
	case *ast.CompositeLit:
		return depTypeName(e.Type)
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.MUL {
			return d.recvTypeNameSeen(e.X, seen)
		}
	case *ast.StarExpr:
		return d.recvTypeNameSeen(e.X, seen)
	case *ast.CallExpr:
		return d.callResultTypeName(e, 0, seen)
	case *ast.Ident:
		return d.identTypeName(e, seen)
	case *ast.TypeAssertExpr:
		return depTypeName(e.Type)
	}
	return ""
}

func (d *depPackage) identTypeName(id *ast.Ident, seen map[*ast.Object]bool) string {
	if id == nil || id.Obj == nil || id.Obj.Decl == nil {
		return ""
	}
	if seen[id.Obj] {
		return ""
	}
	seen[id.Obj] = true
	switch decl := id.Obj.Decl.(type) {
	case *ast.ValueSpec:
		if decl.Type != nil {
			return depTypeName(decl.Type)
		}
		idx := specNameIndex(decl.Names, id)
		if idx < 0 {
			return ""
		}
		if len(decl.Values) == 1 && len(decl.Names) > 1 {
			return d.exprResultTypeName(decl.Values[0], idx, seen)
		}
		var rhs ast.Expr
		if len(decl.Values) == 1 {
			rhs = decl.Values[0]
		} else if idx < len(decl.Values) {
			rhs = decl.Values[idx]
		} else {
			return ""
		}
		return d.recvTypeNameSeen(rhs, seen)
	case *ast.AssignStmt:
		idx := lhsIdentIndex(decl.Lhs, id)
		if idx < 0 {
			return ""
		}
		if len(decl.Rhs) == 1 && len(decl.Lhs) > 1 {
			return d.exprResultTypeName(decl.Rhs[0], idx, seen)
		}
		var rhs ast.Expr
		if len(decl.Rhs) == 1 {
			rhs = decl.Rhs[0]
		} else if idx < len(decl.Rhs) {
			rhs = decl.Rhs[idx]
		} else {
			return ""
		}
		return d.recvTypeNameSeen(rhs, seen)
	case *ast.Field:
		return depTypeName(decl.Type)
	}
	return ""
}

func specNameIndex(names []*ast.Ident, id *ast.Ident) int {
	if id == nil {
		return -1
	}
	for i, n := range names {
		if n == id || (n != nil && n.Obj != nil && n.Obj == id.Obj) {
			return i
		}
	}
	return -1
}

func lhsIdentIndex(lhs []ast.Expr, id *ast.Ident) int {
	if id == nil {
		return -1
	}
	for i, e := range lhs {
		lid, ok := unparen(e).(*ast.Ident)
		if !ok {
			continue
		}
		if lid == id || (lid.Obj != nil && lid.Obj == id.Obj) {
			return i
		}
	}
	return -1
}

func (d *depPackage) exprResultTypeName(expr ast.Expr, i int, seen map[*ast.Object]bool) string {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		if i == 0 {
			return d.recvTypeNameSeen(expr, seen)
		}
		return ""
	}
	return d.callResultTypeName(call, i, seen)
}

func (d *depPackage) callResultTypeName(call *ast.CallExpr, i int, seen map[*ast.Object]bool) string {
	if call == nil {
		return ""
	}
	fun := unparen(call.Fun)
	switch f := fun.(type) {
	case *ast.Ident:
		if f.Obj != nil {
			if ts, ok := f.Obj.Decl.(*ast.TypeSpec); ok && ts.Name != nil {
				if i == 0 {
					return ts.Name.Name
				}
				return ""
			}
		}
		return d.funcResultTypeName(d.depCalleeFunc(f), i)
	case *ast.SelectorExpr:
		recvName := d.recvTypeNameSeen(f.X, seen)
		if recvName == "" {
			return ""
		}
		return d.funcResultTypeName(d.findFunc(recvName, f.Sel.Name), i)
	case *ast.StarExpr:
		if i == 0 {
			return depTypeName(f)
		}
	}
	return ""
}

func (d *depPackage) funcResultTypeName(fd *ast.FuncDecl, i int) string {
	if fd == nil || fd.Type == nil || fd.Type.Results == nil || i < 0 {
		return ""
	}
	n := 0
	for _, field := range fd.Type.Results.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		if i < n+count {
			return depTypeName(field.Type)
		}
		n += count
	}
	return ""
}

func (d *depPackage) isPkgIdent(id *ast.Ident) bool {
	if id == nil || id.Name == "" || id.Name == "_" {
		return false
	}
	// A resolved non-package object (local variable, parameter) shadows any
	// import with the same name.
	if id.Obj != nil {
		return false
	}
	name := id.Name
	for _, f := range d.files {
		for _, spec := range f.Imports {
			if spec.Name != nil && spec.Name.Name == name {
				return true
			}
			if spec.Path == nil {
				continue
			}
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			if spec.Name == nil && pkgLastElem(path) == name {
				return true
			}
		}
	}
	return false
}

func pkgLastElem(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

func (d *depPackage) followDepHelper(fd *ast.FuncDecl, call *ast.CallExpr, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if fd == nil || call == nil {
		return nil
	}
	kinds := d.callArgKinds(call.Args, tr)
	if !depKindsTracked(kinds) {
		return nil
	}
	strArgs := map[string]string{}
	names := depParamNames(fd)
	for i, name := range names {
		if name == "" || name == "_" || i >= len(call.Args) {
			continue
		}
		if s, ok := d.evalString(call.Args[i], tr); ok {
			strArgs[name] = s
		}
	}
	return d.extractFunc(fd, kinds, strArgs, visiting, depth+1)
}

func (tr *depTrack) tracked(key any) bool {
	if key == nil {
		return false
	}
	return tr.req[key] || tr.url[key] || tr.query[key] || tr.header[key]
}

func (d *depPackage) callArgKinds(args []ast.Expr, tr *depTrack) []byte {
	out := make([]byte, len(args))
	for i, a := range args {
		switch {
		case d.isQueryExpr(a, tr):
			out[i] = 'Q'
		case d.isURLExpr(a, tr):
			out[i] = 'U'
		case d.isReqExpr(a, tr):
			out[i] = 'R'
		case d.isHeaderExpr(a, tr):
			out[i] = 'H'
		default:
			out[i] = '-'
		}
	}
	return out
}

func (d *depPackage) headerParams(key ast.Expr, tr *depTrack) []Param {
	s, ok := d.evalString(key, tr)
	if !ok || s == "" {
		return nil
	}
	name := http.CanonicalHeaderKey(s)
	if d.skipOnPath == 0 {
		d.onPathHeaders = mergeHeaderNames(d.onPathHeaders, []string{name})
	}
	return []Param{{
		Name:   name,
		In:     InHeader,
		Schema: &Schema{Type: "string"},
	}}
}

func (d *depPackage) queryParams(key ast.Expr, tr *depTrack) []Param {
	s, ok := d.evalString(key, tr)
	if !ok || s == "" {
		return nil
	}
	return []Param{{
		Name:   s,
		In:     InQuery,
		Schema: &Schema{Type: "string"},
	}}
}

func (d *depPackage) pathParams(key ast.Expr, tr *depTrack) []Param {
	s, ok := d.evalString(key, tr)
	if !ok || s == "" {
		return nil
	}
	return []Param{{
		Name:     s,
		In:       InPath,
		Required: true,
		Schema:   &Schema{Type: "string"},
	}}
}

func (d *depPackage) evalString(expr ast.Expr, tr *depTrack) (string, bool) {
	if expr == nil {
		return "", false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			return s, err == nil
		}
	case *ast.Ident:
		if tr != nil {
			if key := depKey(e); key != nil {
				if s, ok := tr.str[key]; ok {
					return s, true
				}
			}
		}
		if s, ok := d.consts[e.Name]; ok {
			return s, true
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			left, ok1 := d.evalString(e.X, tr)
			right, ok2 := d.evalString(e.Y, tr)
			if ok1 && ok2 {
				return left + right, true
			}
		}
	case *ast.CallExpr:
		sel, ok := unparen(e.Fun).(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "CanonicalHeaderKey" && len(e.Args) >= 1 && d.isNetHTTPCanonicalSelector(sel) {
			s, ok := d.evalString(e.Args[0], tr)
			if ok {
				return http.CanonicalHeaderKey(s), true
			}
		}
		id, ok := unparen(e.Fun).(*ast.Ident)
		if ok && id.Name == "CanonicalHeaderKey" && len(e.Args) >= 1 && d.isNetHTTPCanonicalIdent(id) {
			s, ok := d.evalString(e.Args[0], tr)
			if ok {
				return http.CanonicalHeaderKey(s), true
			}
		}
	case *ast.SelectorExpr:
		if s, ok := d.consts[e.Sel.Name]; ok {
			return s, true
		}
	}
	return "", false
}

// depLocalBinding reports whether id resolves to a local variable or
// parameter rather than a package-level declaration.
func depLocalBinding(id *ast.Ident) bool {
	if id == nil || id.Obj == nil {
		return false
	}
	switch decl := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		return true
	case *ast.ValueSpec:
		return id.Obj.Kind == ast.Var
	case *ast.Field:
		_ = decl
		return true
	case *ast.RangeStmt:
		return true
	}
	return false
}

// isNetHTTPCanonicalSelector reports whether sel is net/http.CanonicalHeaderKey:
// sel.X is the import name of "net/http" in the file containing the call
// (including aliases) and is not a local binding that shadows that import.
func (d *depPackage) isNetHTTPCanonicalSelector(sel *ast.SelectorExpr) bool {
	if sel == nil {
		return false
	}
	id, ok := unparen(sel.X).(*ast.Ident)
	if !ok || depLocalBinding(id) {
		return false
	}
	return d.identIsNetHTTPImport(id, d.fileContaining(sel))
}

// isNetHTTPCanonicalIdent reports whether a bare CanonicalHeaderKey identifier
// is net/http.CanonicalHeaderKey: a dot-import of net/http in this file, or
// the dependency itself being net/http. A package-level FuncDecl of this name
// is a different function.
func (d *depPackage) isNetHTTPCanonicalIdent(id *ast.Ident) bool {
	if id == nil || depLocalBinding(id) {
		return false
	}
	if id.Obj != nil {
		if _, ok := id.Obj.Decl.(*ast.FuncDecl); ok {
			return false
		}
		if id.Obj.Kind == ast.Fun || id.Obj.Kind == ast.Var {
			return false
		}
	}
	if d.path == "net/http" {
		return true
	}
	return d.fileHasDotImport(d.fileContaining(id), "net/http")
}

func (d *depPackage) identIsNetHTTPImport(id *ast.Ident, file *ast.File) bool {
	if id == nil || id.Name == "" || file == nil {
		return false
	}
	for _, spec := range file.Imports {
		path, ok := importPath(spec)
		if !ok || path != "net/http" {
			continue
		}
		name := importBoundName(spec)
		if name == "" || name == "." || name == "_" {
			continue
		}
		if id.Name == name {
			return true
		}
	}
	return false
}

func (d *depPackage) fileHasDotImport(file *ast.File, path string) bool {
	if file == nil || path == "" {
		return false
	}
	for _, spec := range file.Imports {
		imp, ok := importPath(spec)
		if ok && spec.Name != nil && spec.Name.Name == "." && imp == path {
			return true
		}
	}
	return false
}

func (d *depPackage) fileContaining(n ast.Node) *ast.File {
	if n == nil {
		return nil
	}
	pos := n.Pos()
	if !pos.IsValid() {
		return nil
	}
	for _, f := range d.files {
		if f == nil {
			continue
		}
		if pos >= f.Pos() && pos < f.End() {
			return f
		}
	}
	return nil
}

func importBoundName(spec *ast.ImportSpec) string {
	if spec == nil {
		return ""
	}
	if spec.Name != nil {
		return spec.Name.Name
	}
	path, ok := importPath(spec)
	if !ok {
		return ""
	}
	return pkgLastElem(path)
}
