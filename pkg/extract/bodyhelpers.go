package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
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
	returnKinds       []bodyKind
	returnDirect      []bool
	reqBody           *Body
	bodyJSONValid     bool
	bodyJSONParser    bool
	bodyRawReader     bool
	bodyRawParser     bool
	bodyDecoded       bool
	bodyDecodeDirect  bool
	bodyDecodeTargets []types.Type
	params            []Param
	onPathHeaders     []string
	unknownStatus     bool
}

func (in *inspector) bodyFromUnmarshal(call *ast.CallExpr, sc staticCall) *Body {
	ct := in.unmarshalCodecContentType(sc, call)
	if ct == "" || call == nil || len(call.Args) < 2 {
		return nil
	}
	if !in.isBodyBytesExpr(call.Args[0]) {
		return nil
	}
	in.noteDirectBodyDecode(call.Args[0], call.Args[1])
	required := !in.discardedCallError(call)
	return &Body{
		ContentType: ct,
		Schema:      in.schemaOfBodyTarget(call.Args[1], codecTag(ct)),
		Required:    required,
		discarded:   !required,
	}
}

func (in *inspector) discardedCallError(call *ast.CallExpr) bool {
	return call != nil && in.discardedResultCalls[call]
}

func (in *inspector) discardedErrorResult(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	if in.discardedErrorCalls[call] {
		return true
	}
	// An expression-statement or all-`_` assignment only marks a helper
	// best-effort when the signature actually returns an error. A void
	// helper such as mustValidate(b) may check its decode internally.
	return in.discardedResultCalls[call] && in.callHasErrorResult(call)
}

func (in *inspector) callHasErrorResult(call *ast.CallExpr) bool {
	if call == nil || in.p == nil || in.pkg == nil {
		return false
	}
	sig := signatureOf(in.p.typeOf(in.pkg, call.Fun))
	if sig == nil || sig.Results() == nil {
		return false
	}
	results := sig.Results()
	for i := 0; i < results.Len(); i++ {
		if isErrorType(results.At(i).Type()) {
			return true
		}
	}
	return false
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
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		return in.boundParamType(unary.X)
	}
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.boundParamType(star.X)
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil
	}
	if in.paramTypes != nil {
		if t := in.paramTypes[obj]; t != nil {
			return t
		}
	}
	if in.argTypes != nil {
		return in.argTypes[obj]
	}
	return nil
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
	case sc.Name == "Peek" && in.callHasBodyContentArg(call, 0):
		// Peeking the request body consumes it even when the bytes are
		// later treated as text. Keep a JSON object if nothing more
		// specific is decoded.
		in.bodyJSONParser = true
	case strings.Contains(strings.ToUpper(sc.Name), "JSON") && pkgPath != pkgEncodingJSON && pkgPath != pkgEncodingXML:
		if in.callReferencesBodyBytes(call) {
			in.bodyJSONParser = true
		}
		if in.callHasDirectBodySource(call) {
			if in.inspectableBodyHelper(call, sc) {
				// Provenance comes from inspecting the helper. Promoting
				// the return type here would outrank a discarded decode.
				break
			}
			if body := in.bodyFromCallResult(call); body != nil {
				if in.jsonCallAllowsEmpty(sc, call) {
					body.Required = false
				}
				in.reqBody = mergeRequestBody(in.reqBody, body)
				in.bodyDecoded = true
			}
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
		if in.ctorStoresForeignReader(call) {
			return
		}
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
	for _, h := range in.calleeTargets(call, sc) {
		if h.body == nil {
			continue
		}
		key := in.bodyHelperVisitKey(h, call, sc)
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
		in.seedBodyTracking(child, h, call, sc)
		child.walkBlock(h.body)
		// A helper that peeks/rebuilds the original body as a reader (Peek)
		// still consumed the request body even when it does not JSON-decode it.
		if child.reqBody == nil && child.bodyInputDirect && child.returnsBodyReader() {
			child.bodyJSONParser = true
		}
		child.finalizeRawBody()
		child.applyReturnedBodySchema()
		child.markPeekRequestBody()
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
	if in.isHTTPContextExpr(sc.RecvExpr) || in.isTrackedRequest(sc.RecvExpr) {
		return true
	}
	if len(in.bodyReaderWrapFields(sc.RecvExpr)) > 0 {
		return true
	}
	for _, a := range sc.Args {
		if in.isTrackedRequest(a) || in.isBodyReaderExpr(a) || in.isBodyBytesExpr(a) {
			return true
		}
	}
	return false
}

func (in *inspector) inspectableBodyHelper(call *ast.CallExpr, sc staticCall) bool {
	if in.bodyDepth >= maxBodyHelperDepth {
		return false
	}
	if in.skipBodyHelperPkg(sc) || !in.callPassesBodySource(sc) {
		return false
	}
	for _, h := range in.calleeTargets(call, sc) {
		if h.body != nil {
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

func (in *inspector) seedBodyTracking(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	args := sc.Args
	argOffset := in.methodExprArgOffset(call)
	in.seedBodyReceiver(child, h, call, sc)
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
			if in.isDirectBodyReaderExpr(arg) {
				child.markDirectBodyVar(obj)
				child.bodyInputDirect = true
			}
		case in.isBodyBytesExpr(arg):
			if child.bodyBytesVars == nil {
				child.bodyBytesVars = map[types.Object]bool{}
			}
			child.bodyBytesVars[obj] = true
			if in.isDirectBodyBytesExpr(arg) {
				child.markDirectBodyVar(obj)
				child.bodyInputDirect = true
			}
		}
		in.bindEmptyInterfaceParam(child, obj, arg)
	}
}

func (in *inspector) seedBodyReceiver(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	recv := funcReceiverObject(h.pkg, h.fn)
	if recv == nil || child == nil {
		return
	}
	recvExpr := sc.RecvExpr
	if offset := in.methodExprArgOffset(call); offset > 0 && len(sc.Args) > 0 {
		recvExpr = sc.Args[0]
	}
	if recvExpr == nil {
		return
	}
	if fields := in.bodyReaderWrapFields(recvExpr); len(fields) > 0 {
		child.readerWrapFields = fieldNameSet(fields)
	}
	if !in.isHTTPContextExpr(recvExpr) && !in.isTrackedRequest(recvExpr) && !in.isBodyReaderExpr(recvExpr) && !in.isBodyBytesExpr(recvExpr) && len(child.readerWrapFields) == 0 {
		return
	}
	if child.reqVars == nil {
		child.reqVars = map[types.Object]bool{}
	}
	if in.isHTTPContextExpr(recvExpr) || in.isTrackedRequest(recvExpr) {
		child.reqVars[recv] = true
		if name := recv.Name(); name != "" && name != "_" {
			child.rName = name
		}
	}
	if in.isBodyReaderExpr(recvExpr) {
		if child.bodyReaderVars == nil {
			child.bodyReaderVars = map[types.Object]bool{}
		}
		child.bodyReaderVars[recv] = true
	}
	if in.isBodyBytesExpr(recvExpr) {
		if child.bodyBytesVars == nil {
			child.bodyBytesVars = map[types.Object]bool{}
		}
		child.bodyBytesVars[recv] = true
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

func (in *inspector) bodyHelperVisitKey(h resolvedHandler, call *ast.CallExpr, sc staticCall) string {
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
	args := sc.Args
	argOffset := in.methodExprArgOffset(call)
	recvExpr := sc.RecvExpr
	if argOffset > 0 && len(args) > 0 {
		recvExpr = args[0]
	}
	if recvExpr != nil && (in.isHTTPContextExpr(recvExpr) || in.isTrackedRequest(recvExpr)) {
		b.WriteByte('C')
	} else {
		b.WriteByte('-')
	}
	if recvExpr != nil {
		if fp := wrapFieldsKey(in.bodyReaderWrapFields(recvExpr)); fp != "" {
			b.WriteString(":rw")
			b.WriteString(fp)
		}
		if fp := wrapFieldsKey(in.liveWriterWrapFields(recvExpr)); fp != "" {
			b.WriteString(":ww")
			b.WriteString(fp)
		}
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
			if in.isDirectBodyReaderExpr(arg) {
				b.WriteByte('+')
			}
		case arg != nil && in.isBodyBytesExpr(arg):
			b.WriteByte('Y')
			if in.isDirectBodyBytesExpr(arg) {
				b.WriteByte('+')
			}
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
	direct := in.bodyReturnDirect
	if direct != nil {
		direct = append([]bool(nil), direct...)
	}
	targets := in.bodyDecodeTargets
	if targets != nil {
		targets = append([]types.Type(nil), targets...)
	}
	return bodyHelperResult{
		returnKinds:       kinds,
		returnDirect:      direct,
		reqBody:           cloneRequestBody(in.reqBody),
		bodyJSONValid:     in.bodyJSONValid,
		bodyJSONParser:    in.bodyJSONParser,
		bodyRawReader:     in.bodyRawReader,
		bodyRawParser:     in.bodyRawParser,
		bodyDecoded:       in.bodyDecoded,
		bodyDecodeDirect:  in.bodyDecodeDirect,
		bodyDecodeTargets: targets,
		params:            params,
		onPathHeaders:     onPath,
		unknownStatus:     in.unknownStatus,
	}
}

func (in *inspector) applyBodyHelperResult(call *ast.CallExpr, res bodyHelperResult) {
	if call != nil && call.Pos().IsValid() {
		if in.helperReturnKinds == nil {
			in.helperReturnKinds = map[token.Pos][]bodyKind{}
		}
		in.helperReturnKinds[call.Pos()] = res.returnKinds
		if in.helperReturnDirect == nil {
			in.helperReturnDirect = map[token.Pos][]bool{}
		}
		in.helperReturnDirect[call.Pos()] = res.returnDirect
	}
	body := res.reqBody
	if call != nil && body != nil {
		switch {
		case in.discardedErrorResult(call):
			body = cloneRequestBody(body)
			markBodyDiscarded(body)
		case in.callAllowsEmptyBody(call):
			body = cloneRequestBody(body)
			markBodyOptional(body)
		}
		// A helper that returns its own decode target may promote that type
		// over internal Unmarshal targets. That promotion must not replace a
		// checked payload the caller already decoded.
		if body.fromResult && checkedPayloadForContent(in.reqBody, body.ContentType) {
			body = cloneRequestBody(body)
			body.fromResult = false
		}
	}
	in.reqBody = mergeRequestBody(in.reqBody, body)
	in.bodyJSONValid = in.bodyJSONValid || res.bodyJSONValid
	in.bodyJSONParser = in.bodyJSONParser || res.bodyJSONParser
	in.bodyRawReader = in.bodyRawReader || res.bodyRawReader
	in.bodyRawParser = in.bodyRawParser || res.bodyRawParser
	in.bodyDecoded = in.bodyDecoded || res.bodyDecoded
	if res.bodyDecodeDirect {
		in.bodyDecodeDirect = true
		if len(res.bodyDecodeTargets) > 0 {
			in.bodyDecodeTargets = append(in.bodyDecodeTargets, res.bodyDecodeTargets...)
		}
	}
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
		if isNilIdent(r) {
			continue
		}
		k := in.exprBodyKind(r)
		if k == bodyKindNone {
			k = in.resultTypeBodyKind(r)
		}
		for len(in.bodyReturnKinds) <= i {
			in.bodyReturnKinds = append(in.bodyReturnKinds, bodyKindNone)
			in.bodyReturnDirect = append(in.bodyReturnDirect, false)
		}
		if k != bodyKindNone {
			direct := in.isDirectBodyBytesExpr(r) || in.isDirectBodyReaderExpr(r)
			if in.bodyReturnKinds[i] != bodyKindNone {
				in.bodyReturnDirect[i] = in.bodyReturnDirect[i] && direct
			} else {
				in.bodyReturnDirect[i] = direct
			}
			in.bodyReturnKinds[i] = k
		}
	}
}

func (in *inspector) resultTypeBodyKind(expr ast.Expr) bodyKind {
	if expr == nil || (!in.bodyInputDirect && !in.hasTrackedBodyBytes() && !in.hasTrackedBodyReader()) {
		return bodyKindNone
	}
	t := in.p.typeOf(in.pkg, expr)
	if isReaderLikeType(t) || typeHasReadMethod(t) {
		return bodyKindReader
	}
	if isBodyBytesType(t) {
		return bodyKindBytes
	}
	return bodyKindNone
}

func typeHasReadMethod(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if checkReadMethodSet(t) {
		return true
	}
	if _, ok := t.Underlying().(*types.Pointer); ok {
		return false
	}
	return checkReadMethodSet(types.NewPointer(t))
}

func checkReadMethodSet(t types.Type) bool {
	if t == nil {
		return false
	}
	ms := types.NewMethodSet(t)
	for i := 0; i < ms.Len(); i++ {
		fn, ok := ms.At(i).Obj().(*types.Func)
		if ok && isIOReadMethod(fn) {
			return true
		}
	}
	return false
}

func isIOReadMethod(fn *types.Func) bool {
	if fn == nil || fn.Name() != "Read" {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return false
	}
	params, results := sig.Params(), sig.Results()
	if params == nil || results == nil || params.Len() != 1 || results.Len() != 2 {
		return false
	}
	if !isBodyBytesType(params.At(0).Type()) {
		return false
	}
	n, ok := results.At(0).Type().Underlying().(*types.Basic)
	if !ok || n.Kind() != types.Int {
		return false
	}
	return isErrorType(results.At(1).Type())
}

func (in *inspector) returnsBodyReader() bool {
	for _, k := range in.bodyReturnKinds {
		if k == bodyKindReader {
			return true
		}
	}
	return false
}

func (in *inspector) hasTrackedBodyReader() bool {
	for _, v := range in.bodyReaderVars {
		if v {
			return true
		}
	}
	return false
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
		obj    types.Object
		kind   bodyKind
		idx    int
		direct bool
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
	// Direct flags must be computed before applyBodyTrack clears markers.
	// Otherwise b = []byte(string(b)) loses provenance, and b, c = c, b
	// can mark the wrapped value direct from an earlier target's write.
	for i := range updates {
		u := &updates[i]
		var rhsExpr ast.Expr
		switch {
		case len(rhs) == len(lhs) && u.idx < len(rhs):
			rhsExpr = rhs[u.idx]
		case len(rhs) == 1:
			rhsExpr = rhs[0]
		}
		switch u.kind {
		case bodyKindNone:
			u.direct = false
		case bodyKindBytes:
			u.direct = in.rhsDirectAt(lhs, rhs, u.idx, bodyKindBytes, rhsExpr)
		case bodyKindReader:
			u.direct = in.rhsDirectAt(lhs, rhs, u.idx, bodyKindReader, rhsExpr)
		}
	}
	for _, u := range updates {
		in.applyBodyTrack(u.obj, u.kind)
		if u.direct {
			in.markDirectBodyVar(u.obj)
		}
	}
	for _, rb := range rebinds {
		in.applyParamRebind(rb)
	}
}

func (in *inspector) rhsDirectAt(lhs, rhs []ast.Expr, idx int, want bodyKind, rhsExpr ast.Expr) bool {
	if len(rhs) == 1 && len(lhs) > 1 {
		if call, ok := unparen(rhs[0]).(*ast.CallExpr); ok {
			if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
				return in.helperResultIsDirectAt(call, kinds, want, idx)
			}
		}
	}
	switch want {
	case bodyKindNone:
		return false
	case bodyKindBytes:
		return in.isDirectBodyBytesExpr(rhsExpr)
	case bodyKindReader:
		return in.isDirectBodyReaderExpr(rhsExpr)
	}
	return false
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
	if in.bodyDirectVars != nil {
		delete(in.bodyDirectVars, obj)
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
	if in.isWrappedBodyReader(expr) {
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
	return in.exprTypeIsReader(call) && in.callHasBodyContentArg(call, depth)
}

func (in *inspector) isBodyBytesExprDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 8 {
		return false
	}
	expr = unparen(expr)
	if in.trackedObj(expr, in.bodyBytesVars) {
		return true
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		// PeekedBytes (and similar []byte fields) of a peeked body reader
		// are still the request body.
		return in.exprTypeIsBytes(sel) && in.isBodyReaderExprDepth(sel.X, depth+1)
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
	return in.exprTypeIsBytes(call) && in.callHasBodyContentArg(call, depth)
}

func (in *inspector) callHasBodySourceArg(call *ast.CallExpr, depth int) bool {
	for _, a := range call.Args {
		if in.isTrackedRequest(a) || in.isBodyReaderExprDepth(a, depth+1) || in.isBodyBytesExprDepth(a, depth+1) {
			return true
		}
	}
	return false
}

func (in *inspector) callHasBodyContentArg(call *ast.CallExpr, depth int) bool {
	if call == nil {
		return false
	}
	for _, a := range call.Args {
		if in.isBodyReaderExprDepth(a, depth+1) || in.isBodyBytesExprDepth(a, depth+1) {
			return true
		}
	}
	return false
}

func (in *inspector) callHasDirectBodySource(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	for _, a := range call.Args {
		if in.isDirectBodyBytesExpr(a) || in.isDirectBodyReaderExpr(a) {
			return true
		}
	}
	return false
}

func (in *inspector) markDirectBodyVar(obj types.Object) {
	if obj == nil {
		return
	}
	if in.bodyDirectVars == nil {
		in.bodyDirectVars = map[types.Object]bool{}
	}
	in.bodyDirectVars[obj] = true
}

func (in *inspector) noteDirectBodyDecode(src, target ast.Expr) {
	if !in.isDirectBodyBytesExpr(src) && !in.isDirectBodyReaderExpr(src) {
		return
	}
	in.bodyDecodeDirect = true
	t := stripLeadingPointers(substType(in.concreteArgType(target), in.subst))
	if t == nil || isEmptyInterface(t) {
		return
	}
	in.bodyDecodeTargets = append(in.bodyDecodeTargets, t)
}

func (in *inspector) decoderInput(call *ast.CallExpr) ast.Expr {
	if call == nil {
		return nil
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	inner, ok := unparen(sel.X).(*ast.CallExpr)
	if !ok || len(inner.Args) < 1 {
		return nil
	}
	return inner.Args[0]
}

// isDirectBodyBytesExpr reports whether expr is the request body bytes (or a
// lossless []byte/string conversion of them). fmt.Sprintf wrappers and other
// constructed documents do not qualify, even when they embed the body.
func (in *inspector) isDirectBodyBytesExpr(expr ast.Expr) bool {
	return in.isDirectBodyBytesExprDepth(expr, 0)
}

func (in *inspector) isDirectBodyBytesExprDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 8 {
		return false
	}
	expr = unparen(expr)
	if in.trackedObj(expr, in.bodyDirectVars) {
		return true
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		return in.exprTypeIsBytes(sel) && in.isDirectBodyReaderExprDepth(sel.X, depth+1)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
		return in.helperResultIsDirect(call, kinds, bodyKindBytes)
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isReadAllCall(sc, call) && len(call.Args) > 0 && in.isDirectBodyReaderExprDepth(call.Args[0], depth+1) {
		return true
	}
	if isBytesOrStringConv(call.Fun) && len(call.Args) > 0 {
		return in.isDirectBodyBytesExprDepth(call.Args[0], depth+1)
	}
	return false
}

func (in *inspector) isDirectBodyReaderExpr(expr ast.Expr) bool {
	return in.isDirectBodyReaderExprDepth(expr, 0)
}

func (in *inspector) isDirectBodyReaderExprDepth(expr ast.Expr, depth int) bool {
	if expr == nil || depth > 8 {
		return false
	}
	expr = unparen(expr)
	if in.isRequestBodyExpr(expr) {
		return true
	}
	if in.trackedObj(expr, in.bodyDirectVars) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if kinds, ok := in.helperReturnKinds[call.Pos()]; ok {
		return in.helperResultIsDirect(call, kinds, bodyKindReader)
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isReaderCtorCall(sc, call) && len(call.Args) > 0 {
		arg := call.Args[0]
		return in.isDirectBodyReaderExprDepth(arg, depth+1) || in.isDirectBodyBytesExprDepth(arg, depth+1)
	}
	return false
}

func (in *inspector) helperResultIsDirect(call *ast.CallExpr, kinds []bodyKind, want bodyKind) bool {
	return in.helperResultIsDirectAt(call, kinds, want, 0)
}

func (in *inspector) helperResultIsDirectAt(call *ast.CallExpr, kinds []bodyKind, want bodyKind, idx int) bool {
	if call == nil || in.helperReturnDirect == nil || idx < 0 || idx >= len(kinds) || kinds[idx] != want {
		return false
	}
	dirs := in.helperReturnDirect[call.Pos()]
	return idx < len(dirs) && dirs[idx]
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
	if s := schemaForContentType(in.reqBody, "application/json"); s != nil && !contentTypeIsPeek(in.reqBody, "application/json") {
		jsonSch = s
	}
	textSch := &Schema{Type: "string"}
	if s := schemaForContentType(in.reqBody, "text/plain"); s != nil && !contentTypeIsPeek(in.reqBody, "text/plain") {
		textSch = s
	}
	// Merge into the accumulated body so other media types already found
	// (for example application/xml) are kept. Dual JSON+text is a defining
	// payload, so it outranks a preliminary metadata unmarshal.
	in.reqBody = mergeRequestBody(in.reqBody, &Body{ContentType: "application/json", Schema: jsonSch, Required: true})
	in.reqBody = mergeRequestBody(in.reqBody, &Body{ContentType: "text/plain", Schema: textSch, Required: true})
}

func (in *inspector) markPeekRequestBody() {
	if in.reqBody == nil || !in.returnsOriginalBody() {
		return
	}
	markBodyPeek(in.reqBody)
}

func (in *inspector) returnsOriginalBody() bool {
	n := len(in.bodyReturnDirect)
	for i, k := range in.bodyReturnKinds {
		if k != bodyKindBytes && k != bodyKindReader {
			continue
		}
		if i < n && in.bodyReturnDirect[i] {
			return true
		}
	}
	return false
}

func markBodyPeek(body *Body) {
	if body == nil {
		return
	}
	body.peek = true
	for _, alt := range body.Alternates {
		markBodyPeek(alt)
	}
}

func markBodyOptional(body *Body) {
	if body == nil {
		return
	}
	body.Required = false
	for _, alt := range body.Alternates {
		markBodyOptional(alt)
	}
}

func markBodyDiscarded(body *Body) {
	if body == nil {
		return
	}
	body.Required = false
	body.discarded = true
	body.fromResult = false
	for _, alt := range body.Alternates {
		markBodyDiscarded(alt)
	}
}

func (in *inspector) jsonCallAllowsEmpty(sc staticCall, call *ast.CallExpr) bool {
	if call == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	if !strings.Contains(strings.ToUpper(sc.Name), "JSON") {
		return false
	}
	sig := signatureOf(in.p.typeOf(in.pkg, call.Fun))
	if sig == nil {
		return false
	}
	// call.Fun's type already includes the receiver for method expressions,
	// so index arguments directly against this signature.
	params := sig.Params()
	if params == nil {
		return false
	}
	for i := 0; i < params.Len(); i++ {
		p := params.At(i)
		if p == nil || !boolParamAllowsEmpty(p.Name()) {
			continue
		}
		basic, ok := p.Type().Underlying().(*types.Basic)
		if !ok || basic.Kind() != types.Bool {
			continue
		}
		if i >= len(call.Args) {
			continue
		}
		v, ok := in.p.exprBoolConst(in.pkg, call.Args[i])
		if ok && v {
			return true
		}
	}
	return false
}

// boolParamAllowsEmpty reports whether a boolean parameter name is an
// affirmative allow-empty option (allowEmpty). Names that merely contain
// "empty", including rejectEmpty, do not qualify.
func boolParamAllowsEmpty(name string) bool {
	n := strings.ToLower(strings.ReplaceAll(name, "_", ""))
	if !strings.Contains(n, "empty") {
		return false
	}
	for _, neg := range []string{"reject", "disallow", "forbid", "deny", "nonempty", "notempty", "noempty"} {
		if strings.Contains(n, neg) {
			return false
		}
	}
	for _, pos := range []string{"allowempty", "acceptempty", "permitempty", "ignoreempty"} {
		if strings.Contains(n, pos) {
			return true
		}
	}
	return false
}

func contentTypeIsPeek(body *Body, ct string) bool {
	if body == nil {
		return false
	}
	want := bodyContentType(ct)
	if bodyContentType(body.ContentType) == want {
		return body.peek
	}
	for _, alt := range body.Alternates {
		if alt != nil && bodyContentType(alt.ContentType) == want {
			return alt.peek
		}
	}
	return false
}

func (in *inspector) applyReturnedBodySchema() {
	if in.returnsOriginalBody() {
		return
	}
	// Only when this helper's JSON input is the request body itself. A
	// FileFromJSON call on fmt.Sprintf-wrapped bytes is parsing a shim, not
	// the request document. Helpers that merely take *http.Request and
	// return a domain object are also skipped.
	if !in.bodyInputDirect {
		return
	}
	// Entry-time directness is not enough: the helper may replace its
	// parameter with wrapped bytes and decode those. Promote the return
	// type only when a defining JSON decode used the original document.
	if !in.bodyDecodeDirect {
		return
	}
	// Only JSON parser helpers (FileFromJSON, Unmarshal into a wrapper, …)
	// contribute their return type. A raw-text constructor such as NewReader
	// often returns a scanner/reader struct; that is not the request payload.
	if !in.bodyDecoded && !in.bodyJSONParser && !in.bodyJSONValid {
		return
	}
	t := valueResultType(funcSignature(in.pkg, in.bodyHelperFn))
	if t == nil {
		return
	}
	if !in.shouldPromoteReturnedSchema(t) {
		return
	}
	if body := in.bodyFromResultType(t, "application/json"); body != nil {
		if in.reqBody != nil && !in.reqBody.Required {
			body.Required = false
		}
		// A helper that only discarded Unmarshal errors is still best-effort.
		// Its return type must not outrank a checked payload decode.
		if in.reqBody != nil && (in.reqBody.peek || in.reqBody.discarded) {
			body.peek = in.reqBody.peek
			body.discarded = in.reqBody.discarded
			body.fromResult = false
		}
		in.reqBody = mergeRequestBody(in.reqBody, body)
		in.bodyDecoded = true
	}
}

func (in *inspector) bodyFromCallResult(call *ast.CallExpr) *Body {
	if call == nil {
		return nil
	}
	var body *Body
	sig := signatureOf(in.p.typeOf(in.pkg, call.Fun))
	if sig == nil {
		body = in.bodyFromResultType(firstNonErrorType(in.p.typeOf(in.pkg, call)), "application/json")
	} else {
		body = in.bodyFromResultType(valueResultType(sig), "application/json")
	}
	if body != nil && in.discardedErrorResult(call) {
		markBodyDiscarded(body)
	}
	return body
}

func (in *inspector) callAllowsEmptyBody(call *ast.CallExpr) bool {
	if call == nil || !in.callHasDirectBodySource(call) {
		return false
	}
	sc := in.p.resolveCall(in.pkg, call)
	return in.jsonCallAllowsEmpty(sc, call)
}

func (in *inspector) shouldPromoteReturnedSchema(t types.Type) bool {
	if in.resultMatchesDirectDecode(t) {
		return true
	}
	// A dedicated JSON/XML parser may assemble the returned document from
	// several decoded sections (file, header, control) without ever
	// unmarshaling into the result type itself. A business helper that
	// converts one decoded request into a different value is not promoted.
	if distinctDecodeTargetCount(in.bodyDecodeTargets) < 2 {
		return false
	}
	if !jsonParserFuncName(bodyHelperFuncName(in.bodyHelperFn)) {
		return false
	}
	want := stripLeadingPointers(substType(t, in.subst))
	return isJSONDocumentType(want)
}

func (in *inspector) resultMatchesDirectDecode(t types.Type) bool {
	t = stripLeadingPointers(substType(t, in.subst))
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	for _, got := range in.bodyDecodeTargets {
		got = stripLeadingPointers(substType(got, in.subst))
		if got == nil {
			continue
		}
		if types.Identical(t, types.Unalias(got)) {
			return true
		}
	}
	return false
}

func bodyHelperFuncName(fn ast.Node) string {
	fd, ok := fn.(*ast.FuncDecl)
	if !ok || fd == nil || fd.Name == nil {
		return ""
	}
	return fd.Name.Name
}

func jsonParserFuncName(name string) bool {
	n := strings.ToUpper(strings.ReplaceAll(name, "_", ""))
	for _, p := range []string{"FROMJSON", "FROMXML", "PARSEJSON", "PARSEXML", "READJSON", "READXML"} {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

func distinctDecodeTargetCount(ts []types.Type) int {
	n := 0
	for i, t := range ts {
		t = stripLeadingPointers(t)
		if t == nil {
			continue
		}
		t = types.Unalias(t)
		dup := false
		for j := 0; j < i; j++ {
			u := stripLeadingPointers(ts[j])
			if u == nil {
				continue
			}
			if types.Identical(t, types.Unalias(u)) {
				dup = true
				break
			}
		}
		if !dup {
			n++
		}
	}
	return n
}

func (in *inspector) bodyFromResultType(t types.Type, ct string) *Body {
	t = stripLeadingPointers(t)
	if t == nil || !isJSONDocumentType(t) {
		return nil
	}
	if ct == "" {
		ct = "application/json"
	}
	return &Body{
		ContentType: ct,
		Schema:      in.p.schemaOfTag(substType(t, in.subst), in.schemas, codecTag(ct)),
		Required:    true,
		fromResult:  true,
	}
}

func valueResultType(sig *types.Signature) types.Type {
	if sig == nil {
		return nil
	}
	results := sig.Results()
	if results == nil {
		return nil
	}
	var found types.Type
	for i := 0; i < results.Len(); i++ {
		t := results.At(i).Type()
		if isErrorType(t) {
			continue
		}
		if isBodyBytesType(t) || isReaderLikeType(t) {
			return nil
		}
		if isEmptyInterface(t) {
			continue
		}
		if found == nil && isJSONDocumentType(t) {
			found = t
		}
	}
	return found
}

func firstNonErrorType(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	if tup, ok := t.(*types.Tuple); ok {
		for i := 0; i < tup.Len(); i++ {
			rt := tup.At(i).Type()
			if isErrorType(rt) || isEmptyInterface(rt) || isBodyBytesType(rt) || isReaderLikeType(rt) {
				continue
			}
			if isJSONDocumentType(rt) {
				return rt
			}
		}
		return nil
	}
	if isErrorType(t) || isEmptyInterface(t) || isBodyBytesType(t) || isReaderLikeType(t) {
		return nil
	}
	if isJSONDocumentType(t) {
		return t
	}
	return nil
}

func isJSONDocumentType(t types.Type) bool {
	t = stripLeadingPointers(t)
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if isErrorType(t) || isEmptyInterface(t) || isBodyBytesType(t) || isReaderLikeType(t) {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Map, *types.Slice, *types.Array:
		return true
	case *types.Struct:
		// os.File and internal result structs have no json tags; they are
		// not request documents even though they are structs.
		return structHasCodecTag(u, "json") || structHasCodecTag(u, "xml")
	}
	return false
}

func structHasCodecTag(st *types.Struct, key string) bool {
	if st == nil || key == "" {
		return false
	}
	return structHasCodecTagDepth(st, key, 0)
}

func structHasCodecTagDepth(st *types.Struct, key string, depth int) bool {
	if st == nil || depth > 8 {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		tag := reflect.StructTag(st.Tag(i)).Get(key)
		if tag != "" && tag != "-" {
			return true
		}
		f := st.Field(i)
		if f == nil || !f.Anonymous() {
			continue
		}
		emb := stripLeadingPointers(f.Type())
		if emb == nil {
			continue
		}
		embSt, ok := emb.Underlying().(*types.Struct)
		if ok && structHasCodecTagDepth(embSt, key, depth+1) {
			return true
		}
	}
	return false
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
		mergeSameContentBody(dst, part)
		return
	}
	for i, alt := range dst.Alternates {
		if alt == nil || bodyContentType(alt.ContentType) != ct {
			continue
		}
		mergeSameContentBody(dst.Alternates[i], part)
		liftBodyRequired(dst, dst.Alternates[i])
		return
	}
	cp := cloneRequestBody(part)
	cp.ContentType = ct
	cp.Alternates = nil
	dst.Alternates = append(dst.Alternates, cp)
	liftBodyRequired(dst, cp)
}

func liftBodyRequired(dst, part *Body) {
	if dst != nil && part != nil && part.Required {
		dst.Required = true
	}
}

func checkedPayloadForContent(body *Body, ct string) bool {
	if body == nil {
		return false
	}
	ct = bodyContentType(ct)
	if bodyContentType(body.ContentType) == ct {
		return isCheckedPayload(body)
	}
	for _, alt := range body.Alternates {
		if alt != nil && bodyContentType(alt.ContentType) == ct {
			return isCheckedPayload(alt)
		}
	}
	return false
}

func isCheckedPayload(b *Body) bool {
	return b != nil && b.Required && !b.peek && !b.discarded
}

func mergeSameContentBody(dst, part *Body) {
	if dst == nil || part == nil {
		return
	}
	dstRank, partRank := bodyRank(dst), bodyRank(part)
	switch {
	case partRank > dstRank:
		assignBodySchema(dst, part)
	case partRank < dstRank:
		if dst.Example == nil {
			dst.Example = part.Example
		}
	default:
		// Sequential best-effort decodes of the same bytes: the later
		// concrete type is the payload. Parser return types last-win so a
		// FileFromJSON helper replaces an internal metadata wrapper.
		// Error-checked payload decodes keep first-wins so a library
		// parser's last Decode cannot replace the first.
		lastWins := dst.peek && part.peek || (!dst.Required && !part.Required) || (dst.fromResult && part.fromResult)
		dst.Schema = preferConcreteSchemaLast(dst.Schema, part.Schema, lastWins)
		if part.Required {
			dst.Required = true
		}
		if dst.Example == nil {
			dst.Example = part.Example
		}
		dst.peek = dst.peek && part.peek
		dst.discarded = dst.discarded && part.discarded
		dst.fromResult = dst.fromResult && part.fromResult
	}
}

func bodyRank(b *Body) int {
	if b == nil {
		return -1
	}
	if b.fromResult {
		return 2
	}
	if b.peek || b.discarded {
		return 0
	}
	return 1
}

func assignBodySchema(dst, part *Body) {
	if dst == nil || part == nil {
		return
	}
	dst.Schema = part.Schema
	dst.Required = part.Required
	dst.peek = part.peek
	dst.discarded = part.discarded
	dst.fromResult = part.fromResult
	if part.Example != nil {
		dst.Example = part.Example
	}
}

func preferConcreteSchema(dst, src *Schema) *Schema {
	return preferConcreteSchemaLast(dst, src, false)
}

func preferConcreteSchemaLast(dst, src *Schema, lastWins bool) *Schema {
	if isGenericObjectSchema(dst) && !isGenericObjectSchema(src) {
		return src
	}
	if dst == nil {
		return src
	}
	if lastWins && !isGenericObjectSchema(src) {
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
