package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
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
	return skipped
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
