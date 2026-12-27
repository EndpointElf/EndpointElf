package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

var defaultSkipDirNames = map[string]bool{
	"e2e":         true,
	"test":        true,
	"tests":       true,
	"testing":     true,
	"testutil":    true,
	"testutils":   true,
	"testhelper":  true,
	"testhelpers": true,
	"examples":    true,
	"example":     true,
	"research":    true,
	"tools":       true,
	"scripts":     true,
	"benchmarks":  true,
	"benchmark":   true,
	"hack":        true,
}

var defaultSkipPkgNames = map[string]bool{
	"testutil":    true,
	"testutils":   true,
	"testhelper":  true,
	"testhelpers": true,
	"testing":     true,
}

func (p *Program) computeSkipped() map[*packages.Package]bool {
	skipped := make(map[*packages.Package]bool, len(p.pkgs))
	testOnly := p.testOnlyImportPaths()
	rootDirs := make(map[string]bool, len(p.roots))
	for _, r := range p.roots {
		rootDirs[filepath.Clean(r)] = true
	}

	for _, pkg := range p.pkgs {
		dir := packageDir(pkg)
		isRoot := dir != "" && rootDirs[filepath.Clean(dir)]
		rel := p.pkgRel(dir)

		if p.relMatch(rel, p.opts.IncludePaths) {
			continue
		}
		// Directories passed explicitly on the command line are always analyzed,
		// even when they also match ExcludePaths.
		if isRoot {
			continue
		}
		if p.relMatch(rel, p.opts.ExcludePaths) {
			skipped[pkg] = true
			continue
		}
		if relHasSkipDir(rel) {
			skipped[pkg] = true
			continue
		}
		if skipPackageName(pkg.Name, p.opts.IncludeTests) {
			skipped[pkg] = true
			continue
		}
		// IncludeTests means test code is in scope, so a helper imported only
		// by _test.go files is part of the analysis rather than a skip.
		// The test-only heuristic is only safe when this scan can see every
		// possible importer of pkg within the module; otherwise a production
		// importer outside the scan root would be invisible.
		if !p.opts.IncludeTests && pkg.Name != "main" && testOnly[pkg.PkgPath] && p.hasFullImporterVisibility(pkg) {
			skipped[pkg] = true
		}
	}
	p.skipSecondaryMains(skipped, rootDirs)
	return skipped
}

// skipSecondaryMains drops auxiliary binaries when analyzing a module root.
//
// Only when every load root is a module directory, a main S is secondary if
// some other non-skipped main P in the same module has a reachable user-package
// set that covers S's: either a strict subset, or a non-empty equal set with P
// preferred by tie-break (module-root main, then cmd/server, then
// lexicographically smaller package path). A main whose reachable user-package
// set is empty is never secondary. Comparison is per module (Module.Dir,
// falling back to Module.Path); a main in one requested module never suppresses
// a main in another. Packages with no module form one group among themselves
// and are not compared to packages that have a module. Secondary mains are
// skipped, except an HTTP-serving main is kept when none of the mains that
// cover it is HTTP-serving (so cmd/server is not dropped in favor of a worker
// whose import set is a superset). Library packages that no main imports stay.
// Independent mains (none secondary) are unchanged. Explicit subpackage
// targets never apply this.
func (p *Program) skipSecondaryMains(skipped map[*packages.Package]bool, rootDirs map[string]bool) {
	if !p.analyzingModuleRoot() {
		return
	}

	var mains []*packages.Package
	for _, pkg := range p.pkgs {
		if pkg == nil || skipped[pkg] || pkg.Name != "main" {
			continue
		}
		mains = append(mains, pkg)
	}
	if len(mains) < 2 {
		return
	}

	user := userPkgSet(p.pkgs)
	reach := make([]map[string]bool, len(mains))
	serving := make([]bool, len(mains))
	for i, m := range mains {
		reach[i] = reachableUserPkgs(m, user, skipped)
		serving[i] = p.packageIsHTTPServing(m)
	}

	secondary := make([]bool, len(mains))
	any := false
	for i := range mains {
		if isSecondaryMain(i, mains, reach, rootDirs) {
			secondary[i] = true
			any = true
		}
	}
	if !any {
		return
	}

	for i, m := range mains {
		if !secondary[i] {
			continue
		}
		if serving[i] && !coveringMainIsHTTPServing(i, mains, reach, rootDirs, serving) {
			continue
		}
		p.markSkipped(skipped, rootDirs, m)
	}
}

// coveringMainIsHTTPServing reports whether some main that covers mains[i]
// (the reason it is secondary) is itself HTTP-serving.
func coveringMainIsHTTPServing(i int, mains []*packages.Package, reach []map[string]bool, rootDirs map[string]bool, serving []bool) bool {
	if len(reach[i]) == 0 {
		return false
	}
	for j := range mains {
		if i == j || !sameModule(mains[i], mains[j]) {
			continue
		}
		if !isSubset(reach[i], reach[j]) {
			continue
		}
		if isSubset(reach[j], reach[i]) && !preferredMain(mains[j], mains[i], rootDirs) {
			continue
		}
		if serving[j] {
			return true
		}
	}
	return false
}

// packageIsHTTPServing reports whether pkg registers HTTP routes or
// constructs/starts an HTTP server, including through resolved calls into
// other analyzed user packages. Outbound clients (http.Get, Client.Do) do
// not count. Imports alone do not count: only functions actually called
// from pkg (and from those callees, bounded) are followed.
func (p *Program) packageIsHTTPServing(pkg *packages.Package) bool {
	if pkg == nil {
		return false
	}
	visited := map[token.Pos]int{}
	for _, file := range pkg.Syntax {
		if p.nodeIsHTTPServing(pkg, file) {
			return true
		}
	}
	for _, file := range pkg.Syntax {
		if p.followCallsHTTPServing(pkg, file, visited, 0) {
			return true
		}
	}
	return false
}

func (p *Program) fileIsHTTPServing(pkg *packages.Package, file *ast.File) bool {
	return p.nodeIsHTTPServing(pkg, file)
}

func (p *Program) nodeIsHTTPServing(pkg *packages.Package, n ast.Node) bool {
	if n == nil {
		return false
	}
	found := false
	ast.Inspect(n, func(node ast.Node) bool {
		if found {
			return false
		}
		switch x := node.(type) {
		case *ast.CallExpr:
			if p.isHTTPServingCall(pkg, x) {
				found = true
				return false
			}
		case *ast.CompositeLit:
			if p.isHTTPServerLit(pkg, x) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (p *Program) followCallsHTTPServing(pkg *packages.Package, n ast.Node, visited map[token.Pos]int, depth int) bool {
	if n == nil || depth > maxHandlerDepth {
		return false
	}
	found := false
	ast.Inspect(n, func(node ast.Node) bool {
		if found {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if p.callTargetIsHTTPServing(pkg, call, visited, depth) {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) callTargetIsHTTPServing(pkg *packages.Package, call *ast.CallExpr, visited map[token.Pos]int, depth int) bool {
	if call == nil || depth > maxHandlerDepth {
		return false
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok && lit.Body != nil {
		return p.funcBodyIsHTTPServing(pkg, lit.Body, visited, depth)
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil {
		return false
	}
	declPkg, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return false
	}
	return p.funcBodyIsHTTPServing(declPkg, decl.Body, visited, depth)
}

func (p *Program) funcBodyIsHTTPServing(pkg *packages.Package, body *ast.BlockStmt, visited map[token.Pos]int, depth int) bool {
	if body == nil {
		return false
	}
	if skipVisitedAtDepth(visited, body.Pos(), depth) {
		return false
	}
	if p.nodeIsHTTPServing(pkg, body) {
		return true
	}
	return p.followCallsHTTPServing(pkg, body, visited, depth+1)
}

// skipVisitedAtDepth reports whether pos was already fully explored at an
// equal or shallower depth. A later visit at a smaller depth is allowed so a
// depth-truncated walk cannot hide a reachable HTTP server or handler.
func skipVisitedAtDepth(seen map[token.Pos]int, pos token.Pos, depth int) bool {
	if seen == nil || !pos.IsValid() {
		return false
	}
	if prev, ok := seen[pos]; ok && prev <= depth {
		return true
	}
	seen[pos] = depth
	return false
}

func (p *Program) isHTTPServingCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if p.isNetHTTPServeCall(pkg, sc) {
		return true
	}
	if p.isStdlibRegistration(pkg, call) {
		return true
	}
	if p.isMuxChainMethod(pkg, call) && p.chainHasHandler(pkg, call) {
		return true
	}
	if p.isGinRegistration(pkg, call) {
		return true
	}
	if p.isChiRegistration(pkg, call) {
		return true
	}
	return p.isHttpRouterRegistration(pkg, call)
}

// isSecondaryMain reports whether mains[i] is covered by some other main in
// the same module: its non-empty reach is a subset of that main's, and either
// a strict subset or the other main wins the equal-set tie-break. An empty
// reach is never secondary.
func isSecondaryMain(i int, mains []*packages.Package, reach []map[string]bool, rootDirs map[string]bool) bool {
	if len(reach[i]) == 0 {
		return false
	}
	for j := range mains {
		if i == j || !sameModule(mains[i], mains[j]) {
			continue
		}
		if !isSubset(reach[i], reach[j]) {
			continue
		}
		if isSubset(reach[j], reach[i]) {
			if preferredMain(mains[j], mains[i], rootDirs) {
				return true
			}
			continue
		}
		return true
	}
	return false
}

// sameModule reports whether a and b belong to the same secondary-main group.
// Packages are grouped by module directory, then module path. Packages with
// no module (or an empty dir and path) group only with each other.
func sameModule(a, b *packages.Package) bool {
	return moduleGroupKey(a) == moduleGroupKey(b)
}

func moduleGroupKey(pkg *packages.Package) string {
	if pkg == nil || pkg.Module == nil {
		return ""
	}
	if pkg.Module.Dir != "" {
		return "dir:" + filepath.Clean(pkg.Module.Dir)
	}
	if pkg.Module.Path != "" {
		return "path:" + pkg.Module.Path
	}
	return ""
}

// preferredMain reports whether p is preferred over s when their reachable
// sets are equal. Preference is module-root main, then cmd/server, then
// lexicographically smaller package path.
func preferredMain(p, s *packages.Package, rootDirs map[string]bool) bool {
	pRoot, sRoot := isModuleRootPkg(p, rootDirs), isModuleRootPkg(s, rootDirs)
	if pRoot != sRoot {
		return pRoot
	}
	pSrv, sSrv := isCmdServerPkg(p), isCmdServerPkg(s)
	if pSrv != sSrv {
		return pSrv
	}
	return p.PkgPath < s.PkgPath
}

func isModuleRootPkg(pkg *packages.Package, rootDirs map[string]bool) bool {
	if pkg == nil {
		return false
	}
	dir := packageDir(pkg)
	return dir != "" && rootDirs[filepath.Clean(dir)]
}

func isCmdServerPkg(pkg *packages.Package) bool {
	if pkg == nil {
		return false
	}
	if pkg.PkgPath == "cmd/server" || strings.HasSuffix(pkg.PkgPath, "/cmd/server") {
		return true
	}
	if pkg.Module == nil || pkg.Module.Dir == "" {
		return false
	}
	dir := packageDir(pkg)
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(pkg.Module.Dir), filepath.Clean(dir))
	return err == nil && filepath.ToSlash(rel) == "cmd/server"
}

func isSubset(a, b map[string]bool) bool {
	for path := range a {
		if !b[path] {
			return false
		}
	}
	return true
}

func (p *Program) markSkipped(skipped map[*packages.Package]bool, rootDirs map[string]bool, pkg *packages.Package) {
	if pkg == nil || skipped[pkg] {
		return
	}
	dir := packageDir(pkg)
	if dir != "" && rootDirs[filepath.Clean(dir)] {
		return
	}
	if p.relMatch(p.pkgRel(dir), p.opts.IncludePaths) {
		return
	}
	skipped[pkg] = true
}

// analyzingModuleRoot reports whether every load root is a module directory.
// Targeting a subpackage (./cmd/server, ./server) keeps current behavior.
func (p *Program) analyzingModuleRoot() bool {
	if len(p.roots) == 0 {
		return false
	}
	modDirs := map[string]bool{}
	for _, pkg := range p.pkgs {
		if pkg == nil || pkg.Module == nil || pkg.Module.Dir == "" {
			continue
		}
		modDirs[filepath.Clean(pkg.Module.Dir)] = true
	}
	if len(modDirs) == 0 {
		return false
	}
	for _, root := range p.roots {
		if !modDirs[filepath.Clean(root)] {
			return false
		}
	}
	return true
}

func userPkgSet(pkgs []*packages.Package) map[*packages.Package]bool {
	out := make(map[*packages.Package]bool, len(pkgs))
	for _, pkg := range pkgs {
		if pkg == nil {
			continue
		}
		out[pkg] = true
	}
	return out
}

// reachableUserPkgs is the set of user packages transitively imported by start
// via pkg.Imports. Membership in user is by package pointer (p.pkgs), not
// PkgPath, so a package and its IncludeTests variant are distinct even when
// they share a path. The result is still keyed by PkgPath for set comparison.
// start itself and other package main packages are omitted from the result
// (they are still walked). Already-skipped packages are walked but omitted so
// they do not affect secondary-main selection. Nil or failed imports are
// ignored. Traversal follows the imported *packages.Package itself.
func reachableUserPkgs(start *packages.Package, user map[*packages.Package]bool, skipped map[*packages.Package]bool) map[string]bool {
	out := map[string]bool{}
	if start == nil {
		return out
	}
	seen := map[*packages.Package]bool{}
	var walk func(*packages.Package)
	walk = func(pkg *packages.Package) {
		if pkg == nil {
			return
		}
		for _, imp := range pkg.Imports {
			if imp == nil || seen[imp] {
				continue
			}
			seen[imp] = true
			if imp.PkgPath == "" || !user[imp] {
				continue
			}
			if !skipped[imp] && imp.Name != "main" {
				out[imp.PkgPath] = true
			}
			walk(imp)
		}
	}
	walk(start)
	return out
}

func (p *Program) pkgRel(dir string) string {
	if dir == "" {
		return ""
	}
	var best string
	for _, root := range p.roots {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			continue
		}
		if strings.HasPrefix(rel, "..") {
			continue
		}
		if best == "" || len(rel) < len(best) {
			best = rel
		}
	}
	if best == "" {
		return ""
	}
	return filepath.ToSlash(best)
}

func relHasSkipDir(rel string) bool {
	rel = filepath.ToSlash(rel)
	if rel == "" || rel == "." {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if defaultSkipDirNames[seg] {
			return true
		}
	}
	return false
}

func skipPackageName(name string, includeTests bool) bool {
	if strings.HasSuffix(name, "_test") && !includeTests {
		return true
	}
	return defaultSkipPkgNames[name]
}

func (p *Program) relMatch(rel string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	rel = filepath.ToSlash(rel)
	rel = strings.TrimPrefix(rel, "./")
	if rel == "" {
		rel = "."
	}
	for _, pat := range patterns {
		pat = filepath.ToSlash(strings.TrimSpace(pat))
		pat = strings.TrimPrefix(pat, "./")
		if pat == "" {
			continue
		}
		if rel == pat {
			return true
		}
		prefix := strings.TrimSuffix(pat, "/")
		if prefix != "." && (rel == prefix || strings.HasPrefix(rel, prefix+"/")) {
			return true
		}
		if ok, err := path.Match(pat, rel); err == nil && ok {
			return true
		}
	}
	return false
}

func (p *Program) testOnlyImportPaths() map[string]bool {
	nonTest := map[string]bool{}
	testImp := map[string]bool{}
	seenTestFile := map[string]bool{}

	for _, pkg := range p.pkgs {
		for _, file := range pkg.Syntax {
			name := ""
			if p.fset != nil && file.Pos().IsValid() {
				name = p.fset.Position(file.Pos()).Filename
			}
			isTest := strings.HasSuffix(name, "_test.go")
			for _, spec := range file.Imports {
				imp, ok := importPath(spec)
				if !ok {
					continue
				}
				if isTest {
					testImp[imp] = true
				} else {
					nonTest[imp] = true
				}
			}
		}
		dir := packageDir(pkg)
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if seenTestFile[path] {
				continue
			}
			seenTestFile[path] = true
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil || f == nil {
				continue
			}
			for _, spec := range f.Imports {
				imp, ok := importPath(spec)
				if !ok {
					continue
				}
				testImp[imp] = true
			}
		}
	}

	out := map[string]bool{}
	for imp := range testImp {
		if !nonTest[imp] {
			out[imp] = true
		}
	}
	return out
}

func packageDir(pkg *packages.Package) string {
	if pkg == nil {
		return ""
	}
	files := pkg.GoFiles
	if len(files) == 0 {
		files = pkg.CompiledGoFiles
	}
	if len(files) == 0 {
		return ""
	}
	return filepath.Dir(files[0])
}

// hasFullImporterVisibility reports whether this scan can see every package
// that could legally import pkg within its module. The test-only-import
// heuristic is only applied when that is true.
func (p *Program) hasFullImporterVisibility(pkg *packages.Package) bool {
	if pkg == nil {
		return false
	}
	for _, root := range p.roots {
		if isTestdataPath(root) {
			return true
		}
	}
	if pkg.Module != nil && pkg.Module.Dir != "" {
		modDir := filepath.Clean(pkg.Module.Dir)
		for _, root := range p.roots {
			if isDirAncestorOrEqual(filepath.Clean(root), modDir) {
				return true
			}
		}
	}
	if dir := packageDir(pkg); dir != "" {
		if parent, ok := internalScopeParent(dir); ok {
			for _, root := range p.roots {
				if isDirAncestorOrEqual(filepath.Clean(root), parent) {
					return true
				}
			}
		}
	}
	return false
}

func isDirAncestorOrEqual(anc, path string) bool {
	if anc == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(anc, path)
	if err != nil {
		return false
	}
	return rel == "." || !strings.HasPrefix(rel, "..")
}

// internalScopeParent is the directory that contains the innermost "internal"
// path segment of dir. Go only allows importers under that parent.
func internalScopeParent(dir string) (string, bool) {
	dir = filepath.Clean(dir)
	internalDir := ""
	for d := dir; ; {
		if filepath.Base(d) == "internal" {
			internalDir = d
			break
		}
		next := filepath.Dir(d)
		if next == d {
			break
		}
		d = next
	}
	if internalDir == "" {
		return "", false
	}
	parent := filepath.Dir(internalDir)
	if parent == "" || parent == internalDir {
		return "", false
	}
	return parent, true
}

func importPath(spec *ast.ImportSpec) (string, bool) {
	if spec == nil || spec.Path == nil {
		return "", false
	}
	s, err := strconv.Unquote(spec.Path.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func collectPackageDirs(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != root && (name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
			return filepath.SkipDir
		}
		if hasGoFiles(path) {
			dirs = append(dirs, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return []string{root}, nil
	}
	return dirs, nil
}

func hasGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}
