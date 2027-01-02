package extract

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Extract type-checks the Go packages under paths and returns the HTTP routes
// they register. Engine may be "", "auto", "stdlib", "gorilla", "gin", "chi", or "httprouter".
func Extract(paths []string, opts Options) (*Spec, error) {
	prog, err := LoadWithOptions(paths, opts)
	if err != nil {
		return nil, err
	}
	return prog.Extract(opts)
}

// Extract walks the loaded packages and returns a normalized spec.
func (p *Program) Extract(opts Options) (*Spec, error) {
	engine := strings.ToLower(strings.TrimSpace(opts.Engine))
	if engine == "" || engine == "detect" {
		engine = "auto"
	}
	switch engine {
	case "auto", "stdlib", "gorilla", "gin", "chi", "httprouter":
	default:
		return nil, fmt.Errorf("unknown engine %q (want auto, stdlib, gorilla, gin, chi, or httprouter)", opts.Engine)
	}

	p.opts = opts
	p.warnings = nil
	p.skipped = p.computeSkipped()
	// Middleware collected during a previous Extract can leak onto routes
	// after a package is excluded. Rebuild from the current package filter.
	p.routerUses = make(map[string][]gorillaMW)
	p.chiUsesCollected = false
	p.wrappers = nil
	p.wrapperDecl = nil
	p.wrapperLit = nil
	p.wrapperHitsCache = nil
	p.wrapperHitsDone = false
	p.chiWraps = nil
	p.chiWrapMeth = nil
	p.chiWrapGroup = nil
	p.chiWrapMount = nil
	p.chiWrapMountedFns = nil
	p.chiWrapNonMountFns = nil
	p.chiWrapArgBinds = nil
	p.chiWrapsDone = false
	p.handlerInspectCache = nil
	p.queryHelperCache = nil
	p.chiHandlerInitCache = nil

	schemas := make(map[string]*Schema)
	var routes []Route

	if engine == "auto" || engine == "stdlib" {
		routes = append(routes, p.detectStdlib(schemas)...)
	}
	if engine == "auto" || engine == "gorilla" {
		if engine == "gorilla" || p.importsPath(pkgGorillaMux) {
			routes = append(routes, p.detectGorilla(schemas)...)
		}
	}
	if engine == "auto" || engine == "gin" {
		if engine == "gin" || p.importsPath(pkgGin) {
			routes = append(routes, p.detectGin(schemas)...)
		}
	}
	if engine == "auto" || engine == "chi" {
		if engine == "chi" || p.importsChi() {
			routes = append(routes, p.detectChi(schemas)...)
		}
	}
	if engine == "auto" || engine == "httprouter" {
		if engine == "httprouter" || p.importsHttpRouter() {
			routes = append(routes, p.detectHttpRouter(schemas)...)
		}
	}

	p.reclaimGinRequestOnlySchemas(schemas, routes)

	deduped, mergeWarns := dedupRoutes(routes, schemas)
	if len(mergeWarns) > 0 {
		p.warnings = append(p.warnings, mergeWarns...)
	}
	spec := &Spec{
		Title:           p.title(),
		Version:         "1.0.0",
		Routes:          deduped,
		Schemas:         schemas,
		SecuritySchemes: collectSecuritySchemes(deduped),
		Warnings:        sortedWarnings(p.warnings),
	}
	return spec, nil
}

func sortedWarnings(warnings []string) []string {
	out := unique(append([]string(nil), warnings...))
	sort.Strings(out)
	return out
}

func (p *Program) title() string {
	if len(p.roots) > 0 {
		base := filepath.Base(p.roots[0])
		if base != "" && base != "." && base != string(filepath.Separator) && base != "testdata" {
			return base
		}
	}
	for _, pkg := range p.pkgs {
		if pkg.Module != nil && pkg.Module.Path != "" {
			base := defaultPkgName(pkg.Module.Path)
			if base != "" && base != "." {
				return base
			}
		}
	}
	return "API"
}

func dedupRoutes(routes []Route, schemas map[string]*Schema) ([]Route, []string) {
	type key struct{ method, path string }
	seen := make(map[key]int, len(routes))
	var out []Route
	var warnings []string
	for _, r := range routes {
		if r.Path == "" {
			r.Path = "/"
		}
		r.Method = strings.ToUpper(r.Method)
		r.Params = filterParamsToPathTemplate(r.Params, r.Path)
		k := key{r.Method, r.Path}
		if i, ok := seen[k]; ok {
			merged, warn := mergeRoute(out[i], r, schemas)
			out[i] = merged
			if warn != "" {
				warnings = append(warnings, warn)
			}
			continue
		}
		seen[k] = len(out)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return methodOrder(out[i].Method) < methodOrder(out[j].Method)
	})
	for i := range out {
		out[i].Params = sortedParams(out[i].Params)
		out[i].Responses = sortedResponses(out[i].Responses)
		for j := range out[i].Responses {
			out[i].Responses[j].Headers = sortedHeaders(out[i].Responses[j].Headers)
		}
	}
	return out, warnings
}

func sortMethods(methods []string) []string {
	methods = unique(methods)
	sort.SliceStable(methods, func(i, j int) bool {
		oi, oj := methodOrder(methods[i]), methodOrder(methods[j])
		if oi != oj {
			return oi < oj
		}
		return methods[i] < methods[j]
	})
	return methods
}

func sortedParams(params []Param) []Param {
	if len(params) == 0 {
		return params
	}
	out := append([]Param(nil), params...)
	sort.SliceStable(out, func(i, j int) bool {
		oi, oj := paramInOrder(out[i].In), paramInOrder(out[j].In)
		if oi != oj {
			return oi < oj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func paramInOrder(in string) int {
	switch in {
	case InPath:
		return 1
	case InQuery:
		return 2
	case InHeader:
		return 3
	default:
		return 9
	}
}

func sortedResponses(resps []Response) []Response {
	if len(resps) == 0 {
		return resps
	}
	out := append([]Response(nil), resps...)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Status < out[j].Status
	})
	return out
}

func sortedHeaders(headers []Header) []Header {
	if len(headers) == 0 {
		return headers
	}
	out := append([]Header(nil), headers...)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func mergeRoute(a, b Route, schemas map[string]*Schema) (Route, string) {
	warn := independentPathParamUnionWarning(a.Params, b.Params)
	a.Params = mergeParams(a.Params, b.Params)
	a.Responses = mergeResponses(a.Responses, b.Responses, schemas)
	if a.RequestBody == nil {
		a.RequestBody = b.RequestBody
	}
	if a.Summary == "" {
		a.Summary = b.Summary
	}
	if a.Description == "" {
		a.Description = b.Description
	}
	if a.Name == "" {
		a.Name = b.Name
	}
	if a.Framework == "" {
		a.Framework = b.Framework
	}
	a.Security = mergeSecurity(a.Security, b.Security)
	a.matcherHeaders = mergeHeaderNames(a.matcherHeaders, b.matcherHeaders)
	a.MethodDefaulted = a.MethodDefaulted && b.MethodDefaulted
	a.fromChiWrap = a.fromChiWrap || b.fromChiWrap
	return a, warn
}

const independentPathParamUnionMsg = "warning: merged routes constrain multiple path parameters together; per-parameter union may accept combinations no branch accepts"

func independentPathParamUnionWarning(a, b []Param) string {
	src := make(map[string]string)
	for _, p := range b {
		if p.In == InPath && p.Pattern != "" {
			src[p.Name] = p.Pattern
		}
	}
	n := 0
	for _, p := range a {
		if p.In != InPath || p.Pattern == "" {
			continue
		}
		if s, ok := src[p.Name]; ok && s != p.Pattern {
			n++
			if n >= 2 {
				return independentPathParamUnionMsg
			}
		}
	}
	return ""
}

func methodOrder(m string) int {
	switch m {
	case "GET":
		return 1
	case "HEAD":
		return 2
	case "POST":
		return 3
	case "PUT":
		return 4
	case "PATCH":
		return 5
	case "DELETE":
		return 6
	case "OPTIONS":
		return 7
	case "TRACE":
		return 8
	case "CONNECT":
		return 9
	default:
		return 50
	}
}
