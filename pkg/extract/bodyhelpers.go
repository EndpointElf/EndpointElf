package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

const (
	pkgBytes  = "bytes"
	pkgBufio  = "bufio"
	pkgIOUtil = "io/ioutil"
)

type bodyKind int

const (
	bodyKindNone bodyKind = iota
	bodyKindReader
	bodyKindBytes
)

type bodyHelperResult struct {
	returnKinds    []bodyKind
	reqBody        *Body
	bodyJSONValid  bool
	bodyJSONParser bool
	bodyRawReader  bool
	bodyRawParser  bool
	bodyDecoded    bool
	params         []Param
	onPathHeaders  []string
	unknownStatus  bool
}

func (in *inspector) bodyFromUnmarshal(call *ast.CallExpr, sc staticCall) *Body {
	ct := in.unmarshalCodecContentType(sc, call)
	if ct == "" || call == nil || len(call.Args) < 2 {
		return nil
	}
	if !in.isBodyBytesExpr(call.Args[0]) {
		return nil
	}
	return &Body{ContentType: ct, Schema: in.schemaOfBodyTarget(call.Args[1], codecTag(ct)), Required: true}
}

// unmarshalCodecContentType resolves the codec package for json.Unmarshal /
// xml.Unmarshal strictly through types.Info (including import aliases). It
// never consults sc.PkgPath, which resolveCall may fill from an import-name
// fallback, and never falls back to a receiver spelled "json" or "xml", so a
// call whose codec function types.Info did not resolve (for example when type
// information is incomplete) is not treated as a codec call.
func (in *inspector) unmarshalCodecContentType(_ staticCall, call *ast.CallExpr) string {
	if call == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return ""
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	fn, ok := in.pkg.TypesInfo.ObjectOf(sel.Sel).(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Name() != "Unmarshal" {
		return ""
	}
	if sig, ok := fn.Type().(*types.Signature); !ok || sig.Recv() != nil {
		return ""
	}
	switch fn.Pkg().Path() {
	case pkgEncodingJSON:
		return "application/json"
	case pkgEncodingXML:
		return "application/xml"
	}
	return ""
}

// codecTag returns the struct tag key the codec uses for field names.
func codecTag(contentType string) string {
	if contentType == "application/xml" || contentType == "text/xml" {
		return "xml"
	}
	return "json"
}

func (in *inspector) schemaOfBodyTarget(expr ast.Expr, tag string) *Schema {
	t := in.concreteArgType(expr)
	t = stripLeadingPointers(t)
	return in.p.schemaOfTag(substType(t, in.subst), in.schemas, tag)
}

func stripLeadingPointers(t types.Type) types.Type {
	for t != nil {
		t = types.Unalias(t)
		ptr, ok := t.(*types.Pointer)
		if !ok {
			return t
		}
		t = ptr.Elem()
	}
	return t
}

func (in *inspector) concreteArgType(expr ast.Expr) types.Type {
	if t := in.boundParamType(expr); t != nil {
		return t
	}
	return in.p.typeOf(in.pkg, expr)
}

func (in *inspector) boundParamType(expr ast.Expr) types.Type {
	if in.paramTypes == nil || expr == nil {
		return nil
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return in.boundParamType(e.X)
		}
	case *ast.StarExpr:
		return in.boundParamType(e.X)
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil
	}
	return in.paramTypes[obj]
}

func (in *inspector) observeBodyUse(call *ast.CallExpr, sc staticCall) {
	in.observeBodyUseDepth(call, sc, 0)
}

func (in *inspector) observeBodyUseDepth(call *ast.CallExpr, sc staticCall, depth int) {
	if call == nil || depth > 8 {
		return
	}
	if in.isCodecNewDecoder(sc, call) {
		return
	}
	pkgPath := in.callPkgPath(sc, call)
	switch {
	case sc.Name == "Valid" && pkgPath == pkgEncodingJSON && len(call.Args) >= 1:
		if in.isBodyBytesExpr(call.Args[0]) {
			in.bodyJSONValid = true
		}
	case sc.Name == "NewReader" || sc.Name == "NewBuffer" || sc.Name == "NewBufferString":
		in.observeReaderCtor(call, sc, pkgPath)
	case strings.Contains(strings.ToUpper(sc.Name), "JSON") && pkgPath != pkgEncodingJSON && pkgPath != pkgEncodingXML:
		if in.callReferencesBodyBytes(call) {
			in.bodyJSONParser = true
		}
	}
	in.observeBodyUseReceivers(call.Fun, depth)
}

func (in *inspector) observeBodyUseReceivers(fun ast.Expr, depth int) {
	sel, ok := unparen(fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	inner, ok := unparen(sel.X).(*ast.CallExpr)
	if !ok {
		return
	}
	innerSC := in.p.resolveCall(in.pkg, inner)
	in.observeBodyUseDepth(inner, innerSC, depth+1)
}

func (in *inspector) isCodecNewDecoder(sc staticCall, call *ast.CallExpr) bool {
	if sc.Name != "NewDecoder" {
		return false
	}
	switch in.callPkgPath(sc, call) {
	case pkgEncodingJSON, pkgEncodingXML:
		return true
	}
	return false
}

func (in *inspector) observeReaderCtor(call *ast.CallExpr, sc staticCall, pkgPath string) {
	if len(call.Args) == 0 {
		return
	}
	arg := call.Args[0]
	if !in.isBodyReaderExpr(arg) && !in.isBodyBytesExpr(arg) && !in.exprReferencesBodyBytes(arg) {
		return
	}
	switch pkgPath {
	case pkgBytes, pkgStrings, pkgBufio:
		if sc.Name == "NewReader" || sc.Name == "NewBuffer" || sc.Name == "NewBufferString" {
			in.bodyRawReader = true
		}
	default:
		in.bodyRawReader = true
		in.bodyRawParser = true
	}
}

func (in *inspector) followBodyHelper(call *ast.CallExpr, sc staticCall) {
	if in.bodyDepth >= maxBodyHelperDepth {
		return
	}
	if in.skipBodyHelperPkg(sc) || !in.callPassesBodySource(sc) {
		return
	}
	if in.bodyInProgress == nil {
		in.bodyInProgress = map[string]bool{}
	}
	if in.bodyHelperCache == nil {
		in.bodyHelperCache = map[string]bodyHelperResult{}
	}
	offset := in.methodExprArgOffset(call)
	for _, h := range in.calleeTargets(call, sc) {
		if h.body == nil {
			continue
		}
		key := in.bodyHelperVisitKey(h, call, sc.Args, offset)
		if in.bodyInProgress[key] {
			continue
		}
		if cached, ok := in.bodyHelperCache[key]; ok {
			in.applyBodyHelperResult(call, cached)
			continue
		}
		in.bodyInProgress[key] = true
		child := in.newBodyChild(h)
		child.subst = in.substForTarget(h, call)
		child.bodyHelperFn = h.fn
		in.seedBodyTracking(child, h, sc.Args, offset)
		child.walkBlock(h.body)
		child.finalizeRawBody()
		res := child.captureBodyHelperResult(h)
		delete(in.bodyInProgress, key)
		in.bodyHelperCache[key] = res
		in.applyBodyHelperResult(call, res)
	}
}

func (in *inspector) skipBodyHelperPkg(sc staticCall) bool {
	switch sc.PkgPath {
	case pkgNetHTTP, pkgNetURL, pkgEncodingJSON, pkgEncodingXML, pkgFmt, pkgIO,
		pkgBytes, pkgBufio, pkgIOUtil, pkgStrings, pkgGin, pkgGorillaMux, pkgHttpRouter:
		return true
	}
	return isChiPkgPath(sc.PkgPath)
}

func (in *inspector) callPassesBodySource(sc staticCall) bool {
	for _, a := range sc.Args {
		if in.isTrackedRequest(a) || in.isBodyReaderExpr(a) || in.isBodyBytesExpr(a) {
			return true
		}
	}
	return false
}

func (in *inspector) newBodyChild(h resolvedHandler) *inspector {
	child := in.p.newInspector(h, in.schemas, in.visited, in.depth+1, in.filterMethod)
	child.bodyDepth = in.bodyDepth + 1
	child.bodyInProgress = in.bodyInProgress
	child.bodyHelperCache = in.bodyHelperCache
	child.queryVisited = in.queryVisited
	return child
}

func (in *inspector) seedBodyTracking(child *inspector, h resolvedHandler, args []ast.Expr, argOffset int) {
	objs := funcParamObjects(h.pkg, h.fn)
	mapped := args
	if argOffset > 0 && argOffset <= len(args) {
		mapped = args[argOffset:]
	}
	n := len(objs)
	if len(mapped) < n {
		n = len(mapped)
	}
	for i := 0; i < n; i++ {
		obj := objs[i]
		if obj == nil {
			continue
		}
		arg := mapped[i]
		switch {
		case in.isTrackedRequest(arg):
			if child.reqVars == nil {
				child.reqVars = map[types.Object]bool{}
			}
			child.reqVars[obj] = true
			if name := obj.Name(); name != "" && name != "_" {
				child.rName = name
			}
		case in.isBodyReaderExpr(arg):
			if child.bodyReaderVars == nil {
				child.bodyReaderVars = map[types.Object]bool{}
			}
			child.bodyReaderVars[obj] = true
		case in.isBodyBytesExpr(arg):
			if child.bodyBytesVars == nil {
				child.bodyBytesVars = map[types.Object]bool{}
			}
			child.bodyBytesVars[obj] = true
		}
		in.bindEmptyInterfaceParam(child, obj, arg)
	}
}

func (in *inspector) bindEmptyInterfaceParam(child *inspector, obj types.Object, arg ast.Expr) {
	if obj == nil || arg == nil || !isEmptyInterface(obj.Type()) {
		return
	}
	t := in.concreteArgType(arg)
	if t == nil || isEmptyInterface(t) {
		return
	}
	if child.paramTypes == nil {
		child.paramTypes = map[types.Object]types.Type{}
	}
	child.paramTypes[obj] = t
}

func (in *inspector) bodyHelperVisitKey(h resolvedHandler, call *ast.CallExpr, args []ast.Expr, argOffset int) string {
	var b strings.Builder
	b.WriteString(h.pkg.PkgPath)
	b.WriteString(":body:")
	b.WriteString(h.name)
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(int(h.body.Pos())))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(maxBodyHelperDepth - in.bodyDepth))
	if sub := in.substForTarget(h, call); !sub.empty() {
		b.WriteString(":subst:")
		b.WriteString(substKey(sub))
	}
	mapped := args
	if argOffset > 0 && argOffset <= len(args) {
		mapped = args[argOffset:]
	}
	objs := funcParamObjects(h.pkg, h.fn)
	for i, obj := range objs {
		b.WriteByte(':')
		var arg ast.Expr
		if i < len(mapped) {
			arg = mapped[i]
		}
		switch {
		case arg != nil && in.isTrackedRequest(arg):
			b.WriteByte('R')
		case arg != nil && in.isBodyReaderExpr(arg):
			b.WriteByte('B')
		case arg != nil && in.isBodyBytesExpr(arg):
			b.WriteByte('Y')
		default:
			b.WriteByte('-')
		}
		if obj != nil && isEmptyInterface(obj.Type()) && arg != nil {
			b.WriteByte('@')
			b.WriteString(typeVisitKey(in.concreteArgType(arg)))
		}
	}
	return b.String()
}

func typeVisitKey(t types.Type) string {
	if t == nil {
		return ""
	}
	return types.TypeString(t, func(pkg *types.Package) string {
		if pkg == nil {
			return ""
		}
		return pkg.Path()
	})
}

func (in *inspector) captureBodyHelperResult(h resolvedHandler) bodyHelperResult {
	// Kinds are recorded at each ReturnStmt while the tracking state matches
	// that return, so a later reassignment cannot erase an earlier return.
	kinds := in.bodyReturnKinds
	if kinds != nil {
		kinds = append([]bodyKind(nil), kinds...)
	}
	params := in.params
	if params != nil {
		params = append([]Param(nil), params...)
	}
	onPath := in.onPathHeaders
	if onPath != nil {
		onPath = append([]string(nil), onPath...)
	}
	return bodyHelperResult{
		returnKinds:    kinds,
		reqBody:        cloneRequestBody(in.reqBody),
		bodyJSONValid:  in.bodyJSONValid,
		bodyJSONParser: in.bodyJSONParser,
		bodyRawReader:  in.bodyRawReader,
		bodyRawParser:  in.bodyRawParser,
		bodyDecoded:    in.bodyDecoded,
		params:         params,
		onPathHeaders:  onPath,
		unknownStatus:  in.unknownStatus,
	}
}

func (in *inspector) applyBodyHelperResult(call *ast.CallExpr, res bodyHelperResult) {
	if call != nil && call.Pos().IsValid() {
		if in.helperReturnKinds == nil {
			in.helperReturnKinds = map[token.Pos][]bodyKind{}
		}
		in.helperReturnKinds[call.Pos()] = res.returnKinds
	}
	in.reqBody = mergeRequestBody(in.reqBody, res.reqBody)
	in.bodyJSONValid = in.bodyJSONValid || res.bodyJSONValid
	in.bodyJSONParser = in.bodyJSONParser || res.bodyJSONParser
	in.bodyRawReader = in.bodyRawReader || res.bodyRawReader
	in.bodyRawParser = in.bodyRawParser || res.bodyRawParser
	in.bodyDecoded = in.bodyDecoded || res.bodyDecoded
	// Documented helper params stay, but unused nested-closure headers
	// must not be promoted to request-path provenance.
	in.params = mergeParams(in.params, res.params)
	in.onPathHeaders = mergeHeaderNames(in.onPathHeaders, res.onPathHeaders)
	if res.unknownStatus {
		in.unknownStatus = true
	}
}

// recordBodyReturn classifies the results of one return statement using the
// body tracking state at that point. A bare return uses the function's named
// result variables. Nested function literals are inspected separately, so
// their returns are not seen here.
func (in *inspector) recordBodyReturn(ret *ast.ReturnStmt) {
	if ret == nil || in.bodyHelperFn == nil {
		return
	}
	results := ret.Results
	if len(results) == 0 {
		results = namedResultIdents(in.bodyHelperFn)
	}
	for i, r := range results {
		k := in.exprBodyKind(r)
		for len(in.bodyReturnKinds) <= i {
			in.bodyReturnKinds = append(in.bodyReturnKinds, bodyKindNone)
		}
		if k != bodyKindNone {
			in.bodyReturnKinds[i] = k
		}
	}
}

func namedResultIdents(fn ast.Node) []ast.Expr {
	var ft *ast.FuncType
	switch f := fn.(type) {
	case *ast.FuncDecl:
		ft = f.Type
	case *ast.FuncLit:
		ft = f.Type
	}
	if ft == nil || ft.Results == nil {
		return nil
	}
	var out []ast.Expr
	named := false
	for _, field := range ft.Results.List {
		if len(field.Names) == 0 {
			out = append(out, nil)
			continue
		}
		for _, n := range field.Names {
			if n.Name != "" && n.Name != "_" {
				named = true
			}
			out = append(out, n)
		}
	}
	if !named {
		return nil
	}
	return out
}

func (in *inspector) recordBodyAssign(stmt *ast.AssignStmt) {
	if stmt == nil {
		return
	}
	in.recordBodyTracking(stmt.Lhs, stmt.Rhs)
}

func (in *inspector) recordBodyValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	lhs := make([]ast.Expr, len(vs.Names))
	for i, n := range vs.Names {
		lhs[i] = n
	}
	in.recordBodyTracking(lhs, vs.Values)
}

func (in *inspector) recordBodyTracking(lhs, rhs []ast.Expr) {
	if in.pkg == nil || in.pkg.TypesInfo == nil || len(lhs) == 0 || len(rhs) == 0 {
		return
	}
	type pending struct {
		obj  types.Object
		kind bodyKind
		idx  int
	}
	updates := make([]pending, 0, len(lhs))
	kinds := in.rhsBodyKinds(lhs, rhs)
	for i, lhsExpr := range lhs {
		ident, ok := unparen(lhsExpr).(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		k := bodyKindNone
		if i < len(kinds) {
			k = kinds[i]
		}
		updates = append(updates, pending{obj: obj, kind: k, idx: i})
	}
	// Resolve every reassigned parameter's new type before updating
	// paramTypes, so a parallel assignment such as v, other = &Other{}, v
	// reads v's previous binding for other.
	rebinds := make([]paramRebind, 0, len(updates))
	for _, u := range updates {
		if rb, ok := in.resolveParamRebind(u.obj, lhs, rhs, u.idx); ok {
			rebinds = append(rebinds, rb)
		}
	}
	for _, u := range updates {
		in.applyBodyTrack(u.obj, u.kind)
	}
	for _, rb := range rebinds {
		in.applyParamRebind(rb)
	}
}

type paramRebind struct {
	obj types.Object
	t   types.Type
}

// resolveParamRebind computes the new binding for obj, if obj currently has a
// caller-bound concrete type, without modifying paramTypes.
func (in *inspector) resolveParamRebind(obj types.Object, lhs, rhs []ast.Expr, i int) (paramRebind, bool) {
	if obj == nil || len(in.paramTypes) == 0 {
		return paramRebind{}, false
	}
	if _, bound := in.paramTypes[obj]; !bound {
		return paramRebind{}, false
	}
	var t types.Type
	switch {
	case len(rhs) == len(lhs):
		t = in.concreteArgType(rhs[i])
	case len(rhs) == 1 && len(lhs) > 1:
		if tv, ok := in.pkg.TypesInfo.Types[unparen(rhs[0])]; ok {
			if tup, ok := tv.Type.(*types.Tuple); ok && i < tup.Len() {
				t = tup.At(i).Type()
			}
		}
	}
	t = stripLeadingPointers(t)
	return paramRebind{obj: obj, t: t}, true
}

// applyParamRebind stores a resolved rebinding, or clears the binding when the
// assigned type is unknown or still an empty interface.
func (in *inspector) applyParamRebind(rb paramRebind) {
	if rb.t == nil || isEmptyInterface(rb.t) {
		delete(in.paramTypes, rb.obj)
		return
	}
	in.paramTypes[rb.obj] = rb.t
}

func (in *inspector) rhsBodyKinds(lhs, rhs []ast.Expr) []bodyKind {
	if len(rhs) == 1 {
		if call, ok := unparen(rhs[0]).(*ast.CallExpr); ok && len(lhs) > 1 {
			return in.callResultBodyKinds(call)
		}
		k := in.exprBodyKind(rhs[0])
		out := make([]bodyKind, len(lhs))
		if len(out) > 0 {
			out[0] = k
		}
		return out
	}
	out := make([]bodyKind, len(lhs))
	for i := range lhs {
		if i < len(rhs) {
			out[i] = in.exprBodyKind(rhs[i])
		}
	}
	return out
}

func (in *inspector) exprBodyKind(expr ast.Expr) bodyKind {
	if in.isBodyReaderExpr(expr) {
		return bodyKindReader
	}
	if in.isBodyBytesExpr(expr) {
		return bodyKindBytes
	}
	return bodyKindNone
}

func (in *inspector) callResultBodyKinds(call *ast.CallExpr) []bodyKind {
	if call == nil {
		return nil
	}
	if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
		return kinds
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isReadAllCall(sc, call) && len(call.Args) > 0 && in.isBodyReaderExpr(call.Args[0]) {
		return []bodyKind{bodyKindBytes}
	}
	if k := in.exprBodyKind(call); k != bodyKindNone {
		return []bodyKind{k}
	}
	return nil
}

func (in *inspector) applyBodyTrack(obj types.Object, kind bodyKind) {
	if obj == nil {
		return
	}
	if in.bodyReaderVars != nil {
		delete(in.bodyReaderVars, obj)
	}
	if in.bodyBytesVars != nil {
		delete(in.bodyBytesVars, obj)
	}
	switch kind {
	case bodyKindNone:
		return
	case bodyKindReader:
		if in.bodyReaderVars == nil {
			in.bodyReaderVars = map[types.Object]bool{}
		}
		in.bodyReaderVars[obj] = true
	case bodyKindBytes:
		if in.bodyBytesVars == nil {
			in.bodyBytesVars = map[types.Object]bool{}
		}
		in.bodyBytesVars[obj] = true
	}
}

func (in *inspector) isRequestBodyExpr(expr ast.Expr) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Body" {
		return false
	}
	if in.isTrackedRequest(sel.X) {
		return true
	}
	reqSel, ok := unparen(sel.X).(*ast.SelectorExpr)
	return ok && reqSel.Sel.Name == "Request" && in.isGinContext(reqSel.X)
}

func (in *inspector) isBodyReaderExpr(expr ast.Expr) bool {
	return in.isBodyReaderExprDepth(expr, 0)
}

func (in *inspector) isBodyBytesExpr(expr ast.Expr) bool {
	return in.isBodyBytesExprDepth(expr, 0)
}

func (in *inspector) isBodyReaderExprDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 8 {
		return false
	}
	expr = unparen(expr)
	if in.isRequestBodyExpr(expr) {
		return true
	}
	if in.trackedObj(expr, in.bodyReaderVars) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
		return len(kinds) > 0 && kinds[0] == bodyKindReader
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isReaderCtorCall(sc, call) && len(call.Args) > 0 {
		arg := call.Args[0]
		return in.isBodyReaderExprDepth(arg, depth+1) || in.isBodyBytesExprDepth(arg, depth+1)
	}
	return in.exprTypeIsReader(call) && in.callHasBodySourceArg(call, depth)
}

func (in *inspector) isBodyBytesExprDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 8 {
		return false
	}
	expr = unparen(expr)
	if in.trackedObj(expr, in.bodyBytesVars) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
		return len(kinds) > 0 && kinds[0] == bodyKindBytes
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isReadAllCall(sc, call) && len(call.Args) > 0 && in.isBodyReaderExprDepth(call.Args[0], depth+1) {
		return true
	}
	if isBytesOrStringConv(call.Fun) && len(call.Args) > 0 {
		return in.isBodyBytesExprDepth(call.Args[0], depth+1)
	}
	return in.exprTypeIsBytes(call) && in.callHasBodySourceArg(call, depth)
}

func (in *inspector) callHasBodySourceArg(call *ast.CallExpr, depth int) bool {
	for _, a := range call.Args {
		if in.isTrackedRequest(a) || in.isBodyReaderExprDepth(a, depth+1) || in.isBodyBytesExprDepth(a, depth+1) {
			return true
		}
	}
	return false
}

func (in *inspector) trackedObj(expr ast.Expr, m map[types.Object]bool) bool {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil || m == nil {
		return false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	return obj != nil && m[obj]
}

func (in *inspector) isReadAllCall(sc staticCall, call *ast.CallExpr) bool {
	if sc.Name != "ReadAll" {
		return false
	}
	switch in.callPkgPath(sc, call) {
	case pkgIO, pkgIOUtil, "":
		return true
	}
	return false
}

func (in *inspector) isReaderCtorCall(sc staticCall, call *ast.CallExpr) bool {
	pkgPath := in.callPkgPath(sc, call)
	switch sc.Name {
	case "LimitReader", "NopCloser":
		return pkgPath == pkgIO || pkgPath == ""
	case "NewReader":
		return pkgPath == pkgBytes || pkgPath == pkgStrings || pkgPath == pkgBufio || pkgPath == ""
	case "NewBuffer", "NewBufferString":
		return pkgPath == pkgBytes || pkgPath == ""
	}
	return false
}

func (in *inspector) callPkgPath(sc staticCall, call *ast.CallExpr) string {
	if sc.PkgPath != "" {
		return sc.PkgPath
	}
	if call == nil {
		return ""
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	for _, path := range []string{pkgIO, pkgBytes, pkgBufio, pkgStrings, pkgEncodingJSON, pkgEncodingXML, pkgIOUtil, pkgFmt} {
		if in.p.isPkgName(in.pkg, sel.X, path) {
			return path
		}
	}
	return ""
}

func (in *inspector) exprTypeIsReader(expr ast.Expr) bool {
	return isReaderLikeType(in.p.typeOf(in.pkg, expr))
}

func (in *inspector) exprTypeIsBytes(expr ast.Expr) bool {
	return isBodyBytesType(in.p.typeOf(in.pkg, expr))
}

func isReaderLikeType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = deref(types.Unalias(t))
	if isNamed(t, pkgIO, "Reader") || isNamed(t, pkgIO, "ReadCloser") {
		return true
	}
	n, p := typeName(t), typePkgPath(t)
	switch p {
	case pkgBytes:
		return n == "Reader" || n == "Buffer"
	case pkgBufio:
		return n == "Reader" || n == "ReadWriter"
	case pkgStrings:
		return n == "Reader"
	}
	u := t.Underlying()
	iface, ok := u.(*types.Interface)
	if !ok {
		return false
	}
	for i := 0; i < iface.NumMethods(); i++ {
		if iface.Method(i).Name() == "Read" {
			return true
		}
	}
	return false
}

func isBodyBytesType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if sl, ok := t.(*types.Slice); ok {
		b, ok := sl.Elem().(*types.Basic)
		return ok && b.Kind() == types.Byte
	}
	b, ok := t.(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func isBytesOrStringConv(fun ast.Expr) bool {
	fun = unparen(fun)
	if id, ok := fun.(*ast.Ident); ok {
		return id.Name == "string" || id.Name == "byte"
	}
	arr, ok := fun.(*ast.ArrayType)
	if !ok {
		return false
	}
	id, ok := arr.Elt.(*ast.Ident)
	return ok && id.Name == "byte"
}

func (in *inspector) callReferencesBodyBytes(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	for _, a := range call.Args {
		if in.exprReferencesBodyBytes(a) {
			return true
		}
	}
	return false
}

func (in *inspector) exprReferencesBodyBytes(expr ast.Expr) bool {
	return in.exprReferencesBodyBytesDepth(expr, 0)
}

func (in *inspector) exprReferencesBodyBytesDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 12 {
		return false
	}
	expr = unparen(expr)
	if in.isBodyBytesExprDepth(expr, depth) {
		return true
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		for _, a := range e.Args {
			if in.exprReferencesBodyBytesDepth(a, depth+1) {
				return true
			}
		}
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			return in.exprReferencesBodyBytesDepth(sel.X, depth+1)
		}
	case *ast.SelectorExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1)
	case *ast.UnaryExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1)
	case *ast.StarExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1)
	case *ast.BinaryExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1) || in.exprReferencesBodyBytesDepth(e.Y, depth+1)
	case *ast.IndexExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1) || in.exprReferencesBodyBytesDepth(e.Index, depth+1)
	case *ast.SliceExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1)
	case *ast.TypeAssertExpr:
		return in.exprReferencesBodyBytesDepth(e.X, depth+1)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			if in.exprReferencesBodyBytesDepth(elt, depth+1) {
				return true
			}
		}
	}
	return false
}

func (in *inspector) finalizeRawBody() {
	// JSON plus text/plain requires evidence of raw-text parsing
	// (bodyRawParser); building a bytes.Reader over the body is not enough.
	if in.bodyJSONValid && in.bodyRawParser {
		in.ensureJSONAndTextBody()
		return
	}
	if in.reqBody != nil {
		return
	}
	// bodyJSONParser / bodyRawParser are recorded at the parse call while the
	// bytes are still tracked, so a later reassignment of the byte variable
	// must not drop the parsed body.
	if in.bodyJSONParser {
		in.reqBody = &Body{ContentType: "application/json", Schema: &Schema{Type: "object"}, Required: true}
		return
	}
	if in.bodyRawParser && !in.bodyDecoded {
		in.reqBody = &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Required: true}
	}
}

func (in *inspector) ensureJSONAndTextBody() {
	jsonSch := &Schema{Type: "object"}
	if s := schemaForContentType(in.reqBody, "application/json"); s != nil {
		jsonSch = s
	}
	textSch := &Schema{Type: "string"}
	if s := schemaForContentType(in.reqBody, "text/plain"); s != nil {
		textSch = s
	}
	// Merge into the accumulated body so other media types already found
	// (for example application/xml) are kept.
	in.reqBody = mergeRequestBody(in.reqBody, &Body{ContentType: "application/json", Schema: jsonSch, Required: true})
	in.reqBody = mergeRequestBody(in.reqBody, &Body{ContentType: "text/plain", Schema: textSch, Required: true})
}

func (in *inspector) hasTrackedBodyBytes() bool {
	for _, v := range in.bodyBytesVars {
		if v {
			return true
		}
	}
	return false
}

func schemaForContentType(body *Body, ct string) *Schema {
	if body == nil {
		return nil
	}
	want := bodyContentType(ct)
	if bodyContentType(body.ContentType) == want {
		return body.Schema
	}
	for _, alt := range body.Alternates {
		if alt != nil && bodyContentType(alt.ContentType) == want {
			return alt.Schema
		}
	}
	return nil
}

func bodyContentType(ct string) string {
	ct = normalizeContentType(ct)
	if ct == "" {
		return "application/json"
	}
	return ct
}

func mergeRequestBody(dst, src *Body) *Body {
	if src == nil {
		return dst
	}
	if dst == nil {
		return cloneRequestBody(src)
	}
	if dst == src {
		return dst
	}
	mergeRequestBodyPart(dst, src)
	for _, alt := range src.Alternates {
		mergeRequestBodyPart(dst, alt)
	}
	return dst
}

func mergeRequestBodyPart(dst, part *Body) {
	if dst == nil || part == nil {
		return
	}
	ct := bodyContentType(part.ContentType)
	if bodyContentType(dst.ContentType) == ct {
		dst.Schema = preferConcreteSchema(dst.Schema, part.Schema)
		if part.Required {
			dst.Required = true
		}
		if dst.Example == nil {
			dst.Example = part.Example
		}
		return
	}
	for i, alt := range dst.Alternates {
		if alt == nil || bodyContentType(alt.ContentType) != ct {
			continue
		}
		dst.Alternates[i].Schema = preferConcreteSchema(alt.Schema, part.Schema)
		if part.Required {
			dst.Alternates[i].Required = true
		}
		if dst.Alternates[i].Example == nil {
			dst.Alternates[i].Example = part.Example
		}
		return
	}
	cp := cloneRequestBody(part)
	cp.ContentType = ct
	cp.Alternates = nil
	dst.Alternates = append(dst.Alternates, cp)
}

func preferConcreteSchema(dst, src *Schema) *Schema {
	if isGenericObjectSchema(dst) && !isGenericObjectSchema(src) {
		return src
	}
	if dst == nil {
		return src
	}
	return dst
}

func isGenericObjectSchema(s *Schema) bool {
	if s == nil {
		return true
	}
	if s.Ref != "" || s.Items != nil || s.Additional != nil {
		return false
	}
	if len(s.Properties) > 0 || len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return false
	}
	return s.Type == "object" || s.Type == ""
}

func cloneRequestBody(b *Body) *Body {
	if b == nil {
		return nil
	}
	cp := *b
	if len(b.Alternates) > 0 {
		cp.Alternates = make([]*Body, len(b.Alternates))
		for i, alt := range b.Alternates {
			cp.Alternates[i] = cloneRequestBody(alt)
		}
	}
	return &cp
}
