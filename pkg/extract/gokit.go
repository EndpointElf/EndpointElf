package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const pkgGoKitHTTP = "github.com/go-kit/kit/transport/http"
const pkgErrors = "errors"
const pkgReflect = "reflect"

type goKitServer struct {
	pkg      *packages.Package
	endpoint ast.Expr
	encoder  ast.Expr
	options  []ast.Expr
	spread   bool
	bind     map[types.Object]exprBinding
}

type exprBinding struct {
	pkg  *packages.Package
	expr ast.Expr
}

// newServerSeenKey identifies a NewServer call together with the helper
// parameter bindings that reach it. Call position alone is not enough: two
// factory branches may invoke the same helper with different endpoints.
type newServerSeenKey struct {
	pos    token.Pos
	bindID string
}

type encoderWriteKind int

const (
	encodeUnknown encoderWriteKind = iota
	encodeDirect
	encodeWrapped
)

type encoderWrite struct {
	kind      encoderWriteKind
	keys      []string
	errorPath bool
}

type goKitOverlay struct {
	sch      *Schema
	ct       string
	wrap     bool
	wrapKeys []string
}

func isGoKitTransportHTTP(path string) bool {
	return path == pkgGoKitHTTP
}

func (p *Program) applyGoKitEndpointResponses(pkg *packages.Package, expr ast.Expr, info *handlerInfo, schemas map[string]*Schema) {
	srvs := p.findGoKitNewServers(pkg, expr, 0, nil, nil)
	if len(srvs) == 0 {
		return
	}
	var overlays []goKitOverlay
	for _, srv := range srvs {
		ov, ok := p.goKitOverlayFor(srv, *info, schemas)
		if !ok {
			continue
		}
		overlays = append(overlays, ov)
	}
	if combined, ok := combineGoKitOverlays(overlays, schemas); ok {
		applyGoKitSuccessSchema(info, combined.sch, combined.ct)
	}
	var errResps []Response
	for _, srv := range srvs {
		errResps = mergeResponses(errResps, p.collectGoKitErrorResponses(srv, schemas), schemas)
	}
	attachGoKitErrorResponses(info, errResps)
}

func (p *Program) goKitOverlayFor(srv goKitServer, info handlerInfo, schemas map[string]*Schema) (goKitOverlay, bool) {
	encPkg, encExpr := p.resolveBound(srv.pkg, srv.encoder, srv.bind, 0)
	if !p.shouldApplyGoKitOverlay(encPkg, encExpr, info) {
		return goKitOverlay{}, false
	}
	epPkg, epExpr := p.resolveBound(srv.pkg, srv.endpoint, srv.bind, 0)
	found := p.collectEndpointResponseTypes(epPkg, epExpr, srv.bind)
	if len(found) == 0 {
		return goKitOverlay{}, false
	}
	ct := goKitSuccessContentType(info)
	readerText := p.encoderCopiesReader(encPkg, encExpr, srv.bind) ||
		strings.Contains(ct, "text/plain") ||
		strings.Contains(ct, "octet-stream")
	jsonEncode := !readerText && (ct == "" || isJSONContentType(ct))
	sch := p.schemaFromEndpointTypes(found, schemas, readerText, jsonEncode)
	if sch == nil {
		return goKitOverlay{}, false
	}
	if readerText && isStringSchema(sch) {
		if ct == "" {
			ct = "text/plain"
		}
		return goKitOverlay{sch: sch, ct: ct}, true
	}
	write := p.analyzeEncoderWrite(encPkg, encExpr, srv.bind)
	switch write.kind {
	case encodeDirect:
		if ct == "" {
			ct = "application/json"
		}
		return goKitOverlay{sch: sch, ct: ct}, true
	case encodeWrapped:
		if ct == "" {
			ct = "application/json"
		}
		return goKitOverlay{
			sch:      wrapGoKitSchema(write.keys, sch),
			ct:       ct,
			wrap:     true,
			wrapKeys: append([]string(nil), write.keys...),
		}, true
	case encodeUnknown:
		return goKitOverlay{}, false
	default:
		return goKitOverlay{}, false
	}
}

func combineGoKitOverlays(overlays []goKitOverlay, schemas map[string]*Schema) (goKitOverlay, bool) {
	if len(overlays) == 0 {
		return goKitOverlay{}, false
	}
	first := overlays[0]
	var parts []*Schema
	for _, ov := range overlays {
		if ov.sch == nil {
			return goKitOverlay{}, false
		}
		if ov.wrap != first.wrap {
			return goKitOverlay{}, false
		}
		if ov.wrap && !stringSliceEqual(ov.wrapKeys, first.wrapKeys) {
			return goKitOverlay{}, false
		}
		if goKitSchemaKind(ov.sch) != goKitSchemaKind(first.sch) {
			return goKitOverlay{}, false
		}
		if overlayContentFamily(ov.ct) != overlayContentFamily(first.ct) {
			return goKitOverlay{}, false
		}
		parts = append(parts, flattenSchemaParts(ov.sch)...)
	}
	sch := unionGoKitSchemas(parts, schemas)
	if sch == nil {
		return goKitOverlay{}, false
	}
	ct := first.ct
	if ct == "" {
		if isStringSchema(sch) {
			ct = "text/plain"
		} else {
			ct = "application/json"
		}
	}
	return goKitOverlay{sch: sch, ct: ct, wrap: first.wrap, wrapKeys: first.wrapKeys}, true
}

func overlayContentFamily(ct string) string {
	ct = normalizeContentType(ct)
	if strings.Contains(ct, "text/plain") || strings.Contains(ct, "octet-stream") {
		return "text"
	}
	return "json"
}

func goKitSchemaKind(s *Schema) string {
	if isStringSchema(s) {
		return "text"
	}
	return "json"
}

func isStringSchema(s *Schema) bool {
	return s != nil && s.Type == "string" && s.Ref == "" && len(s.AnyOf) == 0 && len(s.OneOf) == 0
}

func flattenSchemaParts(s *Schema) []*Schema {
	if s == nil {
		return nil
	}
	if len(s.AnyOf) > 0 {
		var out []*Schema
		for _, p := range s.AnyOf {
			out = append(out, flattenSchemaParts(p)...)
		}
		return out
	}
	if len(s.OneOf) > 0 {
		var out []*Schema
		for _, p := range s.OneOf {
			out = append(out, flattenSchemaParts(p)...)
		}
		return out
	}
	return []*Schema{s}
}

func unionGoKitSchemas(parts []*Schema, schemas map[string]*Schema) *Schema {
	parts = coalesceEquivalentSchemas(parts, schemas)
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &Schema{AnyOf: parts}
}

func wrapGoKitSchema(keys []string, inner *Schema) *Schema {
	if inner == nil {
		return nil
	}
	if len(keys) == 0 {
		return inner
	}
	props := make([]Prop, 0, len(keys))
	for _, k := range keys {
		props = append(props, Prop{Name: k, Schema: inner})
	}
	return &Schema{Type: "object", Properties: props}
}

func stringSliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (p *Program) shouldApplyGoKitOverlay(pkg *packages.Package, encoder ast.Expr, info handlerInfo) bool {
	sig := signatureOf(p.typeOf(pkg, encoder))
	if sig != nil && sig.Params().Len() >= 3 {
		if !isEmptyInterface(sig.Params().At(2).Type()) {
			return false
		}
		return true
	}
	return goKitSuccessSchemaUntyped(info)
}

func (p *Program) findGoKitNewServers(pkg *packages.Package, expr ast.Expr, depth int, bind map[types.Object]exprBinding, seen map[newServerSeenKey]bool) []goKitServer {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	if seen == nil {
		seen = map[newServerSeenKey]bool{}
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CallExpr:
		if p.isGoKitNewServer(pkg, e) && len(e.Args) >= 3 {
			key := newServerSeenKey{pos: e.Pos(), bindID: bindFingerprint(bind)}
			if e.Pos().IsValid() && seen[key] {
				return nil
			}
			if e.Pos().IsValid() {
				seen[key] = true
			}
			return []goKitServer{{
				pkg:      pkg,
				endpoint: e.Args[0],
				encoder:  e.Args[2],
				options:  append([]ast.Expr(nil), e.Args[3:]...),
				spread:   e.Ellipsis != token.NoPos && len(e.Args) > 3,
				bind:     bind,
			}}
		}
		if p.isTypeConversion(pkg, e) && len(e.Args) == 1 {
			return p.findGoKitNewServers(pkg, e.Args[0], depth+1, bind, seen)
		}
		return p.findGoKitNewServersFromCallReturns(pkg, e, depth+1, bind, seen)
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return nil
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e), e); init != nil {
			return p.findGoKitNewServers(pkg, init, depth+1, bind, seen)
		}
	case *ast.SelectorExpr:
		if pkg.TypesInfo == nil {
			return nil
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e.Sel), e); init != nil {
			return p.findGoKitNewServers(pkg, init, depth+1, bind, seen)
		}
	case *ast.UnaryExpr:
		return p.findGoKitNewServers(pkg, e.X, depth+1, bind, seen)
	}
	return nil
}

func (p *Program) findGoKitNewServersFromCallReturns(pkg *packages.Package, call *ast.CallExpr, depth int, bind map[types.Object]exprBinding, seen map[newServerSeenKey]bool) []goKitServer {
	nextBind := bind
	if obj := p.objectOf(pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			if sig, ok := fn.Type().(*types.Signature); ok {
				nextBind = withExprBind(bind, pkg, sig.Params(), call.Args)
			}
		}
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		if ft := lit.Type; ft != nil && pkg.TypesInfo != nil {
			if tv, ok := pkg.TypesInfo.Types[ft]; ok {
				if sig, ok := tv.Type.(*types.Signature); ok {
					nextBind = withExprBind(bind, pkg, sig.Params(), call.Args)
				}
			}
		}
		return p.findGoKitNewServersFromReturns(pkg, lit.Body, depth, nextBind, seen)
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil {
			return p.findGoKitNewServersFromReturns(pkg2, decl.Body, depth, nextBind, seen)
		}
	}
	if obj != nil {
		if init := p.findObjAssign(pkg, obj, call.Fun); init != nil {
			if lit, ok := unparen(init).(*ast.FuncLit); ok {
				return p.findGoKitNewServersFromReturns(pkg, lit.Body, depth, nextBind, seen)
			}
		}
	}
	return nil
}

func (p *Program) findGoKitNewServersFromReturns(pkg *packages.Package, body *ast.BlockStmt, depth int, bind map[types.Object]exprBinding, seen map[newServerSeenKey]bool) []goKitServer {
	if body == nil {
		return nil
	}
	var found []goKitServer
	ast.Inspect(body, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ret, isRet := n.(*ast.ReturnStmt)
		if !isRet {
			return true
		}
		for _, r := range ret.Results {
			found = append(found, p.findGoKitNewServers(pkg, r, depth, bind, seen)...)
		}
		return true
	})
	return found
}

func bindFingerprint(bind map[types.Object]exprBinding) string {
	if len(bind) == 0 {
		return ""
	}
	parts := make([]string, 0, len(bind))
	for obj, b := range bind {
		op, ep := token.NoPos, token.NoPos
		if obj != nil {
			op = obj.Pos()
		}
		if b.expr != nil {
			ep = b.expr.Pos()
		}
		parts = append(parts, strconv.Itoa(int(op))+"."+strconv.Itoa(int(ep)))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func withExprBind(bind map[types.Object]exprBinding, pkg *packages.Package, params *types.Tuple, args []ast.Expr) map[types.Object]exprBinding {
	if params == nil || params.Len() == 0 || len(args) == 0 {
		return bind
	}
	out := make(map[types.Object]exprBinding, len(bind)+params.Len())
	for k, v := range bind {
		out[k] = v
	}
	n := params.Len()
	if len(args) < n {
		n = len(args)
	}
	for i := 0; i < n; i++ {
		param := params.At(i)
		if param == nil || args[i] == nil {
			continue
		}
		if _, exists := out[param]; exists {
			continue
		}
		out[param] = exprBinding{pkg: pkg, expr: args[i]}
	}
	return out
}

func (p *Program) resolveBound(pkg *packages.Package, expr ast.Expr, bind map[types.Object]exprBinding, depth int) (*packages.Package, ast.Expr) {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return pkg, expr
	}
	expr = unparen(expr)
	id, ok := expr.(*ast.Ident)
	if !ok || pkg.TypesInfo == nil || len(bind) == 0 {
		return pkg, expr
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return pkg, expr
	}
	b, ok := bind[obj]
	if !ok || b.expr == nil {
		return pkg, expr
	}
	nextPkg := b.pkg
	if nextPkg == nil {
		nextPkg = pkg
	}
	return p.resolveBound(nextPkg, b.expr, bind, depth+1)
}

func (p *Program) isTypeConversion(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || len(call.Args) != 1 {
		return false
	}
	_, ok := p.objectOf(pkg, call.Fun).(*types.TypeName)
	return ok
}

func (p *Program) isGoKitNewServer(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "NewServer" {
		return false
	}
	if isGoKitTransportHTTP(sc.PkgPath) {
		return true
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && p.isPkgName(pkg, sel.X, pkgGoKitHTTP) {
		return true
	}
	return false
}

func isEndpointSignature(t types.Type) bool {
	sig := signatureOf(t)
	if sig == nil || sig.Results().Len() != 2 {
		return false
	}
	return isErrorType(sig.Results().At(1).Type())
}

func isErrorType(t types.Type) bool {
	if t == nil {
		return false
	}
	errObj := types.Universe.Lookup("error")
	if errObj == nil {
		return false
	}
	if types.Identical(t, errObj.Type()) {
		return true
	}
	iface, ok := errObj.Type().Underlying().(*types.Interface)
	if !ok {
		return false
	}
	return types.Implements(t, iface)
}

func signatureOf(t types.Type) *types.Signature {
	if t == nil {
		return nil
	}
	t = deref(types.Unalias(t))
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	sig, _ := t.(*types.Signature)
	return sig
}

func isEmptyInterface(t types.Type) bool {
	if t == nil {
		return false
	}
	iface, ok := types.Unalias(t).Underlying().(*types.Interface)
	return ok && iface.Empty()
}

func (p *Program) collectEndpointResponseTypes(pkg *packages.Package, expr ast.Expr, bind map[types.Object]exprBinding) []types.Type {
	var success, errorPath []types.Type
	for _, ep := range p.resolveEndpoint(pkg, expr, 0, bind) {
		s, e := p.endpointResultTypes(ep)
		success = append(success, s...)
		errorPath = append(errorPath, e...)
	}
	return pickEndpointTypes(success, errorPath)
}

func pickEndpointTypes(success, errorPath []types.Type) []types.Type {
	suc := uniqueTypes(success)
	if len(suc) > 0 {
		return suc
	}
	return uniqueTypes(errorPath)
}

func uniqueTypes(ts []types.Type) []types.Type {
	seen := map[string]bool{}
	var out []types.Type
	for _, t := range ts {
		if t == nil {
			continue
		}
		k := types.TypeString(deref(t), func(pkg *types.Package) string {
			if pkg == nil {
				return ""
			}
			return pkg.Path()
		})
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return out
}

func (p *Program) resolveEndpoint(pkg *packages.Package, expr ast.Expr, depth int, bind map[types.Object]exprBinding) []resolvedHandler {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	pkg, expr = p.resolveBound(pkg, expr, bind, 0)
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.FuncLit:
		return []resolvedHandler{{
			pkg:  pkg,
			file: p.fileContaining(pkg, e.Pos()),
			body: e.Body,
			fn:   e,
			name: "endpointLit",
		}}
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return nil
		}
		return p.resolveEndpointObj(pkg, pkg.TypesInfo.ObjectOf(e), e, depth, bind)
	case *ast.SelectorExpr:
		if pkg.TypesInfo != nil {
			if hs := p.resolveEndpointObj(pkg, pkg.TypesInfo.ObjectOf(e.Sel), e, depth, bind); len(hs) > 0 {
				return hs
			}
		}
		if t := p.typeOf(pkg, e.X); t != nil {
			if fn := lookupMethod(t, e.Sel.Name); fn != nil {
				return p.resolveEndpointObj(pkg, fn, e, depth, bind)
			}
		}
	case *ast.CallExpr:
		if lit, ok := unparen(e.Fun).(*ast.FuncLit); ok {
			return p.endpointsFromBody(pkg, lit.Body, depth+1, bind)
		}
		if obj := p.objectOf(pkg, e.Fun); obj != nil {
			if fn, ok := obj.(*types.Func); ok {
				if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
					if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1, bind); len(hs) > 0 {
						return hs
					}
					if isEndpointSignature(fn.Type()) {
						return []resolvedHandler{{
							pkg:  pkg2,
							file: p.fileContaining(pkg2, decl.Pos()),
							body: decl.Body,
							fn:   decl,
							name: decl.Name.Name,
						}}
					}
				}
			}
			if init := p.findObjAssign(pkg, obj, e.Fun); init != nil {
				if hs := p.resolveEndpoint(pkg, init, depth+1, bind); len(hs) > 0 {
					return hs
				}
			}
		}
	}
	return nil
}

func (p *Program) resolveEndpointObj(pkg *packages.Package, obj types.Object, use ast.Expr, depth int, bind map[types.Object]exprBinding) []resolvedHandler {
	if obj == nil {
		return nil
	}
	if b, ok := bind[obj]; ok && b.expr != nil {
		nextPkg := b.pkg
		if nextPkg == nil {
			nextPkg = pkg
		}
		return p.resolveEndpoint(nextPkg, b.expr, depth+1, bind)
	}
	switch obj := obj.(type) {
	case *types.Func:
		pkg2, decl := p.findFuncDecl(obj)
		if decl == nil {
			return nil
		}
		if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1, bind); len(hs) > 0 && !isEndpointSignature(obj.Type()) {
			return hs
		}
		if isEndpointSignature(obj.Type()) {
			return []resolvedHandler{{
				pkg:  pkg2,
				file: p.fileContaining(pkg2, decl.Pos()),
				body: decl.Body,
				fn:   decl,
				name: decl.Name.Name,
			}}
		}
		if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1, bind); len(hs) > 0 {
			return hs
		}
	case *types.Var:
		if init := p.findObjAssign(pkg, obj, use); init != nil {
			return p.resolveEndpoint(pkg, init, depth+1, bind)
		}
	}
	return nil
}

func (p *Program) endpointsFromBody(pkg *packages.Package, body *ast.BlockStmt, depth int, bind map[types.Object]exprBinding) []resolvedHandler {
	if body == nil {
		return nil
	}
	var out []resolvedHandler
	ast.Inspect(body, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		for _, r := range ret.Results {
			out = append(out, p.resolveEndpoint(pkg, r, depth, bind)...)
		}
		return true
	})
	return out
}

func (p *Program) endpointResultTypes(ep resolvedHandler) (success, errorPath []types.Type) {
	if ep.body == nil {
		return nil, nil
	}
	okVars := map[types.Object]bool{}
	p.walkEndpointStmts(ep.pkg, ep.body.List, false, &success, &errorPath, okVars)
	return success, errorPath
}

func (p *Program) walkEndpointStmts(pkg *packages.Package, stmts []ast.Stmt, inErr bool, success, errorPath *[]types.Type, okVars map[types.Object]bool) {
	if okVars == nil {
		okVars = map[types.Object]bool{}
	}
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			p.recordCommaOk(pkg, s, okVars)
		case *ast.DeclStmt:
			p.recordCommaOkDecl(pkg, s, okVars)
		case *ast.ReturnStmt:
			t, errNonNil := p.responseTypeFromReturn(pkg, s)
			if t == nil {
				continue
			}
			if inErr || errNonNil {
				*errorPath = append(*errorPath, t)
			} else {
				*success = append(*success, t)
			}
		case *ast.IfStmt:
			postInit := copyOkVars(okVars)
			if s.Init != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Init}, inErr, success, errorPath, postInit)
			}
			kind := p.condErrorKind(pkg, s.Cond, postInit)
			bodyErr, elseErr := inErr, inErr
			if !inErr {
				if kind > 0 {
					bodyErr = true
				} else if kind < 0 {
					elseErr = true
				}
			}
			mergeOkClears(okVars, postInit)
			if s.Body != nil {
				bodyOk := copyOkVars(postInit)
				p.walkEndpointStmts(pkg, s.Body.List, bodyErr, success, errorPath, bodyOk)
				mergeOkClears(okVars, bodyOk)
			}
			switch el := s.Else.(type) {
			case *ast.BlockStmt:
				elseOk := copyOkVars(postInit)
				p.walkEndpointStmts(pkg, el.List, elseErr, success, errorPath, elseOk)
				mergeOkClears(okVars, elseOk)
			case *ast.IfStmt:
				elseOk := copyOkVars(postInit)
				p.walkEndpointStmts(pkg, []ast.Stmt{el}, elseErr, success, errorPath, elseOk)
				mergeOkClears(okVars, elseOk)
			}
		case *ast.BlockStmt:
			p.walkEndpointStmts(pkg, s.List, inErr, success, errorPath, okVars)
		case *ast.ForStmt:
			if s.Init != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Init}, inErr, success, errorPath, okVars)
			}
			if s.Post != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Post}, inErr, success, errorPath, okVars)
			}
			if s.Body != nil {
				p.walkEndpointStmts(pkg, s.Body.List, inErr, success, errorPath, okVars)
			}
		case *ast.RangeStmt:
			p.recordRangeAssign(pkg, s, okVars)
			if s.Body != nil {
				p.walkEndpointStmts(pkg, s.Body.List, inErr, success, errorPath, okVars)
			}
		case *ast.SwitchStmt:
			postInit := copyOkVars(okVars)
			if s.Init != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Init}, inErr, success, errorPath, postInit)
			}
			mergeOkClears(okVars, postInit)
			p.walkEndpointSwitch(pkg, s.Body, inErr, success, errorPath, postInit, okVars)
		case *ast.TypeSwitchStmt:
			postInit := copyOkVars(okVars)
			if s.Init != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Init}, inErr, success, errorPath, postInit)
			}
			if s.Assign != nil {
				p.walkEndpointStmts(pkg, []ast.Stmt{s.Assign}, inErr, success, errorPath, postInit)
			}
			mergeOkClears(okVars, postInit)
			p.walkEndpointSwitch(pkg, s.Body, inErr, success, errorPath, postInit, okVars)
		}
	}
}

func (p *Program) walkEndpointSwitch(pkg *packages.Package, body *ast.BlockStmt, inErr bool, success, errorPath *[]types.Type, caseBase, dst map[types.Object]bool) {
	if body == nil {
		return
	}
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		ccOk := copyOkVars(caseBase)
		p.walkEndpointStmts(pkg, cc.Body, inErr, success, errorPath, ccOk)
		mergeOkClears(dst, ccOk)
	}
}

// mergeOkClears drops ok provenance from dst for any variable that src no
// longer tracks. Branch copies are merged this way so a non-comma-ok
// reassignment in any if/switch branch (including a taken-or-not if body)
// is visible after the statement.
func mergeOkClears(dst, src map[types.Object]bool) {
	if dst == nil {
		return
	}
	if src == nil {
		for obj := range dst {
			delete(dst, obj)
		}
		return
	}
	for obj := range dst {
		if !src[obj] {
			delete(dst, obj)
		}
	}
}

func copyOkVars(m map[types.Object]bool) map[types.Object]bool {
	out := make(map[types.Object]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (p *Program) recordCommaOk(pkg *packages.Package, s *ast.AssignStmt, okVars map[types.Object]bool) {
	if s == nil || pkg == nil || pkg.TypesInfo == nil {
		return
	}
	if len(s.Lhs) == 2 && len(s.Rhs) == 1 && isCommaOkRHS(s.Rhs[0]) {
		p.clearOkIdent(pkg, s.Lhs[0], okVars)
		p.setOkIdent(pkg, s.Lhs[1], okVars)
		return
	}
	for _, lhs := range s.Lhs {
		p.clearOkIdent(pkg, lhs, okVars)
	}
}

func (p *Program) recordCommaOkDecl(pkg *packages.Package, s *ast.DeclStmt, okVars map[types.Object]bool) {
	if s == nil {
		return
	}
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		if len(vs.Names) == 2 && len(vs.Values) == 1 && isCommaOkRHS(vs.Values[0]) {
			p.clearOkIdent(pkg, vs.Names[0], okVars)
			p.setOkIdent(pkg, vs.Names[1], okVars)
			continue
		}
		for _, name := range vs.Names {
			p.clearOkIdent(pkg, name, okVars)
		}
	}
}

func (p *Program) recordRangeAssign(pkg *packages.Package, s *ast.RangeStmt, okVars map[types.Object]bool) {
	if s == nil {
		return
	}
	if s.Key != nil {
		p.clearOkIdent(pkg, s.Key, okVars)
	}
	if s.Value != nil {
		p.clearOkIdent(pkg, s.Value, okVars)
	}
}

func (p *Program) setOkIdent(pkg *packages.Package, expr ast.Expr, okVars map[types.Object]bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil || okVars == nil {
		return
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || id.Name == "_" {
		return
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj != nil {
		okVars[obj] = true
	}
}

func (p *Program) clearOkIdent(pkg *packages.Package, expr ast.Expr, okVars map[types.Object]bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil || okVars == nil {
		return
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || id.Name == "_" {
		return
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj != nil {
		delete(okVars, obj)
	}
}

func isCommaOkRHS(expr ast.Expr) bool {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.TypeAssertExpr:
		return true
	case *ast.IndexExpr, *ast.IndexListExpr:
		return true
	case *ast.UnaryExpr:
		return e.Op == token.ARROW
	}
	return false
}

// condErrorKind reports whether expr is an error-path condition.
// 1 = error path (err != nil, !ok from comma-ok), -1 = success path (err == nil), 0 = unknown.
func (p *Program) condErrorKind(pkg *packages.Package, expr ast.Expr, okVars map[types.Object]bool) int {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			id, ok := unparen(e.X).(*ast.Ident)
			if !ok {
				return 0
			}
			if pkg != nil && pkg.TypesInfo != nil {
				if obj := pkg.TypesInfo.ObjectOf(id); obj != nil && okVars[obj] {
					return 1
				}
			}
			return 0
		}
	case *ast.BinaryExpr:
		if e.Op != token.NEQ && e.Op != token.EQL {
			return 0
		}
		var other ast.Expr
		switch {
		case isNilExpr(e.X):
			other = e.Y
		case isNilExpr(e.Y):
			other = e.X
		default:
			return 0
		}
		if !isErrorType(p.typeOf(pkg, other)) {
			return 0
		}
		if e.Op == token.NEQ {
			return 1
		}
		return -1
	}
	return 0
}

func isNilExpr(expr ast.Expr) bool {
	expr = unparen(expr)
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

func (p *Program) responseTypeFromReturn(pkg *packages.Package, ret *ast.ReturnStmt) (types.Type, bool) {
	if ret == nil || len(ret.Results) == 0 {
		return nil, false
	}
	errNonNil := false
	if len(ret.Results) >= 2 {
		errNonNil = p.errorExprNonNil(pkg, ret.Results[1])
	}
	t := p.concreteTypeOf(pkg, ret.Results[0])
	return t, errNonNil
}

func (p *Program) errorExprNonNil(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	if isNilExpr(expr) {
		return false
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		sc := p.resolveCall(pkg, e)
		switch sc.Name {
		case "New", "Errorf":
			if sc.PkgPath == pkgErrors || sc.PkgPath == pkgFmt || strings.HasSuffix(sc.PkgPath, "/errors") {
				return true
			}
		}
		return false
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return p.errorExprNonNil(pkg, e.X)
		}
	case *ast.CompositeLit:
		return isErrorType(p.typeOf(pkg, e))
	}
	return false
}

func (p *Program) concreteTypeOf(pkg *packages.Package, expr ast.Expr) types.Type {
	return p.concreteTypeOfVisited(pkg, expr, make(map[types.Object]bool), 0)
}

func (p *Program) concreteTypeOfVisited(pkg *packages.Package, expr ast.Expr, visited map[types.Object]bool, depth int) types.Type {
	if expr == nil || depth > maxHandlerDepth*4 {
		return nil
	}
	expr = unparen(expr)
	if isNilExpr(expr) {
		return nil
	}
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			if t := p.concreteTypeOfVisited(pkg, e.X, visited, depth+1); t != nil {
				return t
			}
		}
	case *ast.TypeAssertExpr:
		if e.Type != nil {
			if t := p.typeOf(pkg, e.Type); isConcreteResponseType(t) {
				return t
			}
		}
	}
	t := p.typeOf(pkg, expr)
	if tuple, ok := t.(*types.Tuple); ok && tuple.Len() > 0 {
		t = tuple.At(0).Type()
	}
	if isConcreteResponseType(t) {
		return t
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	obj := pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil
	}
	if visited[obj] {
		return nil
	}
	visited[obj] = true
	if init := p.findObjAssign(pkg, obj, ident); init != nil {
		if ct := p.concreteTypeOfVisited(pkg, init, visited, depth+1); isConcreteResponseType(ct) {
			return ct
		}
	}
	return nil
}

func isConcreteResponseType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	switch u := t.(type) {
	case *types.Pointer:
		return isConcreteResponseType(u.Elem())
	case *types.Interface:
		return false
	case *types.Named:
		if _, ok := u.Underlying().(*types.Interface); ok {
			// Named interfaces such as io.Reader are kept so text encoders
			// can recover a string body.
			return true
		}
		return true
	case *types.Struct, *types.Slice, *types.Array, *types.Map, *types.Basic:
		return true
	}
	return false
}

func (p *Program) schemaFromEndpointTypes(ts []types.Type, schemas map[string]*Schema, readerText bool, jsonEncode bool) *Schema {
	var parts []*Schema
	for _, t := range uniqueTypes(ts) {
		orig := types.Unalias(t)
		_, wasPtr := orig.(*types.Pointer)
		t = deref(orig)
		if readerText && implementsIOReader(t) {
			parts = append(parts, &Schema{Type: "string"})
			continue
		}
		if isEmptyInterface(t) {
			continue
		}
		var s *Schema
		if jsonEncode {
			// Pointer endpoint values are addressable for MarshalJSON, but
			// the JSON body is the pointed-to shape (not nullable).
			s = p.schemaOfEncodeAddr(t, schemas, wasPtr)
		} else {
			s = p.schemaOf(t, schemas)
		}
		if s != nil {
			parts = append(parts, s)
		}
	}
	return unionGoKitSchemas(parts, schemas)
}

func coalesceEquivalentSchemas(parts []*Schema, schemas map[string]*Schema) []*Schema {
	var out []*Schema
	for _, s := range parts {
		if s == nil {
			continue
		}
		dup := false
		for _, existing := range out {
			if schemasStructurallyEqual(existing, s, schemas, nil) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

// schemaVisitKey identifies a pair of schemas for cycle detection.
// Named refs are keyed by name; inline schemas by pointer so two inlines
// compared with the same ref are not treated as the same pair.
type schemaVisitKey struct {
	aRef, bRef string
	aPtr, bPtr *Schema
}

func schemaVisitIdent(s *Schema) (ref string, ptr *Schema) {
	if s == nil {
		return "", nil
	}
	if s.Ref != "" {
		return s.Ref, nil
	}
	return "", s
}

func schemaPairKey(a, b *Schema) schemaVisitKey {
	ar, ap := schemaVisitIdent(a)
	br, bp := schemaVisitIdent(b)
	return schemaVisitKey{aRef: ar, bRef: br, aPtr: ap, bPtr: bp}
}

func schemasStructurallyEqual(a, b *Schema, components map[string]*Schema, seen map[schemaVisitKey]bool) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if seen == nil {
		seen = map[schemaVisitKey]bool{}
	}
	key := schemaPairKey(a, b)
	if seen[key] {
		return true
	}
	seen[key] = true
	if a.Ref != "" || b.Ref != "" {
		ar, br := a, b
		if a.Ref != "" {
			if resolved := components[a.Ref]; resolved != nil {
				cp := *resolved
				cp.Ref = ""
				ar = &cp
			} else if b.Ref != a.Ref {
				return false
			}
		}
		if b.Ref != "" {
			if resolved := components[b.Ref]; resolved != nil {
				cp := *resolved
				cp.Ref = ""
				br = &cp
			} else if a.Ref != b.Ref {
				return false
			}
		}
		if a.Ref != "" && b.Ref != "" && a.Ref == b.Ref {
			return true
		}
		return schemasStructurallyEqual(ar, br, components, seen)
	}
	if a.Type != b.Type || a.Format != b.Format || a.Nullable != b.Nullable || a.Pattern != b.Pattern {
		return false
	}
	if !stringSliceSetEqual(a.Required, b.Required) {
		return false
	}
	if !schemasStructurallyEqual(a.Items, b.Items, components, seen) {
		return false
	}
	if !schemasStructurallyEqual(a.Additional, b.Additional, components, seen) {
		return false
	}
	if len(a.Properties) != len(b.Properties) {
		return false
	}
	byName := make(map[string]*Schema, len(b.Properties))
	for _, p := range b.Properties {
		byName[p.Name] = p.Schema
	}
	for _, p := range a.Properties {
		other, ok := byName[p.Name]
		if !ok || !schemasStructurallyEqual(p.Schema, other, components, seen) {
			return false
		}
	}
	if !schemaListEqual(a.AnyOf, b.AnyOf, components, seen) {
		return false
	}
	if !schemaListEqual(a.OneOf, b.OneOf, components, seen) {
		return false
	}
	return true
}

func schemaListEqual(a, b []*Schema, components map[string]*Schema, seen map[schemaVisitKey]bool) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, x := range a {
		matched := false
		for i, y := range b {
			if used[i] {
				continue
			}
			if schemasStructurallyEqual(x, y, components, seen) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func stringSliceSetEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
		if seen[s] < 0 {
			return false
		}
	}
	return true
}

func implementsIOReader(t types.Type) bool {
	if t == nil {
		return false
	}
	if isIOReaderType(t) {
		return true
	}
	candidates := []types.Type{t}
	if _, ok := t.(*types.Pointer); !ok {
		candidates = append(candidates, types.NewPointer(t))
	}
	for _, cand := range candidates {
		ms := types.NewMethodSet(cand)
		for i := 0; i < ms.Len(); i++ {
			obj := ms.At(i).Obj()
			if obj.Name() != "Read" {
				continue
			}
			sig, ok := obj.Type().(*types.Signature)
			if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 2 {
				continue
			}
			if sl, ok := sig.Params().At(0).Type().(*types.Slice); ok {
				if b, ok := sl.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
					return true
				}
			}
		}
	}
	return false
}

func isIOReaderType(t types.Type) bool {
	named := namedOf(t)
	if named == nil || named.Obj() == nil {
		return false
	}
	return named.Obj().Name() == "Reader" && typePkgPath(t) == pkgIO
}

func (p *Program) encoderCopiesReader(pkg *packages.Package, encoder ast.Expr, bind map[types.Object]exprBinding) bool {
	pkg, encoder = p.resolveBound(pkg, encoder, bind, 0)
	for _, h := range p.resolveHandler(pkg, encoder, 0) {
		if h.body == nil {
			continue
		}
		writer, response := encoderFuncParams(h)
		if writer == nil || response == nil {
			continue
		}
		found := false
		ast.Inspect(h.body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sc := p.resolveCall(h.pkg, call)
			if sc.Name != "Copy" || (sc.PkgPath != pkgIO && sc.PkgPath != "") {
				return true
			}
			if len(call.Args) < 2 {
				return true
			}
			if p.exprRefersTo(h.pkg, call.Args[0], writer, nil) && p.exprRefersTo(h.pkg, call.Args[1], response, nil) {
				found = true
				return false
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

func encoderFuncParams(h resolvedHandler) (writer, response types.Object) {
	params := funcParamFields(h.fn)
	if params == nil {
		return nil, nil
	}
	names := namedFieldIdents(params)
	if len(names) < 3 || h.pkg == nil || h.pkg.TypesInfo == nil {
		return nil, nil
	}
	writer = h.pkg.TypesInfo.Defs[names[1]]
	if writer == nil {
		writer = h.pkg.TypesInfo.ObjectOf(names[1])
	}
	response = h.pkg.TypesInfo.Defs[names[2]]
	if response == nil {
		response = h.pkg.TypesInfo.ObjectOf(names[2])
	}
	return writer, response
}

func funcParamFields(fn ast.Node) *ast.FieldList {
	switch n := fn.(type) {
	case *ast.FuncLit:
		if n.Type != nil {
			return n.Type.Params
		}
	case *ast.FuncDecl:
		if n.Type != nil {
			return n.Type.Params
		}
	}
	return nil
}

func namedFieldIdents(fl *ast.FieldList) []*ast.Ident {
	if fl == nil {
		return nil
	}
	var out []*ast.Ident
	for _, field := range fl.List {
		if len(field.Names) == 0 {
			out = append(out, nil)
			continue
		}
		out = append(out, field.Names...)
	}
	return out
}

func (p *Program) exprRefersTo(pkg *packages.Package, expr ast.Expr, target types.Object, visited map[types.Object]bool) bool {
	if expr == nil || target == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident:
		obj := pkg.TypesInfo.ObjectOf(e)
		if obj == nil {
			return false
		}
		if obj == target {
			return true
		}
		if visited[obj] {
			return false
		}
		if visited == nil {
			visited = map[types.Object]bool{}
		}
		visited[obj] = true
		if init := p.findObjAssign(pkg, obj, e); init != nil {
			return p.exprRefersTo(pkg, init, target, visited)
		}
	case *ast.TypeAssertExpr:
		return p.exprRefersTo(pkg, e.X, target, visited)
	case *ast.CallExpr:
		if p.isTypeConversion(pkg, e) && len(e.Args) == 1 {
			return p.exprRefersTo(pkg, e.Args[0], target, visited)
		}
	case *ast.UnaryExpr:
		return p.exprRefersTo(pkg, e.X, target, visited)
	case *ast.ParenExpr:
		return p.exprRefersTo(pkg, e.X, target, visited)
	}
	return false
}

func (p *Program) analyzeEncoderWrite(pkg *packages.Package, encoder ast.Expr, bind map[types.Object]exprBinding) encoderWrite {
	pkg, encoder = p.resolveBound(pkg, encoder, bind, 0)
	var writes []encoderWrite
	for _, h := range p.resolveHandler(pkg, encoder, 0) {
		_, response := encoderFuncParams(h)
		if response == nil {
			continue
		}
		writes = append(writes, p.analyzeEncoderBody(h.pkg, h.body, h.fn, response, 0, false, false)...)
	}
	return mergeEncoderWrites(writes)
}

func (p *Program) analyzeEncoderBody(pkg *packages.Package, body *ast.BlockStmt, fn ast.Node, response types.Object, depth int, inErr, errGuard bool) []encoderWrite {
	if body == nil || response == nil || depth > maxHandlerDepth {
		return nil
	}
	return p.walkEncoderStmts(pkg, body.List, body, fn, response, depth, inErr, errGuard)
}

func (p *Program) walkEncoderStmts(pkg *packages.Package, stmts []ast.Stmt, body *ast.BlockStmt, fn ast.Node, response types.Object, depth int, inErr, errGuard bool) []encoderWrite {
	var writes []encoderWrite
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.IfStmt:
			writes = append(writes, p.walkEncoderIf(pkg, s, body, fn, response, depth, inErr, errGuard)...)
		case *ast.BlockStmt:
			writes = append(writes, p.walkEncoderStmts(pkg, s.List, body, fn, response, depth, inErr, errGuard)...)
		case *ast.ForStmt:
			if s.Body != nil {
				writes = append(writes, p.walkEncoderStmts(pkg, s.Body.List, body, fn, response, depth, inErr, errGuard)...)
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				writes = append(writes, p.walkEncoderStmts(pkg, s.Body.List, body, fn, response, depth, inErr, errGuard)...)
			}
		case *ast.SwitchStmt:
			writes = append(writes, p.walkEncoderSwitch(pkg, s.Body, body, fn, response, depth, inErr, errGuard)...)
		case *ast.TypeSwitchStmt:
			writes = append(writes, p.walkEncoderSwitch(pkg, s.Body, body, fn, response, depth, inErr, errGuard)...)
		default:
			writes = append(writes, p.encoderWritesIn(pkg, s, body, fn, response, depth, inErr, errGuard)...)
			if !inErr && p.stmtSetsNon200Status(pkg, stmt, errGuard) {
				inErr = true
			}
		}
	}
	return writes
}

func (p *Program) walkEncoderIf(pkg *packages.Package, s *ast.IfStmt, body *ast.BlockStmt, fn ast.Node, response types.Object, depth int, inErr, errGuard bool) []encoderWrite {
	if s == nil {
		return nil
	}
	var writes []encoderWrite
	if s.Init != nil {
		writes = append(writes, p.encoderWritesIn(pkg, s.Init, body, fn, response, depth, inErr, errGuard)...)
		if !inErr && p.stmtSetsNon200Status(pkg, s.Init, errGuard) {
			inErr = true
		}
	}
	// Error conditions (err != nil, errorer assertion, !ok) do not themselves
	// make the branch a non-200 path. They only classify a later non-constant
	// WriteHeader as non-200. A body write is non-200 only after a non-200
	// status is actually written.
	bodyGuard, elseGuard := errGuard, errGuard
	kind := p.encoderIfErrorKind(pkg, s)
	if kind > 0 {
		bodyGuard = true
	} else if kind < 0 {
		elseGuard = true
	}
	if s.Body != nil {
		writes = append(writes, p.walkEncoderStmts(pkg, s.Body.List, body, fn, response, depth, inErr, bodyGuard)...)
	}
	switch el := s.Else.(type) {
	case *ast.BlockStmt:
		writes = append(writes, p.walkEncoderStmts(pkg, el.List, body, fn, response, depth, inErr, elseGuard)...)
	case *ast.IfStmt:
		writes = append(writes, p.walkEncoderIf(pkg, el, body, fn, response, depth, inErr, elseGuard)...)
	}
	return writes
}

func (p *Program) walkEncoderSwitch(pkg *packages.Package, swBody *ast.BlockStmt, body *ast.BlockStmt, fn ast.Node, response types.Object, depth int, inErr, errGuard bool) []encoderWrite {
	if swBody == nil {
		return nil
	}
	var writes []encoderWrite
	for _, stmt := range swBody.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		writes = append(writes, p.walkEncoderStmts(pkg, cc.Body, body, fn, response, depth, inErr, errGuard)...)
	}
	return writes
}

func (p *Program) encoderWritesIn(pkg *packages.Package, n ast.Node, body *ast.BlockStmt, fn ast.Node, response types.Object, depth int, inErr, errGuard bool) []encoderWrite {
	if n == nil {
		return nil
	}
	var writes []encoderWrite
	ast.Inspect(n, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if _, isLit := node.(*ast.FuncLit); isLit && node != fn {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if w, hit := p.jsonEncodeWrite(pkg, body, call, response); hit {
			w.errorPath = inErr
			writes = append(writes, w)
			return true
		}
		if fnObj := p.objectOf(pkg, call.Fun); fnObj != nil {
			if callee, ok := fnObj.(*types.Func); ok {
				if pkg2, decl := p.findFuncDecl(callee); decl != nil && decl.Body != nil && decl != fn {
					if next := p.responseArgParam(pkg, call, callee, response); next != nil {
						writes = append(writes, p.analyzeEncoderBody(pkg2, decl.Body, decl, next, depth+1, inErr, errGuard)...)
					}
				}
			}
		}
		return true
	})
	return writes
}

func (p *Program) encoderIfErrorKind(pkg *packages.Package, s *ast.IfStmt) int {
	if s == nil {
		return 0
	}
	okVars := map[types.Object]bool{}
	if s.Init != nil {
		switch init := s.Init.(type) {
		case *ast.AssignStmt:
			p.recordCommaOk(pkg, init, okVars)
		case *ast.DeclStmt:
			p.recordCommaOkDecl(pkg, init, okVars)
		}
	}
	return p.encoderCondKind(pkg, s.Cond, okVars)
}

func (p *Program) encoderCondKind(pkg *packages.Package, expr ast.Expr, okVars map[types.Object]bool) int {
	expr = unparen(expr)
	if k := p.condErrorKind(pkg, expr, okVars); k != 0 {
		return k
	}
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return 0
	}
	if bin.Op != token.LAND {
		return 0
	}
	l := p.encoderCondKind(pkg, bin.X, okVars)
	r := p.encoderCondKind(pkg, bin.Y, okVars)
	if l > 0 || r > 0 {
		return 1
	}
	if l < 0 && r < 0 {
		return -1
	}
	return 0
}

func (p *Program) stmtSetsNon200Status(pkg *packages.Package, stmt ast.Stmt, errGuard bool) bool {
	if stmt == nil {
		return false
	}
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		status, ok := p.encoderStatusArg(pkg, call)
		if !ok {
			return true
		}
		if p.statusArgIsNon200(pkg, status, errGuard) {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) encoderStatusArg(pkg *packages.Package, call *ast.CallExpr) (ast.Expr, bool) {
	if call == nil {
		return nil, false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "WriteHeader" && len(call.Args) == 1 {
		return call.Args[0], true
	}
	if sc.Name == "Error" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(call.Args) >= 3 {
		return call.Args[2], true
	}
	return nil, false
}

func (p *Program) statusArgIsNon200(pkg *packages.Package, status ast.Expr, errGuard bool) bool {
	code, ok := p.intValue(pkg, status)
	if ok {
		return code != http.StatusOK
	}
	// Dynamic status (e.g. WriteHeader(codeFrom(err))) is proven non-200
	// only inside an error-guarded branch when every resolved return of
	// the callee is a concrete status other than 200. Otherwise treat it
	// as a possible 200 so a later Encode(response) can still overlay.
	if !errGuard {
		return false
	}
	res := p.resolveStatusExpr(pkg, status, nil, 0, nil)
	if !res.complete || len(res.codes) == 0 {
		return false
	}
	for _, c := range res.codes {
		if c == http.StatusOK {
			return false
		}
	}
	return true
}

func (p *Program) responseArgParam(pkg *packages.Package, call *ast.CallExpr, fn *types.Func, response types.Object) types.Object {
	if call == nil || fn == nil || response == nil {
		return nil
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return nil
	}
	for i, arg := range call.Args {
		if i >= sig.Params().Len() {
			break
		}
		if p.exprRefersTo(pkg, arg, response, nil) {
			return sig.Params().At(i)
		}
	}
	return nil
}

func (p *Program) jsonEncodeWrite(pkg *packages.Package, body *ast.BlockStmt, call *ast.CallExpr, response types.Object) (encoderWrite, bool) {
	if !p.isJSONEncodeCall(pkg, call) || len(call.Args) == 0 {
		return encoderWrite{}, false
	}
	arg := call.Args[0]
	if p.exprRefersTo(pkg, arg, response, nil) {
		return encoderWrite{kind: encodeDirect}, true
	}
	mapObj := p.identObject(pkg, arg)
	if mapObj == nil {
		// Composite literals, calls, and other non-identifiers are unknown
		// writes (e.g. Encode(map[string]any{"alt": true})). Ignoring them
		// would let a direct Encode(response) on another path overlay.
		return encoderWrite{kind: encodeUnknown}, true
	}
	keys := p.mapWrapKeys(pkg, body, mapObj, response)
	fieldCopy := p.mapIsReflectFieldCopy(pkg, body, response)
	switch {
	case len(keys) > 0 && !fieldCopy:
		return encoderWrite{kind: encodeWrapped, keys: keys}, true
	default:
		return encoderWrite{kind: encodeUnknown}, true
	}
}

func (p *Program) isJSONEncodeCall(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if sc.Name != "Encode" && sc.Name != "Marshal" {
		return false
	}
	if sc.PkgPath == pkgEncodingJSON {
		return true
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if p.isPkgName(pkg, sel.X, pkgEncodingJSON) {
		return true
	}
	if inner, ok := sel.X.(*ast.CallExpr); ok {
		innerSC := p.resolveCall(pkg, inner)
		if innerSC.Name == "NewEncoder" && innerSC.PkgPath == pkgEncodingJSON {
			return true
		}
	}
	if t := p.typeOf(pkg, sel.X); t != nil && typePkgPath(t) == pkgEncodingJSON && typeName(t) == "Encoder" {
		return true
	}
	return false
}

func (p *Program) identObject(pkg *packages.Package, expr ast.Expr) types.Object {
	if pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return pkg.TypesInfo.ObjectOf(id)
}

func (p *Program) mapWrapKeys(pkg *packages.Package, body *ast.BlockStmt, mapObj types.Object, response types.Object) []string {
	if body == nil || mapObj == nil || response == nil {
		return nil
	}
	var keys []string
	seen := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range s.Lhs {
				idx, ok := unparen(lhs).(*ast.IndexExpr)
				if !ok || i >= len(s.Rhs) {
					continue
				}
				if p.identObject(pkg, idx.X) != mapObj {
					continue
				}
				if !p.exprRefersTo(pkg, s.Rhs[i], response, nil) {
					continue
				}
				key, ok := p.stringValue(pkg, idx.Index)
				if !ok || seen[key] {
					continue
				}
				seen[key] = true
				keys = append(keys, key)
			}
		case *ast.CompositeLit:
			if !p.compositeAssignsMap(pkg, body, s, mapObj) {
				return true
			}
			for _, elt := range s.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if !p.exprRefersTo(pkg, kv.Value, response, nil) {
					continue
				}
				key, ok := p.stringValue(pkg, kv.Key)
				if !ok || seen[key] {
					continue
				}
				seen[key] = true
				keys = append(keys, key)
			}
		}
		return true
	})
	return keys
}

func (p *Program) compositeAssignsMap(pkg *packages.Package, body *ast.BlockStmt, lit *ast.CompositeLit, mapObj types.Object) bool {
	if body == nil || lit == nil || mapObj == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			for i, rhs := range s.Rhs {
				if unparen(rhs) != lit || i >= len(s.Lhs) {
					continue
				}
				if p.identObject(pkg, s.Lhs[i]) == mapObj {
					found = true
					return false
				}
			}
		case *ast.ValueSpec:
			for i, val := range s.Values {
				if unparen(val) != lit || i >= len(s.Names) {
					continue
				}
				if pkg.TypesInfo.Defs[s.Names[i]] == mapObj || pkg.TypesInfo.ObjectOf(s.Names[i]) == mapObj {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func (p *Program) mapIsReflectFieldCopy(pkg *packages.Package, body *ast.BlockStmt, response types.Object) bool {
	if body == nil || response == nil {
		return false
	}
	hasValueOf := false
	hasNumField := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			sc := p.resolveCall(pkg, x)
			if sc.Name == "ValueOf" && sc.PkgPath == pkgReflect && len(x.Args) > 0 {
				if p.exprRefersTo(pkg, x.Args[0], response, nil) {
					hasValueOf = true
				}
			}
		case *ast.SelectorExpr:
			if x.Sel != nil && x.Sel.Name == "NumField" {
				hasNumField = true
			}
		}
		return true
	})
	return hasValueOf && hasNumField
}

func mergeEncoderWrites(writes []encoderWrite) encoderWrite {
	// Unknown writes on a possible 200 path keep the conservative
	// encoder-derived schema. Unknown writes that are only reachable after a
	// non-200 WriteHeader (or http.Error) — including a non-constant status
	// such as codeFrom(err) inside an error-guarded branch — must not discard
	// Encode(response) on success. moov-io/ach json-encodes the response on
	// 200 and only field-copies after WriteHeader(codeFrom(err)).
	var known []encoderWrite
	unknown200 := false
	for _, w := range writes {
		if w.kind == encodeUnknown {
			if !w.errorPath {
				unknown200 = true
			}
			continue
		}
		known = append(known, w)
	}
	if unknown200 {
		return encoderWrite{kind: encodeUnknown}
	}
	if len(known) == 0 {
		return encoderWrite{kind: encodeUnknown}
	}
	out := known[0]
	for _, w := range known[1:] {
		if w.kind != out.kind {
			return encoderWrite{kind: encodeUnknown}
		}
		if w.kind == encodeWrapped && !stringSliceEqual(w.keys, out.keys) {
			return encoderWrite{kind: encodeUnknown}
		}
	}
	return out
}

func goKitSuccessContentType(info handlerInfo) string {
	for _, r := range info.responses {
		if r.Status != http.StatusOK {
			continue
		}
		if r.Body != nil && r.Body.ContentType != "" {
			return normalizeContentType(r.Body.ContentType)
		}
		for _, h := range r.Headers {
			if strings.EqualFold(h.Name, "Content-Type") && h.Description != "" {
				return normalizeContentType(h.Description)
			}
		}
	}
	return ""
}

func goKitSuccessSchemaUntyped(info handlerInfo) bool {
	for _, r := range info.responses {
		if r.Status != http.StatusOK {
			continue
		}
		if r.Body == nil || r.Body.Schema == nil {
			return true
		}
		return isUntypedObjectSchema(r.Body.Schema)
	}
	return true
}

func isUntypedObjectSchema(s *Schema) bool {
	if s == nil {
		return true
	}
	if s.Ref != "" || len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return false
	}
	if s.Type == "object" && len(s.Properties) == 0 {
		return true
	}
	if s.Type == "" && len(s.Properties) == 0 {
		return true
	}
	return false
}

func applyGoKitSuccessSchema(info *handlerInfo, sch *Schema, ct string) {
	body := &Body{ContentType: ct, Schema: sch}
	for i := range info.responses {
		if info.responses[i].Status != http.StatusOK {
			continue
		}
		r := &info.responses[i]
		if r.Body == nil {
			r.Body = body
		} else {
			r.Body.Schema = sch
			if r.Body.ContentType == "" {
				r.Body.ContentType = ct
			}
		}
		if ct != "" {
			hasCT := false
			for _, h := range r.Headers {
				if strings.EqualFold(h.Name, "Content-Type") {
					hasCT = true
					break
				}
			}
			if !hasCT {
				r.Headers = append(r.Headers, Header{
					Name:        "Content-Type",
					Description: ct,
					Schema:      &Schema{Type: "string"},
				})
			}
		}
		return
	}
	var headers []Header
	if ct != "" {
		headers = append(headers, Header{
			Name:        "Content-Type",
			Description: ct,
			Schema:      &Schema{Type: "string"},
		})
	}
	info.responses = append(info.responses, Response{
		Status:      http.StatusOK,
		Description: statusText(http.StatusOK),
		Headers:     headers,
		Body:        body,
	})
}

type objAssign struct {
	rhs   ast.Expr
	pos   token.Pos
	fn    ast.Node
	recv  types.Object
	field bool
}

func (p *Program) findObjAssign(pkg *packages.Package, obj types.Object, use ast.Expr) ast.Expr {
	same, pkgLevel := p.collectObjAssigns(pkg, obj, use)
	if len(same) > 0 {
		return latestObjAssign(same).rhs
	}
	if len(pkgLevel) > 0 {
		return latestObjAssign(pkgLevel).rhs
	}
	return nil
}

func (p *Program) findObjAssigns(pkg *packages.Package, obj types.Object, use ast.Expr) []ast.Expr {
	same, pkgLevel := p.collectObjAssigns(pkg, obj, use)
	chosen := same
	if len(chosen) == 0 {
		chosen = pkgLevel
	}
	var out []ast.Expr
	for _, c := range chosen {
		if c.rhs != nil {
			out = append(out, c.rhs)
		}
	}
	return out
}

func latestObjAssign(cands []objAssign) objAssign {
	best := cands[0]
	for _, c := range cands[1:] {
		if !best.pos.IsValid() || (c.pos.IsValid() && c.pos >= best.pos) {
			best = c
		}
	}
	return best
}

func (p *Program) collectObjAssigns(pkg *packages.Package, obj types.Object, use ast.Expr) (sameFn, pkgLevel []objAssign) {
	if obj == nil || pkg == nil {
		return nil, nil
	}
	usePos := token.NoPos
	if use != nil {
		usePos = use.Pos()
	}
	useFn := enclosingFunc(pkg, usePos)
	useSel, useIsSel := selectorUse(use)
	var useRecv types.Object
	useRecvOK := false
	if useIsSel {
		useRecv, useRecvOK = selectorRecvObj(pkg, useSel)
		if !useRecvOK {
			return nil, nil
		}
	}

	var cands []objAssign
	for _, file := range pkg.Syntax {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				return false
			}
			cur := ast.Node(nil)
			if len(stack) > 0 {
				cur = stack[len(stack)-1]
			}
			switch n.(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				stack = append(stack, n)
				cur = n
			default:
				stack = append(stack, cur)
			}
			collectAssigns(pkg, n, obj, useIsSel, useRecv, useRecvOK, cur, &cands)
			return true
		})
	}

	for _, c := range cands {
		if usePos.IsValid() && c.pos.IsValid() && c.pos >= usePos {
			continue
		}
		if useFn != nil && c.fn != nil && useFn == c.fn {
			sameFn = append(sameFn, c)
			continue
		}
		if c.fn == nil {
			pkgLevel = append(pkgLevel, c)
		}
	}
	return sameFn, pkgLevel
}

func collectAssigns(pkg *packages.Package, n ast.Node, obj types.Object, useIsSel bool, useRecv types.Object, useRecvOK bool, fn ast.Node, cands *[]objAssign) bool {
	switch s := n.(type) {
	case *ast.AssignStmt:
		for i, lhs := range s.Lhs {
			if i >= len(s.Rhs) {
				continue
			}
			a, ok := matchAssignLHS(pkg, lhs, obj, useIsSel, useRecv, useRecvOK)
			if !ok {
				continue
			}
			a.rhs = s.Rhs[i]
			a.pos = s.Pos()
			a.fn = fn
			*cands = append(*cands, a)
		}
	case *ast.ValueSpec:
		if useIsSel {
			return true
		}
		for i, name := range s.Names {
			if pkg.TypesInfo == nil {
				continue
			}
			def := pkg.TypesInfo.Defs[name]
			if def == nil {
				def = pkg.TypesInfo.ObjectOf(name)
			}
			if def != obj || i >= len(s.Values) {
				continue
			}
			*cands = append(*cands, objAssign{
				rhs: s.Values[i],
				pos: name.Pos(),
				fn:  fn,
			})
		}
	}
	return true
}

func matchAssignLHS(pkg *packages.Package, lhs ast.Expr, obj types.Object, useIsSel bool, useRecv types.Object, useRecvOK bool) (objAssign, bool) {
	lhs = unparen(lhs)
	switch l := lhs.(type) {
	case *ast.Ident:
		if useIsSel || pkg.TypesInfo == nil {
			return objAssign{}, false
		}
		if pkg.TypesInfo.ObjectOf(l) != obj {
			return objAssign{}, false
		}
		return objAssign{}, true
	case *ast.SelectorExpr:
		if !useIsSel || pkg.TypesInfo == nil {
			return objAssign{}, false
		}
		field := pkg.TypesInfo.ObjectOf(l.Sel)
		if field != obj {
			return objAssign{}, false
		}
		recv, ok := selectorRecvObj(pkg, l)
		if !ok {
			return objAssign{}, false
		}
		if !useRecvOK || recv != useRecv {
			return objAssign{}, false
		}
		return objAssign{recv: recv, field: true}, true
	}
	return objAssign{}, false
}

func selectorUse(use ast.Expr) (*ast.SelectorExpr, bool) {
	if use == nil {
		return nil, false
	}
	sel, ok := unparen(use).(*ast.SelectorExpr)
	return sel, ok
}

func selectorRecvObj(pkg *packages.Package, sel *ast.SelectorExpr) (types.Object, bool) {
	if sel == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil, false
	}
	x := unparen(sel.X)
	for {
		switch t := x.(type) {
		case *ast.ParenExpr:
			x = unparen(t.X)
			continue
		case *ast.StarExpr:
			x = unparen(t.X)
			continue
		case *ast.UnaryExpr:
			if t.Op == token.AND || t.Op == token.MUL {
				x = unparen(t.X)
				continue
			}
			return nil, false
		}
		break
	}
	id, ok := x.(*ast.Ident)
	if !ok {
		return nil, false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return nil, false
	}
	return obj, true
}

func enclosingFunc(pkg *packages.Package, pos token.Pos) ast.Node {
	if pkg == nil || !pos.IsValid() {
		return nil
	}
	var found ast.Node
	for _, file := range pkg.Syntax {
		if file.Pos() > pos || pos > file.End() {
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil || !n.Pos().IsValid() {
				return false
			}
			if pos < n.Pos() || pos > n.End() {
				return false
			}
			switch n.(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				found = n
			}
			return true
		})
	}
	return found
}
