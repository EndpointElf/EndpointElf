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
}

type depTrack struct {
	req    map[string]bool
	url    map[string]bool
	query  map[string]bool
	header map[string]bool
	str    map[string]string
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
	if !in.callPassesTrackedQuerySource(sc) {
		return
	}
	kinds := in.depArgKinds(call, sc)
	if !depKindsTracked(kinds) {
		return
	}
	params := in.p.depCallParams(in.pkg, sc, kinds)
	in.params = mergeParams(in.params, params)
}

func depKindsTracked(kinds []byte) bool {
	for _, k := range kinds {
		if k == 'R' || k == 'U' || k == 'Q' {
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

func (p *Program) depCallParams(from *packages.Package, sc staticCall, kinds []byte) []Param {
	if p.depFnParams == nil {
		p.depFnParams = map[string][]Param{}
	}
	key := depFnCacheKey(sc.PkgPath, sc.Recv, sc.Name, kinds)
	if cached, ok := p.depFnParams[key]; ok {
		return cached
	}
	dp := p.loadDepPackage(sc.PkgPath, from)
	if dp == nil || dp.failed {
		p.depFnParams[key] = nil
		return nil
	}
	fd := dp.findFunc(sc.Recv, sc.Name)
	if fd == nil {
		p.depFnParams[key] = nil
		return nil
	}
	params := dp.extractFunc(fd, kinds, nil, nil, 0)
	p.depFnParams[key] = params
	return params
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
	names := depParamNames(fd)
	n := len(names)
	if len(kinds) < n {
		n = len(kinds)
	}
	for i := 0; i < n; i++ {
		name := names[i]
		if name == "" || name == "_" {
			continue
		}
		switch kinds[i] {
		case 'R':
			tr.req[name] = true
		case 'U':
			tr.url[name] = true
		case 'Q':
			tr.query[name] = true
		}
	}
	for name, s := range strArgs {
		if name != "" && name != "_" {
			tr.str[name] = s
		}
	}
	return d.walkDepBlock(fd.Body, tr, visiting, depth)
}

func newDepTrack() *depTrack {
	return &depTrack{
		req:    map[string]bool{},
		url:    map[string]bool{},
		query:  map[string]bool{},
		header: map[string]bool{},
		str:    map[string]string{},
	}
}

func (d *depPackage) walkDepBlock(block *ast.BlockStmt, tr *depTrack, visiting map[string]bool, depth int) []Param {
	if block == nil {
		return nil
	}
	var params []Param
	ast.Inspect(block, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			d.depAssign(stmt, tr)
		case *ast.ValueSpec:
			d.depValueSpec(stmt, tr)
		case *ast.CallExpr:
			params = mergeParams(params, d.depCall(stmt, tr, visiting, depth))
		case *ast.IndexExpr:
			params = mergeParams(params, d.depIndex(stmt, tr))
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

func (d *depPackage) depAssign(stmt *ast.AssignStmt, tr *depTrack) {
	if stmt == nil || len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return
	}
	for i, lhs := range stmt.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok || id.Name == "" || id.Name == "_" {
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
		d.depBind(id.Name, rhs, tr)
	}
}

func (d *depPackage) depValueSpec(vs *ast.ValueSpec, tr *depTrack) {
	if vs == nil || len(vs.Values) == 0 {
		return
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
		d.depBind(name.Name, rhs, tr)
	}
}

func (d *depPackage) depBind(name string, rhs ast.Expr, tr *depTrack) {
	tr.clear(name)
	switch {
	case d.isHeaderExpr(rhs, tr):
		tr.header[name] = true
	case d.isQueryExpr(rhs, tr):
		tr.query[name] = true
	case d.isURLExpr(rhs, tr):
		tr.url[name] = true
	case d.isReqExpr(rhs, tr):
		tr.req[name] = true
	default:
		if s, ok := d.evalString(rhs, tr); ok {
			tr.str[name] = s
		}
	}
}

func (tr *depTrack) clear(name string) {
	delete(tr.req, name)
	delete(tr.url, name)
	delete(tr.query, name)
	delete(tr.header, name)
	delete(tr.str, name)
}

func (d *depPackage) isReqExpr(expr ast.Expr, tr *depTrack) bool {
	id, ok := unparen(expr).(*ast.Ident)
	return ok && tr.req[id.Name]
}

func (d *depPackage) isURLExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "URL" {
		return d.isReqExpr(sel.X, tr)
	}
	id, ok := expr.(*ast.Ident)
	return ok && tr.url[id.Name]
}

func (d *depPackage) isHeaderExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "Header" {
		return d.isReqExpr(sel.X, tr)
	}
	id, ok := expr.(*ast.Ident)
	return ok && tr.header[id.Name]
}

func (d *depPackage) isQueryExpr(expr ast.Expr, tr *depTrack) bool {
	expr = unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok {
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Query" && d.isURLExpr(sel.X, tr) {
			return true
		}
	}
	id, ok := expr.(*ast.Ident)
	return ok && tr.query[id.Name]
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
		if ident, ok := unparen(recv).(*ast.Ident); ok && (tr.tracked(ident.Name) || d.isPkgIdent(ident.Name)) {
			return nil
		}
		return d.followDepHelper(d.helperFunc(recv, name), call, tr, visiting, depth)
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || id.Name == "" {
		return nil
	}
	return d.followDepHelper(d.findFunc("", id.Name), call, tr, visiting, depth)
}

func (d *depPackage) helperFunc(recv ast.Expr, name string) *ast.FuncDecl {
	if name == "" {
		return nil
	}
	recv = unparen(recv)
	if lit, ok := recv.(*ast.CompositeLit); ok {
		if fd := d.findFunc(depTypeName(lit.Type), name); fd != nil {
			return fd
		}
	}
	if fd := d.findFunc("", name); fd != nil && fd.Recv != nil {
		return fd
	}
	return d.findUniqueMethod(name)
}

func (d *depPackage) findUniqueMethod(name string) *ast.FuncDecl {
	var found *ast.FuncDecl
	for _, fd := range d.funcs {
		if fd == nil || fd.Name == nil || fd.Recv == nil || fd.Name.Name != name {
			continue
		}
		if found != nil {
			return nil
		}
		found = fd
	}
	return found
}

func (d *depPackage) isPkgIdent(name string) bool {
	if name == "" || name == "_" {
		return false
	}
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

func (tr *depTrack) tracked(name string) bool {
	return tr.req[name] || tr.url[name] || tr.query[name] || tr.header[name]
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
	return []Param{{
		Name:   http.CanonicalHeaderKey(s),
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
			if s, ok := tr.str[e.Name]; ok {
				return s, true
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
		if ok && sel.Sel.Name == "CanonicalHeaderKey" && len(e.Args) >= 1 {
			s, ok := d.evalString(e.Args[0], tr)
			if ok {
				return http.CanonicalHeaderKey(s), true
			}
		}
		id, ok := unparen(e.Fun).(*ast.Ident)
		if ok && id.Name == "CanonicalHeaderKey" && len(e.Args) >= 1 {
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
