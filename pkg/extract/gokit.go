package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

const pkgGoKitHTTP = "github.com/go-kit/kit/transport/http"

type goKitServer struct {
	pkg      *packages.Package
	endpoint ast.Expr
	encoder  ast.Expr
}

func isGoKitTransportHTTP(path string) bool {
	return path == pkgGoKitHTTP
}

func (p *Program) applyGoKitEndpointResponses(pkg *packages.Package, expr ast.Expr, info *handlerInfo, schemas map[string]*Schema) {
	srv, ok := p.findGoKitNewServer(pkg, expr, 0)
	if !ok {
		return
	}
	if !p.shouldApplyGoKitOverlay(srv.pkg, srv.encoder, *info) {
		return
	}
	found := p.collectEndpointResponseTypes(srv.pkg, srv.endpoint)
	if len(found) == 0 {
		return
	}
	ct := goKitSuccessContentType(*info)
	readerText := p.encoderCopiesReader(srv.pkg, srv.encoder) ||
		strings.Contains(ct, "text/plain") ||
		strings.Contains(ct, "octet-stream")
	sch := p.schemaFromEndpointTypes(found, schemas, readerText)
	if sch == nil {
		return
	}
	if ct == "" {
		if readerText && sch.Type == "string" {
			ct = "text/plain"
		} else {
			ct = "application/json"
		}
	}
	applyGoKitSuccessSchema(info, sch, ct)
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

func (p *Program) findGoKitNewServer(pkg *packages.Package, expr ast.Expr, depth int) (goKitServer, bool) {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return goKitServer{}, false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CallExpr:
		if p.isGoKitNewServer(pkg, e) && len(e.Args) >= 3 {
			return goKitServer{pkg: pkg, endpoint: e.Args[0], encoder: e.Args[2]}, true
		}
		if p.isTypeConversion(pkg, e) && len(e.Args) == 1 {
			return p.findGoKitNewServer(pkg, e.Args[0], depth+1)
		}
		return p.findGoKitNewServerFromCallReturns(pkg, e, depth+1)
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return goKitServer{}, false
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e)); init != nil {
			return p.findGoKitNewServer(pkg, init, depth+1)
		}
	case *ast.SelectorExpr:
		if pkg.TypesInfo == nil {
			return goKitServer{}, false
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e.Sel)); init != nil {
			return p.findGoKitNewServer(pkg, init, depth+1)
		}
	case *ast.UnaryExpr:
		return p.findGoKitNewServer(pkg, e.X, depth+1)
	}
	return goKitServer{}, false
}

func (p *Program) findGoKitNewServerFromCallReturns(pkg *packages.Package, call *ast.CallExpr, depth int) (goKitServer, bool) {
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		return p.findGoKitNewServerFromReturns(pkg, lit.Body, depth)
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil {
			return p.findGoKitNewServerFromReturns(pkg2, decl.Body, depth)
		}
	}
	if obj != nil {
		if init := p.findObjAssign(pkg, obj); init != nil {
			if lit, ok := unparen(init).(*ast.FuncLit); ok {
				return p.findGoKitNewServerFromReturns(pkg, lit.Body, depth)
			}
		}
	}
	return goKitServer{}, false
}

func (p *Program) findGoKitNewServerFromReturns(pkg *packages.Package, body *ast.BlockStmt, depth int) (goKitServer, bool) {
	if body == nil {
		return goKitServer{}, false
	}
	var found goKitServer
	ok := false
	ast.Inspect(body, func(n ast.Node) bool {
		if ok {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ret, isRet := n.(*ast.ReturnStmt)
		if !isRet {
			return true
		}
		for _, r := range ret.Results {
			if srv, hit := p.findGoKitNewServer(pkg, r, depth); hit {
				found = srv
				ok = true
				return false
			}
		}
		return true
	})
	return found, ok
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

func (p *Program) collectEndpointResponseTypes(pkg *packages.Package, expr ast.Expr) []types.Type {
	var success, errorPath []types.Type
	for _, ep := range p.resolveEndpoint(pkg, expr, 0) {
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

func (p *Program) resolveEndpoint(pkg *packages.Package, expr ast.Expr, depth int) []resolvedHandler {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return nil
	}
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
		return p.resolveEndpointObj(pkg, pkg.TypesInfo.ObjectOf(e), depth)
	case *ast.SelectorExpr:
		if pkg.TypesInfo != nil {
			if hs := p.resolveEndpointObj(pkg, pkg.TypesInfo.ObjectOf(e.Sel), depth); len(hs) > 0 {
				return hs
			}
		}
		if t := p.typeOf(pkg, e.X); t != nil {
			if fn := lookupMethod(t, e.Sel.Name); fn != nil {
				return p.resolveEndpointObj(pkg, fn, depth)
			}
		}
	case *ast.CallExpr:
		if lit, ok := unparen(e.Fun).(*ast.FuncLit); ok {
			return p.endpointsFromBody(pkg, lit.Body, depth+1)
		}
		if obj := p.objectOf(pkg, e.Fun); obj != nil {
			if fn, ok := obj.(*types.Func); ok {
				if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
					if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1); len(hs) > 0 {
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
			if init := p.findObjAssign(pkg, obj); init != nil {
				if hs := p.resolveEndpoint(pkg, init, depth+1); len(hs) > 0 {
					return hs
				}
			}
		}
	}
	return nil
}

func (p *Program) resolveEndpointObj(pkg *packages.Package, obj types.Object, depth int) []resolvedHandler {
	if obj == nil {
		return nil
	}
	switch obj := obj.(type) {
	case *types.Func:
		pkg2, decl := p.findFuncDecl(obj)
		if decl == nil {
			return nil
		}
		if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1); len(hs) > 0 && !isEndpointSignature(obj.Type()) {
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
		if hs := p.endpointsFromBody(pkg2, decl.Body, depth+1); len(hs) > 0 {
			return hs
		}
	case *types.Var:
		if init := p.findObjAssign(pkg, obj); init != nil {
			return p.resolveEndpoint(pkg, init, depth+1)
		}
	}
	return nil
}

func (p *Program) endpointsFromBody(pkg *packages.Package, body *ast.BlockStmt, depth int) []resolvedHandler {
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
			out = append(out, p.resolveEndpoint(pkg, r, depth)...)
		}
		return true
	})
	return out
}

func (p *Program) endpointResultTypes(ep resolvedHandler) (success, errorPath []types.Type) {
	if ep.body == nil {
		return nil, nil
	}
	p.walkEndpointStmts(ep.pkg, ep.body.List, false, &success, &errorPath)
	return success, errorPath
}

func (p *Program) walkEndpointStmts(pkg *packages.Package, stmts []ast.Stmt, inErr bool, success, errorPath *[]types.Type) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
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
			kind := condErrorKind(s.Cond)
			bodyErr, elseErr := inErr, inErr
			if !inErr {
				if kind > 0 {
					bodyErr = true
				} else if kind < 0 {
					elseErr = true
				}
			}
			if s.Body != nil {
				p.walkEndpointStmts(pkg, s.Body.List, bodyErr, success, errorPath)
			}
			switch el := s.Else.(type) {
			case *ast.BlockStmt:
				p.walkEndpointStmts(pkg, el.List, elseErr, success, errorPath)
			case *ast.IfStmt:
				p.walkEndpointStmts(pkg, []ast.Stmt{el}, elseErr, success, errorPath)
			}
		case *ast.BlockStmt:
			p.walkEndpointStmts(pkg, s.List, inErr, success, errorPath)
		case *ast.ForStmt:
			if s.Body != nil {
				p.walkEndpointStmts(pkg, s.Body.List, inErr, success, errorPath)
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				p.walkEndpointStmts(pkg, s.Body.List, inErr, success, errorPath)
			}
		case *ast.SwitchStmt:
			p.walkEndpointSwitch(pkg, s.Body, inErr, success, errorPath)
		case *ast.TypeSwitchStmt:
			p.walkEndpointSwitch(pkg, s.Body, inErr, success, errorPath)
		}
	}
}

func (p *Program) walkEndpointSwitch(pkg *packages.Package, body *ast.BlockStmt, inErr bool, success, errorPath *[]types.Type) {
	if body == nil {
		return
	}
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		p.walkEndpointStmts(pkg, cc.Body, inErr, success, errorPath)
	}
}

// condErrorKind reports whether expr is an error-path condition.
// 1 = error path (err != nil, !ok), -1 = success path (err == nil), 0 = unknown.
func condErrorKind(expr ast.Expr) int {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			// !ok from a comma-ok check. Do not treat !strings.Contains(...) as an error path.
			if _, ok := unparen(e.X).(*ast.Ident); ok {
				return 1
			}
		}
	case *ast.BinaryExpr:
		if e.Op != token.NEQ && e.Op != token.EQL {
			return 0
		}
		if isNilExpr(e.X) || isNilExpr(e.Y) {
			if e.Op == token.NEQ {
				return 1
			}
			return -1
		}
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
		errNonNil = !isNilExpr(ret.Results[1])
	}
	t := p.concreteTypeOf(pkg, ret.Results[0])
	return t, errNonNil
}

func (p *Program) concreteTypeOf(pkg *packages.Package, expr ast.Expr) types.Type {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if isNilExpr(expr) {
		return nil
	}
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			if t := p.concreteTypeOf(pkg, e.X); t != nil {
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
	if !ok || pkg.TypesInfo == nil {
		return nil
	}
	obj := pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil
	}
	if init := p.findObjAssign(pkg, obj); init != nil {
		if ct := p.concreteTypeOf(pkg, init); isConcreteResponseType(ct) {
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

func (p *Program) schemaFromEndpointTypes(ts []types.Type, schemas map[string]*Schema, readerText bool) *Schema {
	var parts []*Schema
	for _, t := range uniqueTypes(ts) {
		t = deref(types.Unalias(t))
		if readerText && implementsIOReader(t) {
			parts = append(parts, &Schema{Type: "string"})
			continue
		}
		if isEmptyInterface(t) {
			continue
		}
		if s := p.schemaOf(t, schemas); s != nil {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &Schema{OneOf: parts}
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

func (p *Program) encoderCopiesReader(pkg *packages.Package, encoder ast.Expr) bool {
	for _, h := range p.resolveHandler(pkg, encoder, 0) {
		if h.body == nil {
			continue
		}
		found := false
		ast.Inspect(h.body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sc := p.resolveCall(h.pkg, call)
			if sc.Name == "Copy" && (sc.PkgPath == pkgIO || sc.PkgPath == "") {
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
	if s.Ref != "" || len(s.OneOf) > 0 {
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

func (p *Program) findObjAssign(pkg *packages.Package, obj types.Object) ast.Expr {
	if obj == nil || pkg == nil {
		return nil
	}
	if e := findVarAssign(pkg, obj); e != nil {
		return e
	}
	for _, file := range pkg.Syntax {
		var found ast.Expr
		ast.Inspect(file, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.AssignStmt:
				for i, lhs := range s.Lhs {
					var lhsObj types.Object
					switch l := lhs.(type) {
					case *ast.Ident:
						if pkg.TypesInfo != nil {
							lhsObj = pkg.TypesInfo.ObjectOf(l)
						}
					case *ast.SelectorExpr:
						if pkg.TypesInfo != nil {
							lhsObj = pkg.TypesInfo.ObjectOf(l.Sel)
						}
					}
					if lhsObj == obj && i < len(s.Rhs) {
						found = s.Rhs[i]
						return false
					}
				}
			case *ast.ValueSpec:
				for i, name := range s.Names {
					if pkg.TypesInfo != nil && pkg.TypesInfo.Defs[name] == obj && i < len(s.Values) {
						found = s.Values[i]
						return false
					}
				}
			}
			return true
		})
		if found != nil {
			return found
		}
	}
	return nil
}
