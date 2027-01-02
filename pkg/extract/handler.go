package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const maxHandlerDepth = 8
const maxQueryHelperDepth = 4
const maxBodyHelperDepth = 4

type handlerInfo struct {
	params        []Param
	body          *Body
	responses     []Response
	methods       []string
	unknownStatus bool
	// resultInts are constant or typed HTTP statuses this handler-like
	// function returns. They are not responses until a wrapper writes them.
	resultInts []int
	// resultIntsUnknown is true when some return path yields an int status
	// that could not be resolved (a dynamic or non-constant value).
	resultIntsUnknown bool
	// finalStatus is the inspector's active WriteHeader code after walking
	// this helper. mergeChild copies it onto the caller so a later body write
	// attaches to the helper's status (WriteHeader(404) then caller Encode).
	finalStatus int
	// finalStatuses holds finalStatus alternatives when branches committed
	// different final statuses.
	finalStatuses []int
	// fallOpen is true when a Gin handler or followed helper/closure can
	// finish without writing a response (Gin then replies 200). Abort-only
	// functions leave this false so they do not pick up an implicit 200.
	fallOpen bool
	// alwaysWrites is true when every path through a Gin function writes or
	// aborts. Callers treat that callee as a definite write.
	alwaysWrites bool
	// wroteAll is true when every path that returns to the caller wrote a
	// status. mergeChild uses it to decide whether the caller has written.
	wroteAll bool
	// sawBody is true when every path that returns to the caller wrote a
	// response body. Sequential writes on those paths continue the
	// committed representation. Mixed return paths stay false so exclusive
	// representations are not lost.
	sawBody bool
	// ginBindShadow400 is true when this helper discarded a Gin Bind error
	// so a later write on the caller still describes the committed 400 body.
	ginBindShadow400 bool
	// methodOut is the method seen by the next middleware. For a returned
	// request-path closure that delegates (next.ServeHTTP / next(w, r) /
	// c.Next()), this is the method at delegation; otherwise it is the
	// method at completion of this function or of a returned closure.
	methodOut methodKnow
	// methodLive is this function's own r.Method / c.Request.Method after
	// walking its body, not including method rewrites that live only inside
	// a constructed/returned closure. Helper-call analysis restores this
	// into the caller.
	methodLive methodKnow
	auth       authObs
	// onPathHeaders are canonical names of header params observed on the
	// request path. Uncalled nested function literals still contribute to
	// params (response/param over-approximation) but not to this set.
	onPathHeaders []string
	// onPathAuthGate is true when a 401/403 was observed on the request path.
	onPathAuthGate bool
	// securityGates are independent authentication gates. Each inner slice
	// is one gate's OR alternatives (schemes accepted within one middleware
	// or handler). Gates combine by AND (cross product) at finishRoute.
	securityGates [][]SecurityRequirement
	// sequentialAuth is true when sequentialAuthRejectGates covered the
	// inspector-observed schemes (including schemes it considered and
	// skipped). applyAuthSecurity must not fall back to inspector OR
	// alternatives, even when the sequential result is empty.
	sequentialAuth bool
	// queryDirty is true when this function mutated a captured or
	// argument query container. Callers inherit that state.
	queryDirty bool
}

type resolvedHandler struct {
	pkg  *packages.Package
	file *ast.File
	body *ast.BlockStmt
	fn   ast.Node
	name string
	// skipAdoptReturns is true when this body is inspected as a callee of a
	// statement or helper call. Returned handler closures are not on the
	// request path unless the result is later invoked (ServeHTTP).
	skipAdoptReturns bool
	// subst is the call-site instantiation of a generic helper (T → Status).
	subst *typeSubst
	// inheritedStatus is the caller's active WriteHeader code, used when the
	// helper writes a body without calling WriteHeader itself.
	inheritedStatus int
	// inheritedStatuses holds the committed codes when control-flow branches
	// committed different final statuses before the call (e.g. 400 vs 409).
	inheritedStatuses []int
	// inheritedBody is true when the caller already wrote a response body
	// on this path, so a helper write continues that representation.
	inheritedBody bool
	// handlerArgs maps captured handler-like parameters of an enclosing
	// factory to the expressions passed at the call site (handle(create)
	// binds fn → create). Used so the returned closure can inspect the
	// concrete callee and bind statuses it returns.
	handlerArgs map[types.Object]handlerArgBind
	// writerWrapFields are receiver field names that store the live
	// ResponseWriter (possibly through bufio.NewWriter).
	writerWrapFields []string
	// readerWrapFields are receiver field names that store the request body
	// reader (possibly through bufio.NewReader/NewScanner).
	readerWrapFields []string
	// inheritedContentType is the caller's Content-Type header so a wrapped
	// write can attach the media type set before NewWriter(w).Write.
	inheritedContentType string
}

// handlerArgBind is one factory-call argument that a captured handler
// parameter refers to.
type handlerArgBind struct {
	pkg  *packages.Package
	expr ast.Expr
}

func (p *Program) inspectHandler(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema) handlerInfo {
	return p.inspectHandlerFilter(pkg, expr, schemas, "")
}

func (p *Program) inspectHandlerFilter(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, filterMethod string) handlerInfo {
	return p.inspectHandlerFilterIn(pkg, expr, schemas, filterMethod, methodKnow{})
}

func (p *Program) inspectHandlerFilterIn(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, filterMethod string, incoming methodKnow) handlerInfo {
	info := p.inspectHandlerRawFilterIn(pkg, expr, schemas, filterMethod, incoming)
	return finalizeHandlerInfo(info)
}

func (p *Program) inspectHandlerRaw(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema) handlerInfo {
	return p.inspectHandlerRawFilter(pkg, expr, schemas, "")
}

func (p *Program) inspectHandlerRawFilter(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, filterMethod string) handlerInfo {
	return p.inspectHandlerRawFilterIn(pkg, expr, schemas, filterMethod, methodKnow{})
}

type handlerInspectKey struct {
	obj     types.Object
	pos     token.Pos
	filter  string
	known   bool
	value   string
	invalid bool
}

func (p *Program) handlerInspectCacheKey(pkg *packages.Package, expr ast.Expr, filterMethod string, incoming methodKnow) (handlerInspectKey, bool) {
	var zero handlerInspectKey
	if p == nil || expr == nil {
		return zero, false
	}
	if len(p.statusBindStack) > 0 || len(p.factoryStrStack) > 0 {
		return zero, false
	}
	expr = unparen(expr)
	if handlerExprIsGenericInst(pkg, expr) {
		return zero, false
	}
	if lit, ok := expr.(*ast.FuncLit); ok {
		if !lit.Pos().IsValid() {
			return zero, false
		}
		return handlerInspectKey{
			pos:     lit.Pos(),
			filter:  filterMethod,
			known:   incoming.known,
			value:   incoming.value,
			invalid: incoming.invalid,
		}, true
	}
	if pkg == nil {
		return zero, false
	}
	obj := p.objectOf(pkg, expr)
	if obj == nil {
		return zero, false
	}
	if genericHandlerObj(obj) {
		return zero, false
	}
	key := handlerInspectKey{
		obj:     obj,
		filter:  filterMethod,
		known:   incoming.known,
		value:   incoming.value,
		invalid: incoming.invalid,
	}
	if _, isVar := obj.(*types.Var); isVar && len(p.varInits[obj]) > 1 {
		if !expr.Pos().IsValid() {
			return zero, false
		}
		key.obj = nil
		key.pos = expr.Pos()
	}
	return key, true
}

// handlerExprIsGenericInst reports an instantiated generic handler such as
// handle[string]. objectOf strips the index syntax, so these must not share
// a cache entry with handle[int]. Unresolved index expressions are treated
// as generic so they are not cached incorrectly.
func handlerExprIsGenericInst(pkg *packages.Package, expr ast.Expr) bool {
	switch e := unparen(expr).(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		if pkg == nil || pkg.TypesInfo == nil || pkg.TypesInfo.Instances == nil {
			return true
		}
		return isGenericInstantiation(pkg, indexOperand(e))
	}
	return false
}

func genericHandlerObj(obj types.Object) bool {
	fn, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	if origin := fn.Origin(); origin != nil && origin != fn {
		return true
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return false
	}
	if sig.TypeParams().Len() > 0 {
		return true
	}
	recv := sig.Recv()
	if recv == nil {
		return false
	}
	t := recv.Type()
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	return ok && named.TypeParams().Len() > 0
}

func (p *Program) inspectHandlerRawFilterIn(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, filterMethod string, incoming methodKnow) handlerInfo {
	var info handlerInfo
	cached := false
	if key, ok := p.handlerInspectCacheKey(pkg, expr, filterMethod, incoming); ok {
		if p.handlerInspectCache != nil {
			if hit, ok := p.handlerInspectCache[key]; ok {
				info = cloneHandlerInfo(hit)
				cached = true
			}
		}
	}
	if !cached {
		info = p.inspectHandlerRawFilterInUncached(pkg, expr, schemas, filterMethod, incoming)
		if key, ok := p.handlerInspectCacheKey(pkg, expr, filterMethod, incoming); ok {
			if p.handlerInspectCache == nil {
				p.handlerInspectCache = map[handlerInspectKey]handlerInfo{}
			}
			p.handlerInspectCache[key] = cloneHandlerInfo(info)
		}
	}
	p.applyMCPStreamableHTTP(pkg, expr, &info, filterMethod, schemas)
	return info
}

func cloneHandlerInfo(info handlerInfo) handlerInfo {
	info.params = cloneParams(info.params)
	info.body = cloneRequestBody(info.body)
	info.responses = cloneResponses(info.responses)
	if len(info.methods) > 0 {
		info.methods = append([]string(nil), info.methods...)
	}
	info.resultInts = cloneInts(info.resultInts)
	info.finalStatuses = cloneInts(info.finalStatuses)
	if len(info.onPathHeaders) > 0 {
		info.onPathHeaders = append([]string(nil), info.onPathHeaders...)
	}
	info.securityGates = cloneSecurityGates(info.securityGates)
	return info
}

func cloneParams(ps []Param) []Param {
	if len(ps) == 0 {
		return nil
	}
	return append([]Param(nil), ps...)
}

func cloneResponses(rs []Response) []Response {
	if len(rs) == 0 {
		return nil
	}
	out := make([]Response, len(rs))
	for i, r := range rs {
		r.Body = cloneRequestBody(r.Body)
		r.Headers = cloneHeaders(r.Headers)
		out[i] = r
	}
	return out
}

func cloneSecurityGates(gates [][]SecurityRequirement) [][]SecurityRequirement {
	if len(gates) == 0 {
		return nil
	}
	out := make([][]SecurityRequirement, len(gates))
	for i, gate := range gates {
		if len(gate) == 0 {
			continue
		}
		cp := make([]SecurityRequirement, len(gate))
		for j, req := range gate {
			if req == nil {
				continue
			}
			m := make(SecurityRequirement, len(req))
			for k, v := range req {
				if v == nil {
					m[k] = nil
					continue
				}
				m[k] = append([]string{}, v...)
			}
			cp[j] = m
		}
		out[i] = cp
	}
	return out
}

func (p *Program) sharedHelperCacheOK() bool {
	return p != nil && len(p.factoryStrStack) == 0
}

func (p *Program) inspectHandlerRawFilterInUncached(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, filterMethod string, incoming methodKnow) handlerInfo {
	var info handlerInfo
	info.methodOut = incoming
	visited := newVisitSet()
	hadMethod := false
	var bodies []authBody
	nBodies := 0
	for _, h := range p.resolveHandler(pkg, expr, 0) {
		bodies = append(bodies, authBody{pkg: h.pkg, body: h.body})
		got := p.inspectResolvedIn(h, schemas, visited, 0, filterMethod, incoming)
		info.params = mergeParams(info.params, got.params)
		if h.body != nil {
			nBodies++
		}
		info.body = mergeRequestBody(info.body, got.body)
		info.responses = mergeResponses(info.responses, got.responses, schemas)
		info.methods = sortMethods(append(info.methods, got.methods...))
		info.auth.merge(got.auth)
		info.mergeSecurityProvenance(got)
		if got.unknownStatus {
			info.unknownStatus = true
		}
		if got.fallOpen {
			info.fallOpen = true
		}
		if got.alwaysWrites && !got.fallOpen {
			info.alwaysWrites = true
		}
		if !hadMethod {
			info.methodOut = got.methodOut
			hadMethod = true
		} else {
			info.methodOut = joinMethodKnow(info.methodOut, got.methodOut)
		}
	}
	if info.fallOpen {
		info.alwaysWrites = false
	}
	if nBodies > 1 {
		info.params = clearInferredQueryRequired(info.params)
	}
	p.applyGoKitEndpointResponses(pkg, expr, &info, schemas)
	attachSecurityGate(p, &info, filterMethod, bodies...)
	return info
}

// infoForMethod re-inspects a handler that branches on r.Method so each
// operation keeps only the statuses, bodies, and params reachable for method.
// Handlers that do not branch reuse unfiltered unless a helper used as an
// if-condition returns false unless the method is GET, or the handler
// delegates to an MCP streamable HTTP handler.
func (p *Program) infoForMethod(pkg *packages.Package, expr ast.Expr, schemas map[string]*Schema, method string, unfiltered handlerInfo) handlerInfo {
	if method == "" {
		return unfiltered
	}
	if len(unfiltered.methods) == 0 && !p.needsMethodFilter(pkg, expr) {
		return unfiltered
	}
	return p.inspectHandlerFilter(pkg, expr, schemas, method)
}

func (p *Program) needsMethodFilter(pkg *packages.Package, expr ast.Expr) bool {
	if p.reachesMCPStreamableHTTP(pkg, expr, 0, nil, mcpReachCtx{}) {
		return true
	}
	return p.hasMethodGuardHelper(pkg, expr, 0, nil)
}

func finalizeHandlerInfo(info handlerInfo) handlerInfo {
	if hasSuccessOrRedirect(info.responses) {
		return info
	}
	if len(info.responses) == 0 {
		info.responses = []Response{{
			Status:      http.StatusOK,
			Description: statusText(http.StatusOK),
		}}
		return info
	}
	// Gin replies 200 when a handler returns without writing. Record that
	// only when some path can complete without a write or abort; abort-only
	// handlers (AbortWithError/AbortWithStatus) stay as recorded 4xx/5xx.
	if info.fallOpen {
		info.responses = mergeResponses(info.responses, []Response{{
			Status:      http.StatusOK,
			Description: statusText(http.StatusOK),
		}}, nil)
	}
	return info
}

func hasSuccessOrRedirect(resps []Response) bool {
	for _, r := range resps {
		if r.Status >= 200 && r.Status < 400 {
			return true
		}
	}
	return false
}

type visitSet struct {
	inProgress map[string]bool
	done       map[string]handlerInfo
}

func newVisitSet() *visitSet {
	return &visitSet{
		inProgress: map[string]bool{},
		done:       map[string]handlerInfo{},
	}
}

func (v *visitSet) start(key string) (handlerInfo, bool) {
	if v == nil {
		return handlerInfo{}, false
	}
	if info, ok := v.done[key]; ok {
		return info, true
	}
	if v.inProgress[key] {
		return handlerInfo{}, true
	}
	if v.inProgress == nil {
		v.inProgress = map[string]bool{}
	}
	v.inProgress[key] = true
	return handlerInfo{}, false
}

func (v *visitSet) finish(key string, info handlerInfo) {
	if v == nil {
		return
	}
	delete(v.inProgress, key)
	if v.done == nil {
		v.done = map[string]handlerInfo{}
	}
	v.done[key] = info
}

func (v *visitSet) markInProgress(key string) {
	if v == nil || key == "" {
		return
	}
	if v.inProgress == nil {
		v.inProgress = map[string]bool{}
	}
	v.inProgress[key] = true
}

func (p *Program) inspectResolved(h resolvedHandler, schemas map[string]*Schema, visited *visitSet, depth int, filterMethod string) handlerInfo {
	return p.inspectResolvedBoundIn(h, schemas, visited, depth, filterMethod, nil, methodKnow{})
}

func (p *Program) inspectResolvedBound(h resolvedHandler, schemas map[string]*Schema, visited *visitSet, depth int, filterMethod string, bind *argBindings) handlerInfo {
	return p.inspectResolvedBoundIn(h, schemas, visited, depth, filterMethod, bind, methodKnow{})
}

func (p *Program) inspectResolvedIn(h resolvedHandler, schemas map[string]*Schema, visited *visitSet, depth int, filterMethod string, incoming methodKnow) handlerInfo {
	return p.inspectResolvedBoundIn(h, schemas, visited, depth, filterMethod, nil, incoming)
}

func (p *Program) inspectResolvedBoundIn(h resolvedHandler, schemas map[string]*Schema, visited *visitSet, depth int, filterMethod string, bind *argBindings, incoming methodKnow) handlerInfo {
	var info handlerInfo
	info.methodOut = incoming
	info.methodLive = incoming
	if h.body == nil || depth > maxHandlerDepth {
		return info
	}
	var binds map[types.Object]int
	if bind != nil {
		binds = bind.statusBinds
	}
	key := inspectVisitKey(h, bind, incoming, filterMethod)
	if fp := statusBindFingerprint(binds); fp != "" {
		key += ":" + fp
	}
	if cached, skip := visited.start(key); skip {
		return cached
	}

	if binds == nil {
		binds = map[types.Object]int{}
	}
	p.pushStatusBinds(binds)
	defer p.popStatusBinds()

	in := p.newInspector(h, schemas, visited, depth, filterMethod)
	in.subst = h.subst
	if len(h.inheritedStatuses) > 0 {
		in.sawWrite = true
		in.statusChoices = cloneInts(h.inheritedStatuses)
		for _, code := range h.inheritedStatuses {
			in.responses = mergeResponses(in.responses, []Response{{
				Status:      code,
				Description: statusText(code),
			}}, schemas)
			in.noteOnPathAuthGate(code)
		}
	} else if h.inheritedStatus > 0 && !isInformationalStatus(h.inheritedStatus) {
		in.sawWrite = true
		in.activeStatus = h.inheritedStatus
		in.noteOnPathAuthGate(h.inheritedStatus)
	} else if h.inheritedStatus < 0 {
		// Caller already committed WriteHeader with an unresolved code
		// (ErrorResponseStatus(w, status, err) then encodeError). Seed
		// sawWrite so encodeError does not invent 200; that 200 would
		// mergeBody-steal a later success JsonResponse body. Same-function
		// WriteHeader(code)+Encode still attaches to 200 (see attachBody).
		in.sawWrite = true
	}
	if h.inheritedBody {
		in.sawBody = true
	}
	in.applyArgBindings(bind)
	in.applyIOWrap(h)
	if bind != nil && bind.copyLists {
		in.rangeLists = cloneStringListMap(bind.rangeLists)
		in.stringLists = cloneStringListMap(bind.stringLists)
		in.stringListStores = cloneStringListAliases(bind.listAliases)
		for k, v := range bind.queryVars {
			in.queryVars[k] = v
		}
		for k, v := range bind.urlVars {
			in.urlVars[k] = v
		}
		for k, v := range bind.reqVars {
			in.reqVars[k] = v
		}
		for k, v := range bind.ginCtxVars {
			in.ginCtxVars[k] = v
		}
		for k, v := range bind.nextHandlers {
			in.nextHandlers[k] = v
		}
	}
	in.statusBinds = binds
	in.handlerArgs = h.handlerArgs
	in.seedIncomingRequest(h.fn)
	in.seedNextHandlers(h.fn)
	in.restoreMethodKnow(incoming)
	in.walkBlock(h.body)
	if in.pendingZeroOK {
		in.recordResponse(http.StatusOK, nil)
	}
	in.finalizeRawBody()
	in.applyReturnedBodySchema()
	in.markPeekRequestBody()
	info.params = in.params
	info.body = in.reqBody
	info.responses = in.responses
	info.methods = sortMethods(in.methods)
	info.unknownStatus = in.unknownStatus
	if in.recordsReturnedStatus() {
		info.resultInts = uniqueInts(in.retCodes)
		info.resultIntsUnknown = in.retUnknown
		if !in.retHas {
			info.resultIntsUnknown = true
		}
	}
	info.finalStatus = in.activeStatus
	info.finalStatuses = cloneInts(in.statusChoices)
	in.finishOpen()
	info.fallOpen = in.fallOpen
	info.alwaysWrites = in.wroteDefinite && !in.fallOpen
	info.wroteAll = in.mustWrite
	if !in.returned && !in.unreachable {
		in.noteReturnBody()
	}
	if in.retBodySet {
		info.sawBody = in.retBody
	} else {
		info.sawBody = in.sawBody
	}
	info.ginBindShadow400 = in.ginBindShadow400
	info.methodLive = in.snapshotMethodKnow()
	info.methodOut = info.methodLive
	if in.hadAdoptedMethod {
		info.methodOut = in.adoptedMethod
	} else if in.delegated {
		info.methodOut = in.methodAtDelegation
	}
	info.auth = in.auth
	info.onPathHeaders = in.onPathHeaders
	info.onPathAuthGate = in.onPathAuthGate
	info.queryDirty = in.queryValuesDirty
	visited.finish(key, info)
	return info
}

func methodKnowKey(k methodKnow) string {
	if k.invalid {
		return "I"
	}
	if k.known {
		return "K" + k.value
	}
	return "U"
}

// inspectVisitKey identifies a completed inspection. The result depends on
// argument bindings, filterMethod, incoming r.Method state, and whether
// returned handlers are adopted (skipAdoptReturns). Depth is omitted: this
// set also guards recursion, and maxHandlerDepth already caps nested walks.
// Keying on depth would re-enter the same helper at every depth.
func inspectVisitKey(h resolvedHandler, bind *argBindings, incoming methodKnow, filterMethod string) string {
	key := h.pkg.PkgPath + ":" + h.name + ":" + strconv.Itoa(int(h.body.Pos()))
	// Generic instantiation and inherited WriteHeader status change the
	// inspection result, so they are part of the cache key (PR #76).
	key += inspectKeySuffix(h)
	key += "\x00f:" + filterMethod + "\x00m:" + methodKnowKey(incoming)
	if h.skipAdoptReturns {
		key += "\x00skipAdopt"
	}
	if bind == nil {
		return key
	}
	key += captureFingerprint(bind)
	objs := funcParamObjects(h.pkg, h.fn)
	if len(objs) == 0 {
		return key
	}
	var b strings.Builder
	b.WriteString(key)
	for _, obj := range objs {
		b.WriteByte('|')
		if obj == nil {
			continue
		}
		if t, ok := bind.types[obj]; ok && t != nil {
			b.WriteString(t.String())
		}
		b.WriteByte('@')
		if n, ok := bind.ints[obj]; ok {
			b.WriteString(strconv.Itoa(n))
		}
		if bind.intUnknown != nil && bind.intUnknown[obj] {
			b.WriteByte('?')
		}
		b.WriteByte('@')
		if s, ok := bind.strs[obj]; ok {
			b.WriteString(s)
		}
		b.WriteByte('@')
		if k, ok := bind.bindKinds[obj]; ok {
			b.WriteString(k)
		}
	}
	return b.String()
}

func captureFingerprint(bind *argBindings) string {
	if bind == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\x00c:")
	b.WriteString(objBoolFingerprint(bind.reqVars))
	b.WriteByte('|')
	b.WriteString(objBoolFingerprint(bind.queryVars))
	b.WriteByte('|')
	b.WriteString(objBoolFingerprint(bind.urlVars))
	b.WriteByte('|')
	b.WriteString(objBoolFingerprint(bind.ginCtxVars))
	b.WriteByte('|')
	b.WriteString(objBoolFingerprint(bind.nextHandlers))
	if bind.queryValuesDirty {
		b.WriteByte('d')
	} else {
		b.WriteByte('c')
	}
	return b.String()
}

func objBoolFingerprint(m map[types.Object]bool) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for obj, ok := range m {
		if !ok || obj == nil {
			continue
		}
		keys = append(keys, strconv.Itoa(int(obj.Pos()))+":"+obj.Name())
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

func (p *Program) newInspector(h resolvedHandler, schemas map[string]*Schema, visited *visitSet, depth int, filterMethod string) *inspector {
	wName, rName, cName := handlerParamNames(h.pkg, h.fn)
	return &inspector{
		p:                  p,
		pkg:                h.pkg,
		file:               h.file,
		schemas:            schemas,
		visited:            visited,
		wName:              wName,
		rName:              rName,
		cName:              cName,
		depth:              depth,
		queryReqLive:       true,
		queryHasGoto:       stmtContainsGoto(h.body),
		filterMethod:       filterMethod,
		encoderVars:        map[string]string{},
		encoderBufVars:     map[types.Object]bool{},
		encoderBufObjs:     map[types.Object][]types.Object{},
		bufferEncodeBodies: map[types.Object][]*bufferEncode{},
		marshalVars:        map[string]*Body{},
		valueVars:          map[string]ast.Expr{},
		muxVars:            map[types.Object]bool{},
		ginCtxVars:         map[types.Object]bool{},
		queryVars:          map[types.Object]bool{},
		urlVars:            map[types.Object]bool{},
		reqVars:            map[types.Object]bool{},
		methodVars:         map[types.Object]bool{},
		pathVars:           map[types.Object]bool{},
		methodSnapshots:    map[types.Object]methodKnow{},
		queryVisited:       map[string]bool{},
		bodyReaderVars:     map[types.Object]bool{},
		bodyBytesVars:      map[types.Object]bool{},
		bodyDirectVars:     map[types.Object]bool{},
		writerWrapVars:     map[types.Object][]string{},
		readerWrapVars:     map[types.Object][]string{},
		writerWrapFields:   map[string]bool{},
		readerWrapFields:   map[string]bool{},
		paramTypes:         map[types.Object]types.Type{},
		bodyInProgress:     map[string]bool{},
		bodyHelperCache:    map[string]bodyHelperResult{},
		queryValueVars:     map[types.Object]queryValueBind{},
		argTypes:           map[types.Object]types.Type{},
		argPayloads:        map[types.Object][]types.Type{},
		argInts:            map[types.Object]int{},
		argStrs:            map[types.Object]string{},
		argBindKinds:       map[types.Object]string{},
		argIntChoices:      map[types.Object][]int{},
		intUnknown:         map[types.Object]bool{},
		errAlwaysNil:       map[types.Object]bool{},
		nextHandlers:       map[types.Object]bool{},
		open:               true,
		ginRelated:         cName != "",
		skipAdoptReturns:   h.skipAdoptReturns,
		bodyHelperFn:       h.fn,
	}
}

func handlerParamNames(pkg *packages.Package, fn ast.Node) (wName, rName, cName string) {
	var fields []*ast.Field
	switch n := fn.(type) {
	case *ast.FuncDecl:
		if n.Type != nil && n.Type.Params != nil {
			fields = n.Type.Params.List
		}
	case *ast.FuncLit:
		if n.Type != nil && n.Type.Params != nil {
			fields = n.Type.Params.List
		}
	}
	// Prefer typed matches; fall back to the conventional (w, r) pair.
	type param struct {
		name string
		typ  ast.Expr
	}
	var params []param
	for _, f := range fields {
		for _, n := range f.Names {
			params = append(params, param{name: n.Name, typ: f.Type})
		}
		if len(f.Names) == 0 {
			params = append(params, param{typ: f.Type})
		}
	}
	for _, p := range params {
		if isGinContextParam(pkg, p.typ) && cName == "" {
			cName = p.name
		}
		if isWriterTypeExpr(p.typ) && wName == "" {
			wName = p.name
		}
		if isRequestTypeExpr(p.typ) && rName == "" {
			rName = p.name
		}
	}
	if wName == cName {
		wName = ""
	}
	if rName == cName {
		rName = ""
	}
	if wName == "" || rName == "" {
		// Skip receiver; pick first two remaining names that are not gin.Context
		// or a user HTTP context struct.
		names := make([]string, 0, len(params))
		for _, p := range params {
			if p.name != "" && p.name != "_" && p.name != cName && !isHTTPContextParam(pkg, p.typ) {
				names = append(names, p.name)
			}
		}
		if wName == "" && len(names) > 0 {
			wName = names[0]
		}
		if rName == "" && len(names) > 1 {
			rName = names[1]
		}
	}
	if wName == "" {
		wName = "w"
	}
	if rName == "" {
		rName = "r"
	}
	return wName, rName, cName
}

func isGinContextParam(pkg *packages.Package, typ ast.Expr) bool {
	if isGinContextTypeExpr(typ) {
		return true
	}
	if pkg != nil && pkg.TypesInfo != nil && typ != nil {
		if tv, ok := pkg.TypesInfo.Types[typ]; ok && isGinContextType(tv.Type) {
			return true
		}
	}
	return false
}

func isWriterTypeExpr(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "ResponseWriter"
	case *ast.Ident:
		return t.Name == "ResponseWriter"
	}
	return false
}

func isRequestTypeExpr(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return isRequestTypeExpr(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name == "Request"
	case *ast.Ident:
		return t.Name == "Request"
	}
	return false
}

type inspector struct {
	p       *Program
	pkg     *packages.Package
	file    *ast.File
	schemas map[string]*Schema
	visited *visitSet
	wName   string
	rName   string
	cName   string
	depth   int
	// branchDepth is the number of enclosing if/else, switch, select,
	// type-switch, or loop bodies. A query parameter is marked required
	// only at depth 0, so a missing check nested in another branch stays
	// optional.
	branchDepth int
	// queryReqCond is the number of enclosing short-circuit or later
	// switch-case expressions that may or may not run. It suppresses
	// inferred query requiredness without changing other extraction.
	queryReqCond int
	// queryReqLive is true until a path returns without a client error.
	// Later empty checks on that continuation stay optional. Consecutive
	// 4xx missing-query rejects leave this true.
	queryReqLive bool
	// deferDepth is the number of enclosing defer statements being walked.
	// Deferred checks are not live request-path rejects.
	deferDepth int
	// queryHasGoto is true when this function contains goto, which can
	// skip a missing-value check. Inference is suppressed for the whole
	// function.
	queryHasGoto bool
	// queryValuesDirty is true after a stored query container is mutated
	// (Set/Add/Del or index write), including through aliases.
	queryValuesDirty bool
	// nonClientReturns counts returns whose status is not a 4xx. Used to
	// tell whether a missing-value arm had a successful exit.
	nonClientReturns int

	// filterMethod, when set, restricts walking to r.Method branches
	// reachable for that HTTP method. It is the registered method and
	// stays fixed even if the handler mutates r.Method.
	filterMethod string
	unreachable  bool
	// methodKnown/knownMethod are the current value of r.Method during
	// inspection. methodInvalid means r.Method was written to an
	// unresolvable value, so later comparisons must not prune.
	methodKnown   bool
	knownMethod   string
	methodInvalid bool
	// delegated is true when this function called next.ServeHTTP, next(w, r),
	// or c.Next(). methodAtDelegation is the live method at those calls.
	delegated          bool
	methodAtDelegation methodKnow
	hadAdoptedMethod   bool
	adoptedMethod      methodKnow
	// skipAdoptReturns is set when inspecting a callee: constructing a
	// handler must not merge the returned closure's auth as if it ran.
	skipAdoptReturns bool
	// methodSnapshots stores the method value captured by each alias
	// (method := r.Method) separately from the live r.Method field.
	methodSnapshots map[types.Object]methodKnow
	unknownStatus   bool

	// breakTargets is the innermost-last stack of for/range/switch/
	// type-switch/select statements that an unlabeled break would exit.
	// pendingLabels are labels from enclosing LabeledStmt nodes, consumed
	// when the labeled statement is a break target.
	breakTargets  []breakTarget
	pendingLabels []string

	headers []Header
	params  []Param
	reqBody *Body
	auth    authObs
	// onPathHeaders / onPathAuthGate are request-path security provenance
	// copied onto handlerInfo at the end of inspection.
	onPathHeaders  []string
	onPathAuthGate bool
	// nextHandlers are objects that identify the downstream middleware
	// handler (the next parameter and aliases such as n := next.ServeHTTP).
	nextHandlers map[types.Object]bool
	responses    []Response
	// loopRespTouch stacks per-loop sets of response indexes that
	// recordResponse recorded or merged into while walking the body, so
	// backedge header updates can find a status that merged into an
	// earlier index.
	loopRespTouch []map[int]bool
	methods       []string
	sawWrite      bool
	// sawBody is true when the current control-flow path already wrote a
	// response body. A later write on this path continues that body;
	// a path that has not written one is an exclusive branch.
	sawBody bool
	// retBodySet/retBody join sawBody over paths that return to the caller.
	// Returning if/switch/loop arms leave sawBody at the continuation value
	// so later statements in this function stay exclusive; the caller uses
	// retBody so a sequential write after the helper continues.
	retBodySet bool
	retBody    bool
	// activeStatus is the WriteHeader code on the current control-flow path.
	// 0 means no status has been committed (implicit 200 on the next body write).
	activeStatus int
	// statusChoices holds the committed final statuses when branches that
	// continue here committed different codes (activeStatus is then 0).
	statusChoices []int
	subst         *typeSubst
	// mustWrite is true when every continuing path so far has written a status.
	mustWrite bool

	encoderVars        map[string]string
	encoderBufVars     map[types.Object]bool
	encoderBufObjs     map[types.Object][]types.Object
	fieldBufObjs       map[bufferFieldKey]types.Object
	bufferEncodeBodies map[types.Object][]*bufferEncode
	marshalVars        map[string]*Body
	valueVars          map[string]ast.Expr
	muxVars            map[types.Object]bool
	ginCtxVars         map[types.Object]bool
	queryVars          map[types.Object]bool
	urlVars            map[types.Object]bool
	reqVars            map[types.Object]bool
	methodVars         map[types.Object]bool
	pathVars           map[types.Object]bool
	queryVisited       map[string]bool
	queryDepth         int
	// stringLists tracks local/package slice or array variables holding
	// string literals/constants. A present nil value means invalidated.
	stringLists map[types.Object][]string
	// rangeLists binds a range value variable to a string list for the loop.
	rangeLists map[types.Object][]string
	// stringListStores links slice variables that share backing storage.
	stringListStores  stringListStores
	ctorDepth         int
	queryStringArgs   map[types.Object]string
	queryValueVars    map[types.Object]queryValueBind
	bindHeaderStrings bool

	bodyReaderVars map[types.Object]bool
	bodyBytesVars  map[types.Object]bool
	// writerWrapVars maps locals constructed around the live ResponseWriter
	// to the field names that store that writer. readerWrapVars is the same
	// for request-body readers.
	writerWrapVars map[types.Object][]string
	readerWrapVars map[types.Object][]string
	// writerWrapFields / readerWrapFields are seeded when inspecting a
	// method on such a wrapper so x.w / x.r are treated as the live I/O.
	writerWrapFields map[string]bool
	readerWrapFields map[string]bool
	// bodyDirectVars are request-body bytes/readers that still represent the
	// original document (ReadAll, lossless conversions). Derived values such
	// as fmt.Sprintf wrappers are tracked in bodyBytesVars only.
	bodyDirectVars map[types.Object]bool
	// bodyInputDirect is true when a body-helper parameter is the original
	// request document, so the helper's return type may describe the body.
	bodyInputDirect    bool
	paramTypes         map[types.Object]types.Type
	bodyInProgress     map[string]bool
	bodyHelperCache    map[string]bodyHelperResult
	bodyDepth          int
	helperReturnKinds  map[token.Pos][]bodyKind
	helperReturnDirect map[token.Pos][]bool
	// bodyHelperFn is the function a body-helper child is inspecting, used to
	// resolve named results of bare returns. bodyReturnKinds records the body
	// kind of each result at each ReturnStmt. bodyReturnDirect is true when
	// that result is still the original request document.
	bodyHelperFn     ast.Node
	bodyReturnKinds  []bodyKind
	bodyReturnDirect []bool

	bodyJSONValid  bool
	bodyJSONParser bool
	bodyRawReader  bool
	bodyRawParser  bool
	bodyDecoded    bool
	// bodyDecodeDirect is true when a JSON/XML Unmarshal or Decode in this
	// helper used the original request document rather than wrapped bytes.
	bodyDecodeDirect bool
	// bodyDecodeTargets are the types decoded from those original bytes.
	bodyDecodeTargets []types.Type
	// argTypes/argInts/argStrs/argBindKinds map callee parameters to
	// concrete values from the call site, so helpers like
	// bind(ctx, &req) and successOrAbort(ctx, 404, err) resolve the
	// caller's type and constants inside the followed function.
	argTypes     map[types.Object]types.Type
	argPayloads  map[types.Object][]types.Type
	argInts      map[types.Object]int
	argStrs      map[types.Object]string
	argBindKinds map[types.Object]string
	// argIntChoices holds every integer a bound parameter may have after a
	// branch join. intValue is unresolved when this is set; status recording
	// emits every choice.
	argIntChoices map[types.Object][]int
	// intUnknown is true when a bound integer may also take a value that
	// was not resolved statically (for example a = b after joining a path
	// where b is unknown). Status recording keeps known codes and sets
	// unknownStatus.
	intUnknown map[types.Object]bool

	// pendingZeroOK is true when a wrapper skipped WriteHeader for a 0
	// status and that path has not yet committed a response. Flushed as
	// implicit 200 at the end of the function if it stays unwritten.
	pendingZeroOK bool
	// open is true when the current path has not definitely written or aborted.
	open bool
	// returned is true when the current path has returned.
	returned             bool
	discardedResultCalls map[*ast.CallExpr]bool
	// discardedErrorCalls are calls whose error result is assigned to `_`
	// while other results are kept (`opts, _ := parse(b)`). Distinct from
	// discardedResultCalls, which also suppresses handler-return adoption.
	discardedErrorCalls map[*ast.CallExpr]bool
	// fallOpen is true when some path completed without writing (Gin 200).
	fallOpen bool
	// wroteDefinite is true when some path executed a definite write/abort.
	wroteDefinite bool
	// ginRelated is true for gin.Context handlers and functions that write
	// via Gin, so implicit-200 tracking does not change other engines.
	ginRelated bool
	// ginBindShadow400 is true when a Gin Bind/MustBind* error was discarded
	// so the handler continues. Gin has already committed 400; later writes
	// describe that error-path body as well as the successful continuation.
	ginBindShadow400 bool

	// statusBinds maps helper parameter objects to call-site integer constants.
	// Mutated in place so Program.intValue (via the bind stack) stays in sync.
	statusBinds map[types.Object]int

	// handlerArgs maps captured handler-like parameters to call-site
	// expressions so fn(w, r) inside a factory closure inspects create.
	handlerArgs map[types.Object]handlerArgBind

	// retCodes / retUnknown / retHas collect integer statuses returned by
	// this handler-like function. Wrappers that write those values bind them
	// onto the assignment LHS.
	retCodes   []int
	retUnknown bool
	retHas     bool

	// lastCall is the CallExpr inspectCallee just walked. lastCallInts are
	// handler-like statuses it returned; lastCallUnknown is set when some
	// return path was unresolved.
	lastCall        *ast.CallExpr
	lastCallInts    []int
	lastCallUnknown bool
	// lastCallPayloads are concrete types returned by a bound payload
	// callback (wrap(get) → h(r) yields Widget). Empty when the return
	// could not be resolved; encoding then keeps the declared any type.
	lastCallPayloads []types.Type
	// lastCallErrNil is true when the last handler-like call never returns a
	// non-nil error. Wrappers that write a constant status on err != nil
	// must not invent that status for this call.
	lastCallErrNil bool
	// errAlwaysNil marks error objects assigned from a handler that never
	// returns a non-nil error.
	errAlwaysNil map[types.Object]bool
}

// bufferEncode is a JSON/XML payload encoded into a client buffer. It is not
// a response body until that buffer is written to the ResponseWriter.
// statuses is the committed WriteHeader code(s) on the encode path; empty
// means the payload belongs to the status in effect when the buffer is written.
// uncommitted is true when the encode path had no committed status, so emission
// must not attach the payload to a 2xx recorded on a sibling arm.
type bufferEncode struct {
	ct          string
	argType     types.Type
	example     any
	statuses    []int
	uncommitted bool
}

// bufferFieldKey identifies a field-backed buffer such as h.buf without
// treating h1.buf and h2.buf as the same object.
type bufferFieldKey struct {
	root types.Object
	path string
}

func (in *inspector) definiteWrite() {
	in.open = false
	in.wroteDefinite = true
	in.ginRelated = true
}

func (in *inspector) noteReturnBody() {
	if !in.retBodySet {
		in.retBody = in.sawBody
		in.retBodySet = true
		return
	}
	in.retBody = in.retBody && in.sawBody
}

func (in *inspector) ginHTTPWrite() {
	if in.ginRelated {
		in.open = false
		in.wroteDefinite = true
	}
}

func (in *inspector) finishOpen() {
	if !in.ginRelated {
		return
	}
	if in.open && !in.returned {
		in.fallOpen = true
	}
}

// argBindings is the call-site mapping passed into a followed callee.
type argBindings struct {
	types      map[types.Object]types.Type
	ints       map[types.Object]int
	strs       map[types.Object]string
	bindKinds  map[types.Object]string
	intUnknown map[types.Object]bool
	// statusBinds is the integer-parameter map pushed on Program.statusBindStack
	// while the callee is inspected. Directly invoked closures share the
	statusBinds map[types.Object]int
	// Captured string-list state for closures created inside a range loop.
	rangeLists  map[types.Object][]string
	stringLists map[types.Object][]string
	listAliases stringListStores
	copyLists   bool
	// Captured request/query/URL tracking so a closure can recognise reads
	// through variables declared in the enclosing function.
	queryVars    map[types.Object]bool
	urlVars      map[types.Object]bool
	reqVars      map[types.Object]bool
	ginCtxVars   map[types.Object]bool
	nextHandlers map[types.Object]bool
	// queryValuesDirty is inherited by captured closures and query children.
	queryValuesDirty bool
}

func (in *inspector) markDiscardedCall(expr ast.Expr) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return
	}
	if in.discardedResultCalls == nil {
		in.discardedResultCalls = map[*ast.CallExpr]bool{}
	}
	in.discardedResultCalls[call] = true
}

func (in *inspector) markDiscardedErrorCall(call *ast.CallExpr) {
	if call == nil {
		return
	}
	if in.discardedErrorCalls == nil {
		in.discardedErrorCalls = map[*ast.CallExpr]bool{}
	}
	in.discardedErrorCalls[call] = true
}

// markDiscardedErrorAssign records calls whose error result is assigned to `_`
// while other results are kept, such as opts, _ := OptionsFromJSON(b).
func (in *inspector) markDiscardedErrorAssign(s *ast.AssignStmt) {
	if s == nil || len(s.Rhs) != 1 {
		return
	}
	call, ok := unparen(s.Rhs[0]).(*ast.CallExpr)
	if !ok {
		return
	}
	sig := signatureOf(in.p.typeOf(in.pkg, call.Fun))
	if sig == nil || sig.Results() == nil {
		return
	}
	results := sig.Results()
	if results.Len() != len(s.Lhs) {
		return
	}
	for i := 0; i < results.Len(); i++ {
		if !isErrorType(results.At(i).Type()) {
			continue
		}
		ident, ok := unparen(s.Lhs[i]).(*ast.Ident)
		if ok && ident.Name == "_" {
			in.markDiscardedErrorCall(call)
			return
		}
	}
}

func assignDiscardsResults(s *ast.AssignStmt) bool {
	if s == nil || len(s.Lhs) == 0 {
		return false
	}
	for _, lhs := range s.Lhs {
		ident, ok := unparen(lhs).(*ast.Ident)
		if !ok || ident.Name != "_" {
			return false
		}
	}
	return true
}

func (in *inspector) walkBlock(block *ast.BlockStmt) {
	if block == nil {
		return
	}
	in.walkStmtList(block.List)
}

func (in *inspector) walkStmtList(stmts []ast.Stmt) {
	for i, stmt := range stmts {
		if in.unreachable {
			return
		}
		in.walkStmt(stmt)
		if in.filterMethod == "" {
			if ifStmt, ok := stmt.(*ast.IfStmt); ok && ifStmt.Else == nil {
				in.inferMethodsFromIfFallthrough(ifStmt, stmts[i+1:])
			}
		}
	}
}

func (in *inspector) walkStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.ExprStmt:
		// A call whose result is discarded by an expression statement only
		// constructs any handler it returns; that handler does not run.
		in.markDiscardedCall(s.X)
		in.walkExpr(s.X)
	case *ast.AssignStmt:
		if assignDiscardsResults(s) {
			for _, rhs := range s.Rhs {
				in.markDiscardedCall(rhs)
			}
		}
		in.markDiscardedErrorAssign(s)
		for _, rhs := range s.Rhs {
			in.walkExpr(rhs)
		}
		in.recordAssign(s)
	case *ast.DeclStmt:
		in.walkDeclStmt(s)
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			in.walkExpr(r)
		}
		if !in.skipAdoptReturns {
			for _, r := range s.Results {
				in.adoptReturnedHandlerMethod(r)
			}
		}
		in.recordBodyReturn(s)
		in.noteReturnedStatuses(s)
		in.noteReturnBody()
		if in.ginRelated && in.open {
			in.fallOpen = true
		}
		in.returned = true
		in.open = false
		in.noteNonClientReturn()
		// Always mark the rest of this block unreachable, including when
		// filterMethod is empty. jsonResponse's error branch is
		// WriteHeader(400); return encodeError(...) with no else. If return
		// did not set unreachable, walkIfStmt would treat the then-branch as
		// falling through (bodyUnreach=false, sawWrite=true) and the success
		// w.Write(data) would never emit 200 (body attaches to 400, or 200 is
		// skipped). Nested switch/select/type-switch restore unreachable after
		// the construct, so statements after those still run.
		in.unreachable = true
	case *ast.IfStmt:
		in.walkIfStmt(s)
	case *ast.BlockStmt:
		in.walkBlock(s)
	case *ast.SwitchStmt:
		in.walkSwitchStmt(s)
	case *ast.SelectStmt:
		in.walkSelectStmt(s)
	case *ast.TypeSwitchStmt:
		in.walkTypeSwitchStmt(s)
	case *ast.RangeStmt:
		in.walkRangeStmt(s)
	case *ast.ForStmt:
		in.walkForStmt(s)
	case *ast.GoStmt:
		in.walkExpr(s.Call)
	case *ast.DeferStmt:
		in.deferDepth++
		in.walkExpr(s.Call)
		in.deferDepth--
	case *ast.IncDecStmt:
		in.invalidateStatusExpr(s.X)
		in.invalidateArgIntExpr(s.X)
		in.invalidateQueryStringArg(s.X)
		in.invalidateQueryValueVar(s.X)
	case *ast.SendStmt:
		in.walkSendStmt(s)
	case *ast.LabeledStmt:
		in.walkLabeledStmt(s)
	case *ast.BranchStmt:
		in.walkBranchStmt(s)
	}
}

type breakTargetKind int

const (
	breakKindLoop breakTargetKind = iota
	breakKindSwitch
	breakKindSelect
)

type breakTarget struct {
	kind   breakTargetKind
	labels []string
	exited bool
	// breakState joins the committed-status state over reachable breaks
	// exiting this target; breakSaw is whether any of them had written.
	breakSet   bool
	breakState statusState
	breakSaw   bool
	breakBody  bool
	breakHdr   []Header
	// continueSet/Hdr join header state at reachable continues so a later
	// iteration or loop exit still sees headers from `continue` paths.
	continueSet bool
	continueHdr []Header
	// Wrapper associations at reachable continues so wr = New(w); continue
	// still documents a later wr.Send() after the loop (and on the backedge).
	continueWriterWrap       map[types.Object][]string
	continueReaderWrap       map[types.Object][]string
	continueWriterWrapFields map[string]bool
	continueReaderWrapFields map[string]bool
	// breakEncVars/Objs join encoder destinations at reachable breaks so a
	// later Encode after the loop still sees a writer dest from `break`.
	breakEncSet  bool
	breakEncVars map[types.Object]bool
	breakEncObjs map[types.Object][]types.Object
	// Wrapper associations at reachable breaks so wr = New(w); break
	// still documents a later wr.Send() after the loop.
	breakWriterWrap       map[types.Object][]string
	breakReaderWrap       map[types.Object][]string
	breakWriterWrapFields map[string]bool
	breakReaderWrapFields map[string]bool
}

func (in *inspector) walkLabeledStmt(s *ast.LabeledStmt) {
	if s == nil {
		return
	}
	prev := len(in.pendingLabels)
	if s.Label != nil {
		in.pendingLabels = append(in.pendingLabels, s.Label.Name)
	}
	in.walkStmt(s.Stmt)
	if len(in.pendingLabels) > prev {
		in.pendingLabels = in.pendingLabels[:prev]
	}
}

func (in *inspector) walkBranchStmt(s *ast.BranchStmt) {
	if s == nil {
		return
	}
	label := ""
	if s.Label != nil {
		label = s.Label.Name
	}
	if s.Tok == token.BREAK {
		in.noteBreak(label)
		return
	}
	if s.Tok == token.CONTINUE {
		in.noteContinue(label)
	}
}

func (in *inspector) pushBreakTarget(kind breakTargetKind) {
	in.breakTargets = append(in.breakTargets, breakTarget{
		kind:   kind,
		labels: in.pendingLabels,
	})
	in.pendingLabels = nil
}

func (in *inspector) popBreakTarget() breakTarget {
	n := len(in.breakTargets)
	if n == 0 {
		return breakTarget{}
	}
	t := in.breakTargets[n-1]
	in.breakTargets = in.breakTargets[:n-1]
	return t
}

// noteBreak records a reachable break. An unlabeled break exits the
// innermost for/range/switch/type-switch/select. A labeled break exits
// the target carrying that label.
func (in *inspector) noteBreak(label string) {
	if in.unreachable {
		return
	}
	n := len(in.breakTargets)
	if n == 0 {
		return
	}
	if label == "" {
		if in.breakTargets[n-1].isBreakable() {
			in.breakTargets[n-1].exited = true
			in.recordBreakState(n - 1)
		}
		return
	}
	for i := n - 1; i >= 0; i-- {
		if !in.breakTargets[i].isBreakable() {
			continue
		}
		for _, l := range in.breakTargets[i].labels {
			if l == label {
				in.breakTargets[i].exited = true
				in.recordBreakState(i)
				return
			}
		}
	}
}

func (in *inspector) noteContinue(label string) {
	if in.unreachable {
		return
	}
	n := len(in.breakTargets)
	if n == 0 {
		return
	}
	if label == "" {
		for i := n - 1; i >= 0; i-- {
			if in.breakTargets[i].kind == breakKindLoop {
				in.recordContinueState(i)
				return
			}
		}
		return
	}
	for i := n - 1; i >= 0; i-- {
		if in.breakTargets[i].kind != breakKindLoop {
			continue
		}
		for _, l := range in.breakTargets[i].labels {
			if l == label {
				in.recordContinueState(i)
				return
			}
		}
	}
}

func (in *inspector) recordBreakState(i int) {
	t := &in.breakTargets[i]
	st := in.statusState()
	hdr := in.snapshotHeaders()
	if !t.breakSet {
		t.breakSet = true
		t.breakState = st
		t.breakSaw = in.sawWrite
		t.breakBody = in.sawBody
		t.breakHdr = hdr
	} else {
		t.breakState = joinStatusStates(t.breakState, st)
		t.breakSaw = t.breakSaw || in.sawWrite
		t.breakBody = t.breakBody && in.sawBody
		t.breakHdr = joinHeaders(t.breakHdr, hdr)
	}
	vars := cloneObjBoolMap(in.encoderBufVars)
	objs := cloneObjObjSliceMap(in.encoderBufObjs)
	wWrap := cloneObjStrSliceMap(in.writerWrapVars)
	rWrap := cloneObjStrSliceMap(in.readerWrapVars)
	wFields := cloneStrBoolMap(in.writerWrapFields)
	rFields := cloneStrBoolMap(in.readerWrapFields)
	if !t.breakEncSet {
		t.breakEncSet = true
		t.breakEncVars = vars
		t.breakEncObjs = objs
		t.breakWriterWrap = wWrap
		t.breakReaderWrap = rWrap
		t.breakWriterWrapFields = wFields
		t.breakReaderWrapFields = rFields
		return
	}
	t.breakEncVars = joinEncoderBufVars(t.breakEncVars, vars)
	t.breakEncObjs = joinEncoderBufObjMap(t.breakEncObjs, objs)
	t.breakWriterWrap = unionObjStrSliceMap(t.breakWriterWrap, wWrap)
	t.breakReaderWrap = unionObjStrSliceMap(t.breakReaderWrap, rWrap)
	t.breakWriterWrapFields = unionStrBoolMap(t.breakWriterWrapFields, wFields)
	t.breakReaderWrapFields = unionStrBoolMap(t.breakReaderWrapFields, rFields)
}

func (in *inspector) recordContinueState(i int) {
	t := &in.breakTargets[i]
	hdr := in.snapshotHeaders()
	wWrap := cloneObjStrSliceMap(in.writerWrapVars)
	rWrap := cloneObjStrSliceMap(in.readerWrapVars)
	wFields := cloneStrBoolMap(in.writerWrapFields)
	rFields := cloneStrBoolMap(in.readerWrapFields)
	if !t.continueSet {
		t.continueSet = true
		t.continueHdr = hdr
		t.continueWriterWrap = wWrap
		t.continueReaderWrap = rWrap
		t.continueWriterWrapFields = wFields
		t.continueReaderWrapFields = rFields
		return
	}
	t.continueHdr = joinHeaders(t.continueHdr, hdr)
	t.continueWriterWrap = unionObjStrSliceMap(t.continueWriterWrap, wWrap)
	t.continueReaderWrap = unionObjStrSliceMap(t.continueReaderWrap, rWrap)
	t.continueWriterWrapFields = unionStrBoolMap(t.continueWriterWrapFields, wFields)
	t.continueReaderWrapFields = unionStrBoolMap(t.continueReaderWrapFields, rFields)
}

func (t breakTarget) isBreakable() bool {
	switch t.kind {
	case breakKindLoop, breakKindSwitch, breakKindSelect:
		return true
	default:
		return false
	}
}

func (in *inspector) walkDeclStmt(s *ast.DeclStmt) {
	if s == nil {
		return
	}
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for _, v := range vs.Values {
			in.walkExpr(v)
		}
		in.recordQueryValueSpec(vs)
		in.recordStringListValueSpec(vs)
		in.recordBodyValueSpec(vs)
		in.recordWrapValueSpec(vs)
	}
}

func (in *inspector) walkIfStmt(s *ast.IfStmt) {
	if s == nil {
		return
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	errReach := in.errorCondReachable(s.Cond)
	if errReach == triTrue {
		in.walkCondEffects(s.Cond)
		in.walkBlock(s.Body)
		return
	}
	if errReach == triFalse {
		in.walkCondEffects(s.Cond)
		if s.Else != nil {
			in.walkStmt(s.Else)
		}
		return
	}
	if in.filterMethod != "" {
		m := in.condReachable(s.Cond)
		if m == triTrue {
			in.walkCondEffects(s.Cond)
			in.walkBlock(s.Body)
			return
		}
		if m == triFalse {
			in.walkCondEffects(s.Cond)
			if s.Else != nil {
				in.walkStmt(s.Else)
			}
			return
		}
	}
	thenSkip, elseSkip, thenArgs, elseArgs, narrowed := in.intCondNarrow(s.Cond)
	if narrowed && thenSkip && !elseSkip {
		in.walkCondEffects(s.Cond)
		in.restoreArgs(elseArgs)
		if s.Else != nil {
			in.walkStmt(s.Else)
		}
		return
	}
	if narrowed && elseSkip && !thenSkip {
		in.walkCondEffects(s.Cond)
		in.restoreArgs(thenArgs)
		in.walkBlock(s.Body)
		return
	}
	in.walkCondEffects(s.Cond)
	reqName, missingWhenTrue, formMiss, isQueryMiss := in.queryMissingCheck(s.Cond)
	liveBefore := in.queryReqLive
	nonClientBefore := in.nonClientReturns
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	if narrowed {
		in.restoreArgs(thenArgs)
	}
	unreachBefore := in.unreachable
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	pendingBefore := in.pendingZeroOK
	hdrBefore := in.snapshotHeaders()
	in.branchDepth++
	in.walkBlock(s.Body)
	in.branchDepth--
	body := in.snapshotTrack()
	bodyMethod := in.snapshotMethodKnow()
	bodyArgs := in.snapshotArgs()
	bodyUnreach := in.unreachable
	bodySaw := in.sawWrite
	bodyWrote := in.sawBody
	bodyStatus := in.activeStatus
	bodyChoices := in.statusChoices
	bodyMust := in.mustWrite
	bodyOpen := in.open
	bodyRet := in.returned
	bodyPending := in.pendingZeroOK
	hdrBody := in.snapshotHeaders()
	thenNonClient := in.nonClientReturns > nonClientBefore
	in.unreachable = unreachBefore
	in.sawWrite = sawBefore
	in.sawBody = bodyBefore
	in.activeStatus = statusBefore
	in.statusChoices = choicesBefore
	in.mustWrite = mustBefore
	in.open = openBefore
	in.returned = retBefore
	in.pendingZeroOK = pendingBefore
	in.restoreHeaders(hdrBefore)
	in.restoreTrack(snap)
	in.restoreMethodKnow(methodBefore)
	if narrowed {
		in.restoreArgs(elseArgs)
	} else {
		in.restoreArgs(argBefore)
	}
	if s.Else != nil {
		in.branchDepth++
		in.walkStmt(s.Else)
		in.branchDepth--
	}
	elseUnreach := in.unreachable
	elseSaw := in.sawWrite
	elseBody := in.sawBody
	elseStatus := in.activeStatus
	elseChoices := in.statusChoices
	elseMust := in.mustWrite
	elseOpen := in.open
	elseRet := in.returned
	elsePending := in.pendingZeroOK
	hdrElse := in.snapshotHeaders()
	elseArgs = in.snapshotArgs()
	elseTrack := in.snapshotTrack()
	directMiss := isQueryMiss && missingWhenTrue && in.simpleQueryRejectBody(s.Body)
	in.noteRequiredQueryReject(reqName, missingWhenTrue, directMiss, liveBefore, formMiss, queryRejectArm{
		unreach:   bodyUnreach,
		saw:       bodySaw,
		status:    bodyStatus,
		choices:   bodyChoices,
		nonClient: thenNonClient,
	}, sawBefore, statusBefore, choicesBefore)
	joined := joinTrack(body, elseTrack)
	arms := []bufferEncodeArm{trackEncodeArm(body, !bodyUnreach)}
	if s.Else != nil {
		arms = append(arms, trackEncodeArm(elseTrack, !elseUnreach))
	} else {
		arms = append(arms, trackEncodeArm(snap, true))
	}
	applyContinuing(&joined, snap, arms...)
	in.restoreTrack(joined)
	in.restoreMethodKnow(joinMethodKnow(bodyMethod, in.snapshotMethodKnow()))
	if s.Else == nil {
		if bodyUnreach {
			// Then returned; later statements are the implicit else path.
			in.sawWrite = sawBefore
			in.sawBody = bodyBefore
			in.activeStatus = statusBefore
			in.statusChoices = choicesBefore
			in.mustWrite = mustBefore
		} else {
			in.sawWrite = bodySaw
			// Then and the implicit else are both continuing. A body on only
			// one side stays unwritten so a later write is exclusive there.
			in.sawBody = bodyWrote && bodyBefore
			// Continuation joins "then wrote a status" with "then not taken".
			// Keep a definite active status only when both sides agree.
			in.setStatusState(joinStatusStates(
				statusState{status: bodyStatus, choices: bodyChoices},
				statusState{status: statusBefore, choices: choicesBefore},
			))
			in.mustWrite = bodyMust && mustBefore
		}
		in.open = (bodyOpen && !bodyRet) || openBefore
		in.returned = retBefore
		if bodyUnreach {
			in.pendingZeroOK = pendingBefore
		} else {
			in.pendingZeroOK = bodyPending || pendingBefore
		}
		joinWith := argBefore
		if narrowed {
			joinWith = elseArgs
		}
		if bodyUnreach {
			in.restoreArgs(joinWith)
		} else {
			in.restoreArgs(joinArgs(bodyArgs, joinWith))
		}
		in.restoreHeaders(joinBranchHeaders(bodyUnreach, false, false, hdrBefore, hdrBody, nil))
	} else {
		in.sawWrite = (bodySaw && !bodyUnreach) || elseSaw
		thenCont := !bodyUnreach
		elseCont := !elseUnreach
		if thenCont && elseCont {
			in.sawBody = bodyWrote && elseBody
		} else if thenCont {
			in.sawBody = bodyWrote
		} else if elseCont {
			in.sawBody = elseBody
		} else {
			in.sawBody = bodyBefore
		}
		switch {
		case bodyUnreach:
			in.setStatusState(statusState{status: elseStatus, choices: elseChoices})
		case elseUnreach:
			in.setStatusState(statusState{status: bodyStatus, choices: bodyChoices})
		default:
			// Differing committed codes (400 vs 409) are kept as choices so a
			// later body write attaches to each instead of inventing a 200.
			in.setStatusState(joinStatusStates(
				statusState{status: bodyStatus, choices: bodyChoices},
				statusState{status: elseStatus, choices: elseChoices},
			))
		}
		in.restoreHeaders(joinBranchHeaders(bodyUnreach, elseUnreach, true, hdrBefore, hdrBody, hdrElse))
		switch {
		case thenCont && elseCont:
			in.mustWrite = bodyMust && elseMust
		case thenCont:
			in.mustWrite = bodyMust
		case elseCont:
			in.mustWrite = elseMust
		default:
			in.mustWrite = bodyMust && elseMust
		}
		in.open = (bodyOpen && !bodyRet) || (elseOpen && !elseRet)
		in.returned = bodyRet && elseRet
		if thenCont && elseCont {
			in.pendingZeroOK = bodyPending || elsePending
		} else if thenCont {
			in.pendingZeroOK = bodyPending
		} else if elseCont {
			in.pendingZeroOK = elsePending
		} else {
			in.pendingZeroOK = pendingBefore
		}
		if bodyUnreach && !elseUnreach {
			in.restoreArgs(elseArgs)
		} else if elseUnreach && !bodyUnreach {
			in.restoreArgs(bodyArgs)
		} else {
			in.restoreArgs(joinArgs(bodyArgs, elseArgs))
		}
	}
	if in.condSkipsZeroWrite(s.Cond) {
		zeroWrote := sawBefore
		if s.Else != nil {
			zeroWrote = elseSaw
		}
		if !zeroWrote {
			in.pendingZeroOK = true
		}
	}
	if in.filterMethod != "" {
		in.unreachable = unreachBefore || (bodyUnreach && elseUnreach)
	} else {
		in.unreachable = unreachBefore
		in.inferMethodsFromIfElse(s)
	}
}

func (in *inspector) walkSwitchStmt(s *ast.SwitchStmt) {
	if s == nil {
		return
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	in.walkExpr(s.Tag)
	in.pushBreakTarget(breakKindSwitch)
	defer func() { in.popBreakTarget() }()
	methodSwitch := in.isMethodSwitch(s)
	if in.filterMethod != "" && methodSwitch {
		if _, ok := in.switchTagMethod(s); ok {
			in.walkMethodSwitchFiltered(s)
			return
		}
		// Tag method is unknown (alias snapshot invalid, or r.Method was
		// written to an unresolvable value): join every case, including default.
	}
	if in.filterMethod != "" && s.Tag == nil {
		in.walkTaglessSwitchFiltered(s)
		return
	}
	var defaultBody []ast.Stmt
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	unreachBefore := in.unreachable
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	acc := emptyTrack()
	accValid := false
	methodAcc := methodBefore
	argAcc := argBefore
	openAcc := false
	retAcc := true
	flowValid := false
	allUnreach := true
	hasCase := false
	hasDefault := false
	join := statusJoin{sawBefore: sawBefore, bodyBefore: bodyBefore, statusBefore: statusBefore, choicesBefore: choicesBefore, hdrBefore: hdrBefore, hasDefault: false}
	mustAcc := true
	var bufArms []bufferEncodeArm
	fellThrough := false
	var fallHdr []Header
	if s.Body != nil {
		caseIdx := 0
		for _, stmt := range s.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				defaultBody = cc.Body
				hasDefault = true
				join.hasDefault = true
			}
			in.restoreTrack(snap)
			in.restoreMethodKnow(methodBefore)
			in.restoreArgs(argBefore)
			in.unreachable = unreachBefore
			in.sawWrite = sawBefore
			in.sawBody = bodyBefore
			in.activeStatus = statusBefore
			in.statusChoices = choicesBefore
			in.mustWrite = mustBefore
			in.open = openBefore
			in.returned = retBefore
			if fellThrough {
				in.restoreHeaders(fallHdr)
			} else {
				in.restoreHeaders(hdrBefore)
			}
			for _, e := range cc.List {
				if methodSwitch {
					if m, ok := in.p.methodValue(in.pkg, e); ok && isHTTPMethod(m) {
						in.methods = append(in.methods, m)
					}
				} else if _, _, ok := in.methodEquality(e); ok {
					methodSwitch = true
				}
				if caseIdx > 0 {
					in.queryReqCond++
				}
				in.walkExpr(e)
				if caseIdx > 0 {
					in.queryReqCond--
				}
			}
			caseIdx++
			in.branchDepth++
			for _, b := range cc.Body {
				in.walkStmt(b)
			}
			in.branchDepth--
			fellThrough = caseEndsWithFallthrough(cc.Body)
			if fellThrough {
				// Headers pass to the next case, not directly out of the switch.
				// Preserve the existing status join for later body writes.
				fallHdr = in.snapshotHeaders()
				join.record(in.unreachable, in.sawWrite, in.sawBody, in.statusState(), nil)
			} else {
				join.record(in.unreachable, in.sawWrite, in.sawBody, in.statusState(), in.headers)
			}
			caseTrack := in.snapshotTrack()
			bufArms = append(bufArms, trackEncodeArm(caseTrack, !in.unreachable))
			if accValid {
				acc = joinTrack(acc, caseTrack)
				methodAcc = joinMethodKnow(methodAcc, in.snapshotMethodKnow())
				argAcc = joinArgs(argAcc, in.snapshotArgs())
			} else {
				acc = caseTrack
				methodAcc = in.snapshotMethodKnow()
				argAcc = in.snapshotArgs()
				accValid = true
			}
			if flowValid {
				openAcc = openAcc || (in.open && !in.returned)
				retAcc = retAcc && in.returned
			} else {
				openAcc = in.open && !in.returned
				retAcc = in.returned
				flowValid = true
			}
			allUnreach = allUnreach && in.unreachable
			mustAcc = mustAcc && in.mustWrite
			hasCase = true
		}
	}
	if !hasDefault {
		if accValid {
			acc = joinTrack(acc, snap)
			methodAcc = joinMethodKnow(methodAcc, methodBefore)
			argAcc = joinArgs(argAcc, argBefore)
		} else {
			acc = snap
			methodAcc = methodBefore
			argAcc = argBefore
		}
		bufArms = append(bufArms, trackEncodeArm(snap, true))
		if flowValid {
			openAcc = openAcc || (openBefore && !retBefore)
			retAcc = retAcc && retBefore
		} else {
			openAcc = openBefore && !retBefore
			retAcc = retBefore
			flowValid = true
		}
		allUnreach = false
		mustAcc = mustAcc && mustBefore
	}
	if hasCase || hasDefault {
		applyContinuing(&acc, snap, bufArms...)
		in.restoreTrack(acc)
		in.restoreMethodKnow(methodAcc)
		in.restoreArgs(argAcc)
		in.mustWrite = mustAcc
	} else {
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.mustWrite = mustBefore
	}
	if flowValid {
		in.open = openAcc
		in.returned = retAcc
	} else {
		in.open = openBefore
		in.returned = retBefore
	}
	// A return inside a case does not make statements after the switch
	// unreachable (other cases / implicit default still run), except when
	// method-filtering an exhaustive switch whose every case returned.
	if in.filterMethod != "" && (hasCase || hasDefault) {
		if hasDefault {
			in.unreachable = unreachBefore || allUnreach
		} else {
			in.unreachable = unreachBefore
		}
	} else {
		in.unreachable = unreachBefore
	}
	join.recordBreak(in.innermostBreakTarget())
	join.apply(in)
	if in.filterMethod == "" && methodSwitch && defaultBody != nil && in.branchDocumentsDefaultGET(defaultBody) {
		in.methods = append(in.methods, http.MethodGet)
	}
}

// statusJoin combines WriteHeader state from switch/select cases for the
// statements that run after the construct (same idea as if-without-else).
type statusJoin struct {
	sawBefore     bool
	bodyBefore    bool
	statusBefore  int
	choicesBefore []int
	hdrBefore     []Header
	hasDefault    bool
	fallSet       bool
	fallSaw       bool
	fallBody      bool
	fall          statusState
	fallHdr       []Header
}

func (j *statusJoin) record(unreach, saw, body bool, st statusState, hdr []Header) {
	if unreach {
		return
	}
	if !j.fallSet {
		j.fallSaw = saw
		j.fallBody = body
		j.fall = st
		j.fallHdr = cloneHeaders(hdr)
		j.fallSet = true
		return
	}
	j.fallSaw = j.fallSaw || saw
	j.fallBody = j.fallBody && body
	j.fall = joinStatusStates(j.fall, st)
	j.fallHdr = joinHeaders(j.fallHdr, hdr)
}

// accContinuingBody ANDs body-write state from a path that continues after
// a branch. Returning paths are skipped so a later write stays exclusive
// on the unwritten alternative.
func accContinuingBody(acc *bool, set *bool, unreach, wrote bool) {
	if unreach {
		return
	}
	if !*set {
		*acc = wrote
		*set = true
		return
	}
	*acc = *acc && wrote
}

// recordBreak folds headers from a reachable break into the post-switch
// state. Status stays with recorded case paths so a break does not change
// WriteHeader merging.
func (j *statusJoin) recordBreak(t breakTarget) {
	if !t.breakSet {
		return
	}
	if !j.fallSet {
		j.fallHdr = cloneHeaders(t.breakHdr)
		j.fallSet = true
		j.fallSaw = j.sawBefore
		j.fallBody = t.breakBody
		j.fall = statusState{status: j.statusBefore, choices: j.choicesBefore}
		return
	}
	j.fallHdr = joinHeaders(j.fallHdr, t.breakHdr)
	j.fallBody = j.fallBody && t.breakBody
}

func (in *inspector) innermostBreakTarget() breakTarget {
	n := len(in.breakTargets)
	if n == 0 {
		return breakTarget{}
	}
	return in.breakTargets[n-1]
}

func (j statusJoin) apply(in *inspector) {
	before := statusState{status: j.statusBefore, choices: j.choicesBefore}
	if !j.hasDefault {
		if !j.fallSet {
			// Every case returned; continuation is the implicit default.
			in.sawWrite = j.sawBefore
			in.sawBody = j.bodyBefore
			in.setStatusState(before)
			in.restoreHeaders(j.hdrBefore)
			return
		}
		in.sawWrite = j.fallSaw || j.sawBefore
		in.sawBody = j.fallBody && j.bodyBefore
		in.setStatusState(joinStatusStates(j.fall, before))
		in.restoreHeaders(joinHeaders(j.fallHdr, j.hdrBefore))
		return
	}
	if !j.fallSet {
		in.sawWrite = j.sawBefore
		in.sawBody = j.bodyBefore
		in.setStatusState(before)
		in.restoreHeaders(j.hdrBefore)
		return
	}
	in.sawWrite = j.fallSaw
	in.sawBody = j.fallBody
	in.setStatusState(j.fall)
	in.restoreHeaders(j.fallHdr)
}

func (in *inspector) walkMethodSwitchFiltered(s *ast.SwitchStmt) {
	if s.Body == nil {
		return
	}
	method, ok := in.switchTagMethod(s)
	if !ok {
		return
	}
	var cases []*ast.CaseClause
	for _, stmt := range s.Body.List {
		if cc, ok := stmt.(*ast.CaseClause); ok {
			cases = append(cases, cc)
		}
	}
	matched := false
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	unreachBefore := in.unreachable
	mustBefore := in.mustWrite
	hdrBefore := in.snapshotHeaders()
	caseUnreach := false
	sawCase := false
	mustAcc := true
	for i, cc := range cases {
		if cc.List == nil {
			continue
		}
		if !in.caseMatchesMethod(cc, method) {
			continue
		}
		matched = true
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.unreachable = unreachBefore
		in.mustWrite = mustBefore
		in.restoreHeaders(hdrBefore)
		in.walkSwitchCasesFrom(cases, i)
		if !sawCase {
			caseUnreach = in.unreachable
			sawCase = true
		} else {
			caseUnreach = caseUnreach && in.unreachable
		}
		mustAcc = mustAcc && in.mustWrite
	}
	if !matched {
		for i, cc := range cases {
			if cc.List != nil {
				continue
			}
			in.restoreTrack(snap)
			in.restoreMethodKnow(methodBefore)
			in.unreachable = unreachBefore
			in.mustWrite = mustBefore
			in.restoreHeaders(hdrBefore)
			in.walkSwitchCasesFrom(cases, i)
			caseUnreach = in.unreachable
			sawCase = true
			mustAcc = mustAcc && in.mustWrite
			break
		}
	}
	if sawCase {
		in.unreachable = caseUnreach
		in.mustWrite = mustAcc
	} else {
		in.unreachable = unreachBefore
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.mustWrite = mustBefore
		in.restoreHeaders(hdrBefore)
	}
}

func (in *inspector) walkTaglessSwitchFiltered(s *ast.SwitchStmt) {
	if s.Body == nil {
		return
	}
	var cases []*ast.CaseClause
	for _, stmt := range s.Body.List {
		if cc, ok := stmt.(*ast.CaseClause); ok {
			cases = append(cases, cc)
		}
	}
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	unreachBefore := in.unreachable
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	acc := emptyTrack()
	accValid := false
	methodAcc := methodBefore
	argAcc := argBefore
	openAcc := false
	retAcc := true
	sawAcc := sawBefore
	bodyAcc := bodyBefore
	bodyAccSet := false
	flowValid := false
	hasCase := false
	matchedTrue := false
	hasDefault := false
	caseUnreach := false
	mustAcc := true
	hdrAcc := []Header(nil)
	hdrAccValid := false
	var bufArms []bufferEncodeArm
	for i, cc := range cases {
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.unreachable = unreachBefore
		in.sawWrite = sawBefore
		in.sawBody = bodyBefore
		in.activeStatus = statusBefore
		in.statusChoices = choicesBefore
		in.mustWrite = mustBefore
		in.open = openBefore
		in.returned = retBefore
		in.restoreHeaders(hdrBefore)
		if cc.List == nil {
			hasDefault = true
			continue
		}
		reach := triFalse
		for _, e := range cc.List {
			reach = triOr(reach, in.condReachable(e))
		}
		if reach == triFalse {
			continue
		}
		if reach == triTrue {
			matchedTrue = true
		}
		in.walkSwitchCasesFrom(cases, i)
		hdrAcc = accumulateContinuingHeaders(hdrAcc, &hdrAccValid, in.unreachable, in.headers)
		caseTrack := in.snapshotTrack()
		bufArms = append(bufArms, trackEncodeArm(caseTrack, !in.unreachable))
		if accValid {
			acc = joinTrack(acc, caseTrack)
			methodAcc = joinMethodKnow(methodAcc, in.snapshotMethodKnow())
			argAcc = joinArgs(argAcc, in.snapshotArgs())
		} else {
			acc = caseTrack
			methodAcc = in.snapshotMethodKnow()
			argAcc = in.snapshotArgs()
			accValid = true
		}
		if flowValid {
			openAcc = openAcc || (in.open && !in.returned)
			retAcc = retAcc && in.returned
			sawAcc = sawAcc || in.sawWrite
		} else {
			openAcc = in.open && !in.returned
			retAcc = in.returned
			sawAcc = in.sawWrite
			flowValid = true
		}
		accContinuingBody(&bodyAcc, &bodyAccSet, in.unreachable, in.sawBody)
		if !hasCase {
			caseUnreach = in.unreachable
		} else {
			caseUnreach = caseUnreach && in.unreachable
		}
		mustAcc = mustAcc && in.mustWrite
		hasCase = true
	}
	if !matchedTrue && hasDefault {
		for i, cc := range cases {
			if cc.List != nil {
				continue
			}
			in.restoreTrack(snap)
			in.restoreMethodKnow(methodBefore)
			in.restoreArgs(argBefore)
			in.unreachable = unreachBefore
			in.sawWrite = sawBefore
			in.sawBody = bodyBefore
			in.activeStatus = statusBefore
			in.statusChoices = choicesBefore
			in.mustWrite = mustBefore
			in.open = openBefore
			in.returned = retBefore
			in.restoreHeaders(hdrBefore)
			in.walkSwitchCasesFrom(cases, i)
			hdrAcc = accumulateContinuingHeaders(hdrAcc, &hdrAccValid, in.unreachable, in.headers)
			caseTrack := in.snapshotTrack()
			bufArms = append(bufArms, trackEncodeArm(caseTrack, !in.unreachable))
			if accValid {
				acc = joinTrack(acc, caseTrack)
				methodAcc = joinMethodKnow(methodAcc, in.snapshotMethodKnow())
				argAcc = joinArgs(argAcc, in.snapshotArgs())
			} else {
				acc = caseTrack
				methodAcc = in.snapshotMethodKnow()
				argAcc = in.snapshotArgs()
				accValid = true
			}
			if flowValid {
				openAcc = openAcc || (in.open && !in.returned)
				retAcc = retAcc && in.returned
				sawAcc = sawAcc || in.sawWrite
			} else {
				openAcc = in.open && !in.returned
				retAcc = in.returned
				sawAcc = in.sawWrite
				flowValid = true
			}
			accContinuingBody(&bodyAcc, &bodyAccSet, in.unreachable, in.sawBody)
			if !hasCase {
				caseUnreach = in.unreachable
			} else {
				caseUnreach = caseUnreach && in.unreachable
			}
			mustAcc = mustAcc && in.mustWrite
			hasCase = true
			break
		}
	}
	if !matchedTrue && !hasDefault {
		if accValid {
			acc = joinTrack(acc, snap)
			methodAcc = joinMethodKnow(methodAcc, methodBefore)
			argAcc = joinArgs(argAcc, argBefore)
		} else {
			acc = snap
			methodAcc = methodBefore
			argAcc = argBefore
		}
		bufArms = append(bufArms, trackEncodeArm(snap, true))
		if flowValid {
			openAcc = openAcc || (openBefore && !retBefore)
			retAcc = retAcc && retBefore
			sawAcc = sawAcc || sawBefore
		} else {
			openAcc = openBefore && !retBefore
			retAcc = retBefore
			sawAcc = sawBefore
			flowValid = true
		}
		accContinuingBody(&bodyAcc, &bodyAccSet, false, bodyBefore)
		if hasCase {
			caseUnreach = caseUnreach && unreachBefore
		} else {
			caseUnreach = unreachBefore
		}
		mustAcc = mustAcc && mustBefore
		hasCase = true
		hdrAcc = accumulateContinuingHeaders(hdrAcc, &hdrAccValid, false, hdrBefore)
	}
	if hasCase {
		applyContinuing(&acc, snap, bufArms...)
		in.restoreTrack(acc)
		in.restoreMethodKnow(methodAcc)
		in.restoreArgs(argAcc)
		in.unreachable = caseUnreach
		in.mustWrite = mustAcc
	} else {
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.unreachable = unreachBefore
		in.mustWrite = mustBefore
	}
	if hdrAccValid {
		in.restoreHeaders(hdrAcc)
	} else {
		in.restoreHeaders(hdrBefore)
	}
	if flowValid {
		in.open = openAcc
		in.returned = retAcc
		in.sawWrite = sawAcc
	} else {
		in.open = openBefore
		in.returned = retBefore
		in.sawWrite = sawBefore
	}
	if bodyAccSet {
		in.sawBody = bodyAcc
	} else {
		in.sawBody = bodyBefore
	}
}

func (in *inspector) walkSwitchCasesFrom(cases []*ast.CaseClause, start int) {
	for i := start; i < len(cases); i++ {
		cc := cases[i]
		if i > 0 {
			in.queryReqCond++
		}
		for _, e := range cc.List {
			in.walkCondEffects(e)
		}
		if i > 0 {
			in.queryReqCond--
		}
		body := cc.Body
		ft := caseEndsWithFallthrough(body)
		if ft {
			body = body[:len(body)-1]
		}
		in.branchDepth++
		for _, b := range body {
			in.walkStmt(b)
		}
		in.branchDepth--
		if !ft {
			return
		}
	}
}

func caseEndsWithFallthrough(body []ast.Stmt) bool {
	if len(body) == 0 {
		return false
	}
	br, ok := body[len(body)-1].(*ast.BranchStmt)
	return ok && br.Tok == token.FALLTHROUGH
}

func (in *inspector) caseMatchesMethod(cc *ast.CaseClause, method string) bool {
	if cc == nil || method == "" {
		return false
	}
	for _, e := range cc.List {
		if s, ok := in.p.assignedMethodString(in.pkg, e); ok && s == method {
			return true
		}
		if m, eq, ok := in.methodEquality(e); ok && methodBranchTaken(m, eq, method) {
			return true
		}
	}
	return false
}

func (in *inspector) walkSelectStmt(s *ast.SelectStmt) {
	if s == nil || s.Body == nil {
		return
	}
	in.pushBreakTarget(breakKindSelect)
	defer func() { in.popBreakTarget() }()
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	unreachBefore := in.unreachable
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	acc := emptyTrack()
	accValid := false
	methodAcc := methodBefore
	argAcc := argBefore
	openAcc := false
	retAcc := true
	flowValid := false
	allUnreach := true
	hasDefault := false
	hasCase := false
	// A select (with or without default) always runs exactly one clause, so
	// the pre-select status is not an implicit join arm.
	join := statusJoin{sawBefore: sawBefore, bodyBefore: bodyBefore, statusBefore: statusBefore, choicesBefore: choicesBefore, hdrBefore: hdrBefore, hasDefault: true}
	mustAcc := true
	var bufArms []bufferEncodeArm
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CommClause)
		if !ok {
			continue
		}
		if cc.Comm == nil {
			hasDefault = true
			join.hasDefault = true
		}
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.unreachable = unreachBefore
		in.sawWrite = sawBefore
		in.sawBody = bodyBefore
		in.activeStatus = statusBefore
		in.statusChoices = choicesBefore
		in.mustWrite = mustBefore
		in.open = openBefore
		in.returned = retBefore
		in.restoreHeaders(hdrBefore)
		if cc.Comm != nil {
			in.walkStmt(cc.Comm)
		}
		in.branchDepth++
		for _, b := range cc.Body {
			in.walkStmt(b)
		}
		in.branchDepth--
		join.record(in.unreachable, in.sawWrite, in.sawBody, in.statusState(), in.headers)
		caseTrack := in.snapshotTrack()
		bufArms = append(bufArms, trackEncodeArm(caseTrack, !in.unreachable))
		if accValid {
			acc = joinTrack(acc, caseTrack)
			methodAcc = joinMethodKnow(methodAcc, in.snapshotMethodKnow())
			argAcc = joinArgs(argAcc, in.snapshotArgs())
		} else {
			acc = caseTrack
			methodAcc = in.snapshotMethodKnow()
			argAcc = in.snapshotArgs()
			accValid = true
		}
		if flowValid {
			openAcc = openAcc || (in.open && !in.returned)
			retAcc = retAcc && in.returned
		} else {
			openAcc = in.open && !in.returned
			retAcc = in.returned
			flowValid = true
		}
		allUnreach = allUnreach && in.unreachable
		mustAcc = mustAcc && in.mustWrite
		hasCase = true
	}
	if !hasDefault {
		if accValid {
			acc = joinTrack(acc, snap)
			methodAcc = joinMethodKnow(methodAcc, methodBefore)
			argAcc = joinArgs(argAcc, argBefore)
		} else {
			acc = snap
			methodAcc = methodBefore
			argAcc = argBefore
		}
		if flowValid {
			openAcc = openAcc || (openBefore && !retBefore)
			retAcc = retAcc && retBefore
		} else {
			openAcc = openBefore && !retBefore
			retAcc = retBefore
			flowValid = true
		}
		allUnreach = false
		mustAcc = mustAcc && mustBefore
	}
	if hasCase {
		applyContinuing(&acc, snap, bufArms...)
		in.restoreTrack(acc)
		in.restoreMethodKnow(methodAcc)
		in.restoreArgs(argAcc)
		in.mustWrite = mustAcc
	} else {
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.mustWrite = mustBefore
	}
	if flowValid {
		in.open = openAcc
		in.returned = retAcc
	} else {
		in.open = openBefore
		in.returned = retBefore
	}
	if in.filterMethod != "" && hasCase {
		if hasDefault {
			in.unreachable = unreachBefore || allUnreach
		} else {
			in.unreachable = unreachBefore
		}
	} else {
		in.unreachable = unreachBefore
	}
	join.recordBreak(in.innermostBreakTarget())
	join.apply(in)
}

func (in *inspector) walkTypeSwitchStmt(s *ast.TypeSwitchStmt) {
	if s == nil {
		return
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	if s.Assign != nil {
		in.walkStmt(s.Assign)
	}
	if s.Body == nil {
		return
	}
	in.pushBreakTarget(breakKindSwitch)
	defer func() { in.popBreakTarget() }()
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	unreachBefore := in.unreachable
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	acc := emptyTrack()
	accValid := false
	methodAcc := methodBefore
	argAcc := argBefore
	openAcc := false
	retAcc := true
	flowValid := false
	allUnreach := true
	hasDefault := false
	hasCase := false
	join := statusJoin{sawBefore: sawBefore, bodyBefore: bodyBefore, statusBefore: statusBefore, choicesBefore: choicesBefore, hdrBefore: hdrBefore}
	mustAcc := true
	var bufArms []bufferEncodeArm
	payloads, payloadsKnown := in.payloadTypesOf(typeSwitchAssertExpr(s))
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if cc.List == nil {
			hasDefault = true
			join.hasDefault = true
		}
		skip, bindTypes := typeSwitchCasePayloads(in.p, in.pkg, s, cc, payloads, payloadsKnown)
		if skip {
			continue
		}
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.unreachable = unreachBefore
		in.sawWrite = sawBefore
		in.sawBody = bodyBefore
		in.activeStatus = statusBefore
		in.statusChoices = choicesBefore
		in.mustWrite = mustBefore
		in.open = openBefore
		in.returned = retBefore
		in.restoreHeaders(hdrBefore)
		in.bindTypeSwitchVar(cc, bindTypes)
		in.branchDepth++
		for _, b := range cc.Body {
			in.walkStmt(b)
		}
		in.branchDepth--
		join.record(in.unreachable, in.sawWrite, in.sawBody, in.statusState(), in.headers)
		caseTrack := in.snapshotTrack()
		bufArms = append(bufArms, trackEncodeArm(caseTrack, !in.unreachable))
		if accValid {
			acc = joinTrack(acc, caseTrack)
			methodAcc = joinMethodKnow(methodAcc, in.snapshotMethodKnow())
			argAcc = joinArgs(argAcc, in.snapshotArgs())
		} else {
			acc = caseTrack
			methodAcc = in.snapshotMethodKnow()
			argAcc = in.snapshotArgs()
			accValid = true
		}
		if flowValid {
			openAcc = openAcc || (in.open && !in.returned)
			retAcc = retAcc && in.returned
		} else {
			openAcc = in.open && !in.returned
			retAcc = in.returned
			flowValid = true
		}
		allUnreach = allUnreach && in.unreachable
		mustAcc = mustAcc && in.mustWrite
		hasCase = true
	}
	if !hasDefault {
		if accValid {
			acc = joinTrack(acc, snap)
			methodAcc = joinMethodKnow(methodAcc, methodBefore)
			argAcc = joinArgs(argAcc, argBefore)
		} else {
			acc = snap
			methodAcc = methodBefore
			argAcc = argBefore
		}
		bufArms = append(bufArms, trackEncodeArm(snap, true))
		if flowValid {
			openAcc = openAcc || (openBefore && !retBefore)
			retAcc = retAcc && retBefore
		} else {
			openAcc = openBefore && !retBefore
			retAcc = retBefore
			flowValid = true
		}
		allUnreach = false
		mustAcc = mustAcc && mustBefore
	}
	if hasCase {
		applyContinuing(&acc, snap, bufArms...)
		in.restoreTrack(acc)
		in.restoreMethodKnow(methodAcc)
		in.restoreArgs(argAcc)
		in.mustWrite = mustAcc
	} else {
		in.restoreTrack(snap)
		in.restoreMethodKnow(methodBefore)
		in.restoreArgs(argBefore)
		in.mustWrite = mustBefore
	}
	if flowValid {
		in.open = openAcc
		in.returned = retAcc
	} else {
		in.open = openBefore
		in.returned = retBefore
	}
	if in.filterMethod != "" && hasCase {
		if hasDefault {
			in.unreachable = unreachBefore || allUnreach
		} else {
			in.unreachable = unreachBefore
		}
	} else {
		in.unreachable = unreachBefore
	}
	join.recordBreak(in.innermostBreakTarget())
	join.apply(in)
}

func (in *inspector) walkRangeStmt(s *ast.RangeStmt) {
	if s == nil {
		return
	}
	in.walkExpr(s.X)
	if s.Tok == token.ASSIGN {
		in.invalidateStatusExpr(s.Key)
		in.invalidateStatusExpr(s.Value)
		in.invalidateArgIntExpr(s.Key)
		in.invalidateArgIntExpr(s.Value)
		// An = range overwrites an existing variable, so an earlier range
		// binding no longer describes it, even when the new list cannot be
		// resolved. bindRangeStringList replaces the nil entry if it can.
		in.invalidateRangeListExpr(s.Key)
		in.invalidateRangeListExpr(s.Value)
		in.invalidateQueryValueVar(s.Key)
		in.invalidateQueryValueVar(s.Value)
	}
	unreachBefore := in.unreachable
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	rangeObj := in.bindRangeStringList(s)
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	in.pushBreakTarget(breakKindLoop)
	touch := in.pushLoopRespTouch()
	in.branchDepth++
	in.walkBlock(s.Body)
	in.branchDepth--
	rangeBreak := in.popBreakTarget()
	in.popLoopRespTouch()
	body := in.snapshotTrack()
	bodyMethod := in.snapshotMethodKnow()
	bodyArgs := in.snapshotArgs()
	bodyOpen := in.open
	bodyRet := in.returned
	bodyUnreach := in.unreachable
	hdrBody := in.snapshotHeaders()
	joined := joinTrack(body, snap)
	applyContinuing(&joined, snap, loopContinuingEncodeArms(body, !bodyUnreach, snap, rangeBreak)...)
	in.restoreTrack(joined)
	in.applyContinueWrap(rangeBreak)
	in.restoreMethodKnow(joinMethodKnow(bodyMethod, methodBefore))
	in.unbindRangeStringList(rangeObj)
	in.restoreArgs(joinArgs(bodyArgs, argBefore))
	in.open = (bodyOpen && !bodyRet) || (openBefore && !retBefore)
	in.returned = retBefore
	in.unreachable = unreachBefore
	bodyState := in.statusState()
	in.sawWrite = sawBefore || in.sawWrite
	in.sawBody = joinLoopSawBody(bodyBefore, in.sawBody, bodyUnreach, rangeBreak)
	before := statusState{status: statusBefore, choices: choicesBefore}
	// Paths leaving a range: zero iterations (pre-loop status), normal
	// completion of the body, and breaks out of the loop.
	states := []statusState{before}
	if !bodyUnreach {
		states = append(states, bodyState)
	}
	if rangeBreak.breakSet {
		states = append(states, rangeBreak.breakState)
	}
	in.setStatusState(joinStatusStates(states...))
	in.finishLoopHeaders(hdrBefore, hdrBody, bodyUnreach, rangeBreak, touch)
	in.mustWrite = mustBefore
}

func (in *inspector) walkForStmt(s *ast.ForStmt) {
	if s == nil {
		return
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	if s.Cond != nil {
		in.walkCondEffects(s.Cond)
	}
	unreachBefore := in.unreachable
	snap := in.snapshotTrack()
	methodBefore := in.snapshotMethodKnow()
	argBefore := in.snapshotArgs()
	sawBefore := in.sawWrite
	bodyBefore := in.sawBody
	statusBefore := in.activeStatus
	choicesBefore := in.statusChoices
	mustBefore := in.mustWrite
	openBefore := in.open
	retBefore := in.returned
	hdrBefore := in.snapshotHeaders()
	in.pushBreakTarget(breakKindLoop)
	touch := in.pushLoopRespTouch()
	in.branchDepth++
	in.walkBlock(s.Body)
	if s.Post != nil && !in.unreachable {
		in.walkStmt(s.Post)
	}
	in.branchDepth--
	loopBreak := in.popBreakTarget()
	in.popLoopRespTouch()
	exited := loopBreak.exited
	bodyUnreach := in.unreachable
	body := in.snapshotTrack()
	bodyMethod := in.snapshotMethodKnow()
	bodyArgs := in.snapshotArgs()
	bodyOpen := in.open
	bodyRet := in.returned
	hdrBody := in.snapshotHeaders()
	if s.Cond != nil {
		in.applyPostToContinueWrap(s.Post, &loopBreak)
		joined := joinTrack(body, snap)
		applyContinuing(&joined, snap, loopContinuingEncodeArms(body, !bodyUnreach, snap, loopBreak)...)
		in.restoreTrack(joined)
		in.applyContinueWrap(loopBreak)
		in.restoreMethodKnow(joinMethodKnow(bodyMethod, methodBefore))
		in.restoreArgs(joinArgs(bodyArgs, argBefore))
		in.open = (bodyOpen && !bodyRet) || (openBefore && !retBefore)
		in.returned = retBefore
		in.unreachable = unreachBefore
		bodyState := in.statusState()
		in.sawWrite = sawBefore || in.sawWrite
		in.sawBody = joinLoopSawBody(bodyBefore, in.sawBody, bodyUnreach, loopBreak)
		before := statusState{status: statusBefore, choices: choicesBefore}
		// Paths leaving a conditional loop: zero iterations (pre-loop
		// status), the condition failing after the body, and breaks.
		states := []statusState{before}
		if !bodyUnreach {
			states = append(states, bodyState)
		}
		if loopBreak.breakSet {
			states = append(states, loopBreak.breakState)
		}
		in.setStatusState(joinStatusStates(states...))
		in.finishLoopHeaders(hdrBefore, hdrBody, bodyUnreach, loopBreak, touch)
		in.mustWrite = mustBefore
		return
	}
	backedge := loopBackedgeHeaders(hdrBody, bodyUnreach, loopBreak)
	in.joinResponseHeadersTouched(touch, backedge)
	if loopBreak.breakSet {
		// Only breaks leave a condition-less loop; the status after the loop
		// is the status at those breaks, not at a return inside the body.
		in.setStatusState(loopBreak.breakState)
		if loopBreak.breakSaw {
			in.sawWrite = true
		}
		in.sawBody = loopBreak.breakBody
		// A later break still sees headers set on an earlier iteration
		// (normal body completion or continue), not on returning-only arms.
		in.restoreHeaders(joinHeaders(loopBreak.breakHdr, backedge))
	} else {
		in.restoreHeaders(hdrBefore)
	}
	if exited {
		in.open = (bodyOpen && !bodyRet) || (openBefore && !retBefore)
		in.returned = retBefore
		in.restoreArgs(joinArgs(bodyArgs, argBefore))
	}
	// A reachable break continues after the loop even when the body falls through via return.
	if !bodyUnreach || exited {
		in.unreachable = unreachBefore
	}
}

func (in *inspector) walkExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		in.handleCall(e)
	case *ast.FuncLit:
		// Nested handler / middleware callback. Discover responses and
		// params, but do not treat the literal as an unconditional write:
		// the callee may skip the callback. Method rewrites stay in the
		// child unless this literal is the returned request-path handler
		// (adoptReturnedHandlerMethod). Auth and security provenance from
		// an uncalled closure are not merged; walkCallArgs /
		// adoptReturnedHandlerMethod / inspectCallee merge them when the
		// literal runs on the request path.
		in.mergeNestedFuncLit(e, false)
	case *ast.ParenExpr:
		in.walkExpr(e.X)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			in.invalidateStatusExpr(e.X)
			in.invalidateArgIntExpr(e.X)
			in.invalidateQueryValueVar(e.X)
		}
		in.walkExpr(e.X)
	case *ast.StarExpr:
		in.walkExpr(e.X)
	case *ast.BinaryExpr:
		in.observeMethodCompare(e)
		in.walkExpr(e.X)
		in.walkExpr(e.Y)
	case *ast.SelectorExpr:
		in.observeSelector(e)
		in.walkExpr(e.X)
	case *ast.IndexExpr:
		in.observeIndex(e)
		in.walkExpr(e.X)
		in.walkExpr(e.Index)
	case *ast.CompositeLit:
		in.walkCompositeLit(e)
	default:
		in.walkNestedExpr(e)
	}
}

func (in *inspector) walkCompositeLit(lit *ast.CompositeLit) {
	if lit == nil {
		return
	}
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			in.walkLitValue(kv.Value)
			continue
		}
		in.walkLitValue(elt)
	}
}

func (in *inspector) walkLitValue(expr ast.Expr) {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.FuncLit:
		// Stored callback in a struct/slice literal is not executed here.
		return
	case *ast.CompositeLit:
		in.walkCompositeLit(e)
	case *ast.UnaryExpr:
		in.walkLitValue(e.X)
	case *ast.StarExpr:
		in.walkLitValue(e.X)
	default:
		in.walkExpr(expr)
	}
}

func (in *inspector) inspectNestedFuncLit(lit *ast.FuncLit) handlerInfo {
	if lit == nil || lit.Body == nil {
		k := in.snapshotMethodKnow()
		return handlerInfo{methodOut: k, methodLive: k}
	}
	// Share the enclosing status-bind map so captured helper params
	// invalidated inside the literal stay invalidated (PR #71).
	litBind := &argBindings{
		rangeLists:       in.rangeLists,
		stringLists:      in.stringLists,
		listAliases:      in.stringListStores,
		copyLists:        true,
		queryVars:        in.queryVars,
		urlVars:          in.urlVars,
		reqVars:          in.reqVars,
		ginCtxVars:       in.ginCtxVars,
		queryValuesDirty: in.queryValuesDirty,
	}
	if in.statusBinds != nil {
		litBind.statusBinds = in.statusBinds
	}
	litBind.nextHandlers = in.nextHandlers
	return in.p.inspectResolvedBoundIn(resolvedHandler{
		pkg:         in.pkg,
		file:        in.file,
		body:        lit.Body,
		fn:          lit,
		name:        "funcLit",
		subst:       in.subst,
		handlerArgs: in.handlerArgs,
	}, in.schemas, in.visited, in.depth+1, in.filterMethod, litBind, in.snapshotMethodKnow())
}

// mergeNestedFuncLit inspects a nested function literal for responses and
// params. Auth and security provenance are merged only when mergeAuth is
// true: the literal is executed on the request path (immediately invoked,
// passed to a callee, or returned as a request-path handler via
// adoptReturnedHandlerMethod). Off-path nested literals keep documented
// params/responses but do not count as on-path evidence.
func (in *inspector) mergeNestedFuncLit(lit *ast.FuncLit, mergeAuth bool) {
	child := in.inspectNestedFuncLit(lit)
	if !mergeAuth {
		child.auth = authObs{}
		child.onPathHeaders = nil
		child.onPathAuthGate = false
	}
	in.mergeChildKeepQuery(child, false, mergeAuth)
}

// adoptReturnedHandlerMethod records downstream method state, auth, and
// security provenance from a closure that the current function returns as
// the request-path handler. Live method state of this function is left
// unchanged so callers that merely construct the closure do not inherit
// its rewrites.
func (in *inspector) adoptReturnedHandlerMethod(expr ast.Expr) {
	info, ok := in.returnedHandlerInfo(expr, 0, nil)
	if !ok {
		return
	}
	in.params = mergeParams(in.params, clearInferredQueryRequired(info.params))
	in.auth.merge(info.auth)
	in.mergeSecurityProvenance(info)
	if in.filterMethod == "" {
		return
	}
	if !in.hadAdoptedMethod {
		in.adoptedMethod = info.methodOut
		in.hadAdoptedMethod = true
		return
	}
	in.adoptedMethod = joinMethodKnow(in.adoptedMethod, info.methodOut)
}

func (in *inspector) returnedHandlerInfo(expr ast.Expr, depth int, seen map[types.Object]bool) (handlerInfo, bool) {
	if expr == nil || depth > maxHandlerDepth {
		return handlerInfo{}, false
	}
	if seen == nil {
		seen = map[types.Object]bool{}
	}
	expr = unparen(expr)
	if lit, ok := expr.(*ast.FuncLit); ok {
		return in.inspectNestedFuncLit(lit), true
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		sc := in.p.resolveCall(in.pkg, call)
		if in.p.isNetHTTPHandlerFuncConversion(in.pkg, call) && len(sc.Args) >= 1 {
			return in.returnedHandlerInfo(sc.Args[0], depth+1, seen)
		}
		return handlerInfo{}, false
	}
	id, ok := expr.(*ast.Ident)
	if !ok || id.Name == "" || id.Name == "_" {
		return handlerInfo{}, false
	}
	if next, ok := in.valueVars[id.Name]; ok && next != nil && next != id {
		return in.returnedHandlerInfo(next, depth+1, seen)
	}
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return handlerInfo{}, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil || seen[obj] {
		return handlerInfo{}, false
	}
	seen[obj] = true
	var info handlerInfo
	had := false
	for _, init := range in.p.varInits[obj] {
		got, ok := in.returnedHandlerInfo(init.expr, depth+1, seen)
		if !ok {
			continue
		}
		if !had {
			info = got
			had = true
			continue
		}
		info.auth.merge(got.auth)
		info.mergeSecurityProvenance(got)
		info.methodOut = joinMethodKnow(info.methodOut, got.methodOut)
	}
	return info, had
}

func (in *inspector) mergeChild(child handlerInfo) {
	in.mergeChildKeep(child, true)
}

func (in *inspector) mergeChildKeep(child handlerInfo, applyWrite bool) {
	in.mergeChildKeepQuery(child, applyWrite, true)
}

func (in *inspector) mergeChildKeepQuery(child handlerInfo, applyWrite, keepInferred bool) {
	in.auth.merge(child.auth)
	in.mergeSecurityProvenance(child)
	params := clearInferredQueryRequired(child.params)
	in.params = mergeParams(in.params, params)
	if in.ginRelated {
		in.mergeGinHelperBody(child.body)
	} else {
		in.reqBody = mergeRequestBody(in.reqBody, child.body)
	}
	if child.ginBindShadow400 {
		in.ginBindShadow400 = true
	}
	if applyWrite && in.sawBody {
		in.responses = mergeResponsesContinue(in.responses, child.responses, in.schemas)
	} else {
		in.responses = mergeResponses(in.responses, child.responses, in.schemas)
	}
	if applyWrite && child.sawBody {
		in.sawBody = true
	}
	if len(in.loopRespTouch) > 0 {
		for _, resp := range child.responses {
			in.noteLoopResponseIndex(resp.Status)
		}
	}
	in.methods = sortMethods(append(in.methods, child.methods...))
	if child.unknownStatus {
		in.unknownStatus = true
	}
	if applyWrite {
		// A followed helper marks this path as written only when every path
		// through the helper wrote a status (PR #71 wroteAll).
		if child.wroteAll {
			in.sawWrite = true
			in.mustWrite = true
		}
	} else if len(child.responses) > 0 {
		in.sawWrite = true
	}
	// A followed helper (or callback) that ended with a committed status
	// hands that status to the caller so a later body write attaches to it
	// (WriteHeader(404) then caller Encode) (PR #76).
	// Only propagate when the child definitely runs on this path; a stored
	// callback (applyWrite=false) may never execute.
	if applyWrite {
		if len(child.finalStatuses) > 0 {
			in.statusChoices = cloneInts(child.finalStatuses)
			in.activeStatus = 0
		} else if len(child.responses) > 0 && child.finalStatus > 0 && !isInformationalStatus(child.finalStatus) {
			in.activeStatus = child.finalStatus
			in.statusChoices = nil
		}
	}
	if child.fallOpen {
		in.ginRelated = true
		return
	}
	if applyWrite && child.alwaysWrites {
		in.definiteWrite()
	}
	if child.queryDirty {
		in.markQueryValuesDirty()
	}
	if applyWrite && childHasNonClientResponse(child) {
		in.nonClientReturns++
	}
}

func (in *inspector) handleCall(call *ast.CallExpr) {
	// Invalidate before any early return (WriteHeader/Write/http.Error/header
	// Set/…). Ordinary pass-by-value arguments are left bound.
	for _, a := range call.Args {
		in.invalidateAddrTaken(a)
		in.invalidateArgIntAddrTaken(a)
	}

	// Walk the selector receiver so reads hidden in method chains
	// (logger.With(q.Get("x")).Msg(...)) are visited. Package names and
	// idents are no-ops in walkExpr.
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
		in.walkExpr(sel.X)
	}
	sc := in.p.resolveCall(in.pkg, call)
	in.walkCallArgs(call)
	in.noteStrconvQueryConv(call)
	if (sc.Name == "Set" || sc.Name == "Add" || sc.Name == "Del") && in.isQueryValues(sc.RecvExpr) {
		in.noteQueryValuesMutation(sc.RecvExpr)
	}
	in.observeDelegation(call, sc)
	in.observeAuthPrefixCall(sc)
	if sc.Name == "BasicAuth" && in.isRequestIdent(sc.RecvExpr) {
		in.auth.basicAuth = true
	}

	if in.clearBufferOnCall(sc, call) {
		return
	}
	in.applyBufioWrapReset(sc)

	// w.Header().Set / Add
	if sc.Name == "Set" || sc.Name == "Add" {
		if in.isHeaderSet(call) {
			if len(sc.Args) >= 2 {
				key, ok := in.p.stringValue(in.pkg, sc.Args[0])
				if ok {
					val, _ := in.p.stringValue(in.pkg, sc.Args[1])
					if sc.Name == "Set" && strings.EqualFold(key, "Content-Type") && len(in.writerWrapFields) > 0 {
						in.setHeader(key, val)
					} else {
						in.addHeader(key, val)
					}
				}
			}
			return
		}
	}

	// w.WriteHeader(code)
	if sc.Name == "WriteHeader" && in.isWriterRecv(sc.RecvExpr) && len(sc.Args) == 1 {
		codes := in.intValues(sc.Args[0])
		unknown := in.intUnknownOf(sc.Args[0]) || len(codes) == 0
		if len(codes) > 0 {
			in.addStatusCodes(codes, nil)
			in.ginHTTPWrite()
		}
		if unknown {
			in.noteUnresolvedStatusWrite()
		}
		return
	}

	// w.Write(...) — implicit 200 if no status written yet on this path.
	if sc.Name == "Write" && in.isWriterRecv(sc.RecvExpr) {
		if len(sc.Args) > 0 && in.emitBufferWrite(sc.Args[0]) {
			return
		}
		var body *Body
		if len(sc.Args) > 0 {
			body = in.bodyFromWriteArg(sc.Args[0])
		}
		in.emitWriterBody(body)
		return
	}

	// Write/WriteString/Flush on a wrapper field that stores the live
	// ResponseWriter (possibly through bufio.NewWriter). Direct writers
	// keep the Write-only rule above so a forwarded WriteHeader on an
	// embedded ResponseWriter is not turned into a body commit.
	if (sc.Name == "Write" || sc.Name == "WriteString" || sc.Name == "Flush") && in.isWrappedLiveWriter(sc.RecvExpr) {
		if sc.Name == "Write" && len(sc.Args) > 0 && in.emitBufferWrite(sc.Args[0]) {
			return
		}
		if sc.Name == "WriteString" && len(sc.Args) > 0 && in.emitBufferWrite(sc.Args[0]) {
			return
		}
		var body *Body
		if sc.Name == "Write" && len(sc.Args) > 0 {
			body = in.bodyFromWriteArg(sc.Args[0])
		} else {
			var ex any
			if sc.Name == "WriteString" && len(sc.Args) > 0 {
				ex = in.p.exampleFromExpr(in.pkg, sc.Args[0])
			}
			body = in.finishBody(&Body{ContentType: in.preferredContentType("text/plain"), Schema: &Schema{Type: "string"}, Example: ex})
		}
		if body == nil {
			body = in.finishBody(&Body{ContentType: in.preferredContentType("text/plain"), Schema: &Schema{Type: "string"}})
		}
		in.emitWriterBody(body)
		return
	}

	// buf.WriteTo(w)
	if sc.Name == "WriteTo" && len(sc.Args) > 0 && (in.isWriterRecv(sc.Args[0]) || in.isWrappedLiveWriter(sc.Args[0])) {
		if in.emitBufferWrite(sc.RecvExpr) {
			return
		}
		if in.isWrappedLiveWriter(sc.Args[0]) {
			in.emitWriterBody(in.finishBody(&Body{ContentType: in.preferredContentType("text/plain"), Schema: &Schema{Type: "string"}}))
			return
		}
	}

	// io.Copy(w, &buf). Wrapper destinations require a resolved io.Copy.
	if sc.Name == "Copy" && (sc.PkgPath == pkgIO || sc.PkgPath == "") && len(sc.Args) >= 2 {
		dest := sc.Args[0]
		if in.isWriterRecv(dest) || (sc.PkgPath == pkgIO && in.isWrappedLiveWriter(dest)) {
			if in.emitBufferWrite(sc.Args[1]) {
				return
			}
			if in.isWrappedLiveWriter(dest) {
				in.emitWriterBody(in.finishBody(&Body{ContentType: in.preferredContentType("text/plain"), Schema: &Schema{Type: "string"}}))
				return
			}
		}
	}

	// http.Error(w, msg, code)
	if sc.Name == "Error" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 3 {
		codes := in.intValues(sc.Args[2])
		unknown := in.intUnknownOf(sc.Args[2]) || len(codes) == 0
		if len(codes) > 0 {
			msg, _ := in.stringValue(sc.Args[1])
			body := in.finishBody(&Body{
				ContentType: "text/plain",
				Schema:      &Schema{Type: "string"},
				Example:     nonempty(msg),
			})
			in.addStatusCodes(codes, body)
			in.ginHTTPWrite()
		}
		if unknown {
			in.noteUnresolvedStatusWrite()
		}
		return
	}

	// http.NotFound(w, r)
	if sc.Name == "NotFound" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") {
		in.addResponse(http.StatusNotFound, &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}})
		in.ginHTTPWrite()
		return
	}

	// http.Redirect(w, r, url, code)
	if sc.Name == "Redirect" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 4 {
		codes := in.intValues(sc.Args[3])
		if len(codes) > 0 {
			loc, _ := in.stringValue(sc.Args[2])
			if loc != "" {
				in.addHeader("Location", loc)
			}
			in.addStatusCodes(codes, nil)
			in.ginHTTPWrite()
		}
		return
	}

	// json.NewEncoder(w).Encode(x) / enc.Encode(x)
	if sc.Name == "Encode" {
		if body := in.bodyFromEncode(call, sc); body != nil {
			if !in.sawWrite {
				in.addResponse(http.StatusOK, body)
			} else {
				in.attachBody(body)
			}
			if body.ContentType != "" {
				in.addHeader("Content-Type", body.ContentType)
			}
			in.ginHTTPWrite()
		}
		return
	}

	// json.Marshal / xml.Marshal used as a call (also recorded on assign).
	if sc.Name == "Marshal" || sc.Name == "MarshalIndent" {
		if body := in.bodyFromMarshal(call, sc); body != nil {
			// Keep walking; assignment records the buffer for a later Write.
			_ = body
		}
	}

	// json.Unmarshal / xml.Unmarshal of body-derived bytes.
	if sc.Name == "Unmarshal" {
		if body := in.bodyFromUnmarshal(call, sc); body != nil {
			in.reqBody = mergeRequestBody(in.reqBody, body)
			in.bodyDecoded = true
		}
	}

	// json.NewDecoder(r.Body).Decode(&x). A user helper named Decode
	// (c.Decode(&in)) does not match decodeSchema and must fall through to
	// inspectCallee / followBodyHelper so the helper body is analyzed.
	if sc.Name == "Decode" && len(sc.Args) >= 1 {
		if ct, sch := in.decodeSchema(call); ct != "" {
			required := !in.discardedCallError(call)
			var target ast.Expr
			if len(call.Args) > 0 {
				target = call.Args[0]
			}
			in.noteDirectBodyDecode(in.decoderInput(call), target)
			in.reqBody = mergeRequestBody(in.reqBody, &Body{
				ContentType: ct,
				Schema:      sch,
				Required:    required,
				discarded:   !required,
			})
			in.bodyDecoded = true
			return
		}
	}

	// r.Header.Get / Values
	if (sc.Name == "Get" || sc.Name == "Values") && in.isRequestHeader(sc.RecvExpr) && len(sc.Args) >= 1 {
		in.emitHeaderKeys(sc.Args[0])
		return
	}

	// r.URL.Query().Get / Has / GetAll, stored url.Values, wrappers, or tracked *url.URL.Query()
	if (sc.Name == "Get" || sc.Name == "Has" || sc.Name == "GetAll") && in.isQueryValues(sc.RecvExpr) && len(sc.Args) >= 1 {
		in.emitQueryKeys(sc.Args[0])
		if (sc.Name == "Get" || sc.Name == "Has") && in.isNetURLValuesMethod(call, sc) {
			return
		}
		// User-defined Get/Has and GetAll: follow the method body with query
		// tracking. Skip inspectCallee so the method is not walked as a
		// generic handler (no seeded receiver / string bindings).
		in.followQueryHelper(call, sc)
		return
	}

	// r.FormValue / PostFormValue / PathValue
	if (sc.Name == "FormValue" || sc.Name == "PostFormValue" || sc.Name == "PathValue") && in.isRequestIdent(sc.RecvExpr) && len(sc.Args) >= 1 {
		if sc.Name == "PathValue" {
			in.emitPathKeys(sc.Args[0])
			return
		}
		in.emitQueryKeys(sc.Args[0])
		return
	}

	// mux.Vars(r)["id"] is handled via IndexExpr; mux.Vars itself is a call.
	if in.p.isGorillaMuxVars(in.pkg, call) {
		return
	}

	if in.handleGinCall(call, sc) {
		return
	}

	if in.handleChiCall(call, sc) {
		return
	}

	if in.handleHttpRouterCall(call, sc) {
		return
	}

	// fmt.Fprint/Fprintf/Fprintln to w → implicit 200.
	// Wrapper destinations require a resolved fmt function; a local named
	// Fprintf with an empty package path must not document a response.
	if strings.HasPrefix(sc.Name, "Fprint") && (sc.PkgPath == pkgFmt || sc.PkgPath == "") {
		if len(sc.Args) > 0 && (in.isWriterRecv(sc.Args[0]) || (sc.PkgPath == pkgFmt && in.isWrappedLiveWriter(sc.Args[0]))) {
			body := in.bodyFromPrint(sc)
			if !in.sawWrite {
				in.addResponse(http.StatusOK, body)
			} else {
				in.attachBody(body)
			}
			in.ginHTTPWrite()
		}
		return
	}

	// io.WriteString(w, ...) including a wrapper field that stores w.
	// Wrapper destinations require a resolved io.WriteString; a local named
	// WriteString with an empty package path must not document a response.
	if sc.Name == "WriteString" && (sc.PkgPath == pkgIO || sc.PkgPath == "") {
		if len(sc.Args) > 0 && (in.isWriterRecv(sc.Args[0]) || (sc.PkgPath == pkgIO && in.isWrappedLiveWriter(sc.Args[0]))) {
			if len(sc.Args) > 1 && in.emitBufferWrite(sc.Args[1]) {
				return
			}
			var ex any
			if len(sc.Args) > 1 {
				ex = in.p.exampleFromExpr(in.pkg, sc.Args[1])
			}
			body := in.finishBody(&Body{ContentType: in.preferredContentType("text/plain"), Schema: &Schema{Type: "string"}, Example: ex})
			if !in.sawWrite {
				in.addResponse(http.StatusOK, body)
			} else {
				in.attachBody(body)
			}
			in.ginHTTPWrite()
		}
		return
	}

	// Recurse into callees that take a ResponseWriter.
	in.inspectCallee(call, sc)
	in.followQueryHelper(call, sc)
	in.followDepParams(call, sc)
	in.observeBodyUse(call, sc)
	in.noteWrappedIOUse(call, sc)
	in.followBodyHelper(call, sc)
}

// substForTarget returns the substitution for inspecting h at call. An invoked
// closure has no type parameters of its own but may capture values whose types
// mention the enclosing generic helper's type parameters, so it keeps the
// enclosing substitution.
func (in *inspector) substForTarget(h resolvedHandler, call *ast.CallExpr) *typeSubst {
	sub := in.p.substForCall(in.pkg, call, in.subst)
	if sub == nil && !in.subst.empty() {
		if _, ok := h.fn.(*ast.FuncLit); ok {
			return in.subst
		}
	}
	return sub
}

func (in *inspector) inspectCallee(call *ast.CallExpr, sc staticCall) {
	in.lastCall = call
	in.lastCallInts = nil
	in.lastCallUnknown = false
	in.lastCallErrNil = false
	in.lastCallPayloads = nil
	if in.depth >= maxHandlerDepth {
		return
	}
	in.noteBoundHandlerResults(call)
	in.noteBoundHandlerPayloads(call)
	targets := in.calleeTargets(call, sc)
	// Dedup by body position so a factory unwrap of the same function as a
	// direct target is skipped. inspectResolvedBound still keys visited by
	// inspectVisitKey (bindings included) so the same helper is re-walked
	// with different concrete argument types.
	// Factory handler arguments are followed when the result is invoked
	// (ServeHTTP via middlewareRecvTargets, or factory(inner)(w, r) via
	// unwrapHandlerFactories). Discarded construction such as
	// _ = discard(http.HandlerFunc(gate)) must not inspect gate.
	seen := map[token.Pos]bool{}
	var out methodKnow
	hadMethod := false
	for _, h := range targets {
		if h.body == nil {
			continue
		}
		if seen[h.body.Pos()] {
			continue
		}
		seen[h.body.Pos()] = true
		bind := in.bindingsForCallee(call, h)
		statusBinds := in.bindStatusArgs(h, call)
		_, directLit := unparen(call.Fun).(*ast.FuncLit)
		localLit := in.isLocalFuncLitCall(call)
		captures := directLit || localLit
		shared := captures && in.statusBinds != nil
		if shared {
			// Share the enclosing map so captured-param invalidation is visible
			// after the IIFE. Named helpers keep an isolated bind map.
			for k, v := range statusBinds {
				in.statusBinds[k] = v
			}
			statusBinds = in.statusBinds
		}
		if statusBinds != nil {
			if bind == nil {
				bind = &argBindings{}
			}
			bind.statusBinds = statusBinds
		}
		if captures {
			// An immediately invoked closure (or unambiguous local closure)
			// sees the enclosing range and string-list bindings it captures.
			if bind == nil {
				bind = &argBindings{}
			}
			bind.rangeLists = in.rangeLists
			bind.stringLists = in.stringLists
			bind.listAliases = in.stringListStores
			bind.copyLists = true
			bind.queryVars = in.queryVars
			bind.urlVars = in.urlVars
			bind.reqVars = in.reqVars
			bind.ginCtxVars = in.ginCtxVars
			bind.nextHandlers = in.nextHandlers
			bind.queryValuesDirty = in.queryValuesDirty
		}
		var sharedBefore map[types.Object]int
		if shared {
			sharedBefore = cloneStatusBinds(in.statusBinds)
		}
		h.subst = in.substForTarget(h, call)
		h.inheritedStatus = in.inheritedWriteStatus()
		h.inheritedStatuses = in.inheritedStatusChoices()
		h.inheritedBody = in.sawBody
		h.skipAdoptReturns = in.discardedResultCalls[call]
		in.inheritHandlerArgs(&h)
		in.seedIOWrapForCallee(&h, call, sc)
		child := in.p.inspectResolvedBoundIn(h, in.schemas, in.visited, in.depth+1, in.filterMethod, bind, in.snapshotMethodKnow())
		if shared {
			in.dropArgIntsInvalidatedIn(sharedBefore)
		}
		if in.helperRejectNotOnLiveWriter(call, h) {
			child.auth = authObs{}
			child.onPathHeaders = nil
			child.onPathAuthGate = false
			child.securityGates = nil
		}
		in.mergeChild(child)
		if captures {
			in.invalidateCapturedQueryCall(call)
		}
		in.noteCalleeReturnedStatus(child)
		if in.filterMethod != "" {
			if !hadMethod {
				out = child.methodLive
				hadMethod = true
			} else {
				out = joinMethodKnow(out, child.methodLive)
			}
		}
	}
	// factory(inner)(w, r, …) — inspect the innermost user handler and any
	// wrapper factory bodies already collected via resolveHandler.
	inner, ok := unparen(call.Fun).(*ast.CallExpr)
	if !ok {
		if hadMethod {
			in.restoreMethodKnow(out)
		}
		return
	}
	for _, h := range in.p.unwrapHandlerFactories(in.pkg, inner, in.depth+1) {
		if h.body == nil {
			continue
		}
		if seen[h.body.Pos()] {
			continue
		}
		seen[h.body.Pos()] = true
		h.subst = in.substForTarget(h, call)
		h.inheritedStatus = in.inheritedWriteStatus()
		h.inheritedStatuses = in.inheritedStatusChoices()
		h.inheritedBody = in.sawBody
		in.inheritHandlerArgs(&h)
		child := in.p.inspectResolvedIn(h, in.schemas, in.visited, in.depth+1, in.filterMethod, in.snapshotMethodKnow())
		in.mergeChild(child)
		in.noteCalleeReturnedStatus(child)
		if in.filterMethod != "" {
			if !hadMethod {
				out = child.methodLive
				hadMethod = true
			} else {
				out = joinMethodKnow(out, child.methodLive)
			}
		}
	}
	if hadMethod {
		in.restoreMethodKnow(out)
	}
}

func (in *inspector) bindingsForCallee(call *ast.CallExpr, h resolvedHandler) *argBindings {
	if call == nil || h.fn == nil {
		return nil
	}
	objs := funcParamObjects(h.pkg, h.fn)
	if len(objs) == 0 {
		return nil
	}
	args := call.Args
	offset := in.methodExprArgOffset(call)
	if offset > 0 && offset <= len(args) {
		args = args[offset:]
	}
	b := &argBindings{
		types:      map[types.Object]types.Type{},
		ints:       map[types.Object]int{},
		strs:       map[types.Object]string{},
		bindKinds:  map[types.Object]string{},
		intUnknown: map[types.Object]bool{},
	}
	n := len(objs)
	if len(args) < n {
		n = len(args)
	}
	empty := true
	for i := 0; i < n; i++ {
		obj := objs[i]
		if obj == nil {
			continue
		}
		arg := args[i]
		if t := in.typeOfArg(arg); t != nil {
			b.types[obj] = t
			empty = false
		}
		if n, ok := in.intValue(arg); ok {
			b.ints[obj] = n
			empty = false
		}
		if in.intUnknownOf(arg) || (isIntType(obj.Type()) && len(in.intValues(arg)) == 0) {
			b.intUnknown[obj] = true
			empty = false
		}
		if s, ok := in.stringValue(arg); ok && s != "" {
			b.strs[obj] = s
			empty = false
		}
		if kind := in.ginBindingKind(arg); kind != "" {
			b.bindKinds[obj] = kind
			empty = false
		}
	}
	if empty {
		return nil
	}
	return b
}

func (in *inspector) applyArgBindings(b *argBindings) {
	if b == nil {
		return
	}
	if b.queryValuesDirty {
		in.queryValuesDirty = true
	}
	for k, v := range b.types {
		if in.argTypes == nil {
			in.argTypes = map[types.Object]types.Type{}
		}
		in.argTypes[k] = v
	}
	for k, v := range b.ints {
		if in.argInts == nil {
			in.argInts = map[types.Object]int{}
		}
		in.argInts[k] = v
	}
	for k, v := range b.strs {
		if in.argStrs == nil {
			in.argStrs = map[types.Object]string{}
		}
		in.argStrs[k] = v
	}
	for k, v := range b.bindKinds {
		if in.argBindKinds == nil {
			in.argBindKinds = map[types.Object]string{}
		}
		in.argBindKinds[k] = v
	}
	for k, v := range b.intUnknown {
		if !v {
			continue
		}
		if in.intUnknown == nil {
			in.intUnknown = map[types.Object]bool{}
		}
		in.intUnknown[k] = true
	}
}

func (in *inspector) typeOfArg(expr ast.Expr) types.Type {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		if t := in.boundArgType(ident); t != nil {
			return t
		}
	}
	if star, ok := expr.(*ast.StarExpr); ok {
		if t := in.typeOfArg(star.X); t != nil {
			if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
				return ptr.Elem()
			}
			return t
		}
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		if t := in.typeOfArg(unary.X); t != nil {
			return types.NewPointer(t)
		}
	}
	return in.p.typeOf(in.pkg, expr)
}

func (in *inspector) boundArgType(ident *ast.Ident) types.Type {
	if ident == nil || in.argTypes == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil
	}
	return in.argTypes[obj]
}

func (in *inspector) intValue(expr ast.Expr) (int, bool) {
	ns := in.intValues(expr)
	if len(ns) == 1 {
		return ns[0], true
	}
	return 0, false
}

func (in *inspector) intValues(expr ast.Expr) []int {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok && in.pkg != nil && in.pkg.TypesInfo != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			if in.argIntChoices != nil {
				if ns, ok := in.argIntChoices[obj]; ok && len(ns) > 0 {
					return uniqueInts(ns)
				}
			}
			if in.argInts != nil {
				if n, ok := in.argInts[obj]; ok {
					return []int{n}
				}
			}
		}
	}
	if n, ok := in.p.intValue(in.pkg, expr); ok {
		return []int{n}
	}
	if call, ok := unparen(expr).(*ast.CallExpr); ok && call == in.lastCall && in.callReturnsHandlerStatus(call) {
		return uniqueInts(in.lastCallInts)
	}
	return nil
}

func (in *inspector) intUnknownOf(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if call, ok := unparen(expr).(*ast.CallExpr); ok && call == in.lastCall && in.callReturnsHandlerStatus(call) {
		return in.lastCallUnknown || len(in.lastCallInts) == 0
	}
	if in.intUnknown == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	return obj != nil && in.intUnknown[obj]
}

func (in *inspector) intRHSUnknown(expr ast.Expr) bool {
	if in.intUnknownOf(expr) {
		return true
	}
	if len(in.intValues(expr)) > 0 {
		return false
	}
	return isIntType(in.typeOfArg(expr))
}

func isIntType(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := types.Unalias(t).Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

func (in *inspector) stringValue(expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok && in.argStrs != nil && in.pkg != nil && in.pkg.TypesInfo != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			if s, ok := in.argStrs[obj]; ok {
				return s, true
			}
		}
	}
	return in.p.stringValue(in.pkg, expr)
}

func (in *inspector) inheritHandlerArgs(h *resolvedHandler) {
	if h == nil || len(in.handlerArgs) == 0 || len(h.handlerArgs) > 0 {
		return
	}
	if _, ok := h.fn.(*ast.FuncLit); !ok {
		return
	}
	h.handlerArgs = in.handlerArgs
}

func (in *inspector) noteCalleeReturnedStatus(child handlerInfo) {
	in.lastCallInts = uniqueInts(append(in.lastCallInts, child.resultInts...))
	if child.resultIntsUnknown {
		in.lastCallUnknown = true
	}
}

func (in *inspector) boundHandlerFun(fun ast.Expr) handlerArgBind {
	if len(in.handlerArgs) == 0 || in.pkg == nil || in.pkg.TypesInfo == nil || fun == nil {
		return handlerArgBind{}
	}
	id, ok := unparen(fun).(*ast.Ident)
	if !ok {
		return handlerArgBind{}
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return handlerArgBind{}
	}
	if in.handlerParamReassigned(obj) {
		return handlerArgBind{}
	}
	bind := in.handlerArgs[obj]
	chased := chaseHandlerArgBind(in.pkg, in.handlerArgs, fun, 0)
	if chased.expr != nil {
		if nid, ok := unparen(chased.expr).(*ast.Ident); ok && in.pkg.TypesInfo != nil {
			if nobj := in.pkg.TypesInfo.ObjectOf(nid); nobj != nil && in.handlerParamReassigned(nobj) {
				return handlerArgBind{}
			}
		}
		return chased
	}
	return bind
}

func (in *inspector) handlerParamReassigned(obj types.Object) bool {
	if obj == nil || in.bodyHelperFn == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	body := funcBodyOf(in.bodyHelperFn)
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range as.Lhs {
			id, ok := unparen(lhs).(*ast.Ident)
			if !ok {
				continue
			}
			if in.pkg.TypesInfo.ObjectOf(id) == obj {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (in *inspector) noteBoundHandlerResults(call *ast.CallExpr) {
	if call == nil || !in.callReturnsHandlerStatus(call) {
		return
	}
	bind := in.boundHandlerFun(call.Fun)
	if bind.expr == nil {
		return
	}
	pkg := bind.pkg
	if pkg == nil {
		pkg = in.pkg
	}
	res := in.p.handlerReturnStatus(pkg, bind.expr, in.handlerArgs)
	in.lastCallInts = uniqueInts(append(in.lastCallInts, res.codes...))
	if !res.complete {
		in.lastCallUnknown = true
	}
	in.lastCallErrNil = res.errAlwaysNil
}

func (in *inspector) errorCondReachable(expr ast.Expr) tribool {
	if expr == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return triUnknown
	}
	be, ok := unparen(expr).(*ast.BinaryExpr)
	if !ok || (be.Op != token.NEQ && be.Op != token.EQL) {
		return triUnknown
	}
	var id *ast.Ident
	switch {
	case isNilIdent(be.Y):
		id, _ = unparen(be.X).(*ast.Ident)
	case isNilIdent(be.X):
		id, _ = unparen(be.Y).(*ast.Ident)
	default:
		return triUnknown
	}
	if id == nil {
		return triUnknown
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil || in.errAlwaysNil == nil || !in.errAlwaysNil[obj] {
		return triUnknown
	}
	if be.Op == token.NEQ {
		return triFalse
	}
	return triTrue
}

func (in *inspector) intCondNarrow(cond ast.Expr) (thenSkip, elseSkip bool, thenArgs, elseArgs argSnap, ok bool) {
	thenArgs = in.snapshotArgs()
	elseArgs = in.snapshotArgs()
	obj, eq, n, okCmp := in.intCompareCond(cond)
	if !okCmp || obj == nil {
		return false, false, thenArgs, elseArgs, false
	}
	if in.intUnknown != nil && in.intUnknown[obj] {
		return false, false, thenArgs, elseArgs, false
	}
	choices := in.intChoicesOf(obj)
	if len(choices) == 0 {
		return false, false, thenArgs, elseArgs, false
	}
	var thenNs, elseNs []int
	for _, c := range choices {
		match := c == n
		if eq {
			if match {
				thenNs = append(thenNs, c)
			} else {
				elseNs = append(elseNs, c)
			}
		} else if match {
			elseNs = append(elseNs, c)
		} else {
			thenNs = append(thenNs, c)
		}
	}
	applyIntNarrow(&thenArgs, obj, thenNs)
	applyIntNarrow(&elseArgs, obj, elseNs)
	return len(thenNs) == 0, len(elseNs) == 0, thenArgs, elseArgs, true
}

func applyIntNarrow(s *argSnap, obj types.Object, ns []int) {
	if s == nil || obj == nil {
		return
	}
	if s.ints != nil {
		delete(s.ints, obj)
	}
	if s.intChoices != nil {
		delete(s.intChoices, obj)
	}
	if len(ns) == 1 {
		if s.ints == nil {
			s.ints = map[types.Object]int{}
		}
		s.ints[obj] = ns[0]
		return
	}
	if len(ns) > 1 {
		if s.intChoices == nil {
			s.intChoices = map[types.Object][]int{}
		}
		s.intChoices[obj] = uniqueInts(ns)
	}
}

func (in *inspector) intChoicesOf(obj types.Object) []int {
	if obj == nil {
		return nil
	}
	if in.argIntChoices != nil {
		if ns, ok := in.argIntChoices[obj]; ok && len(ns) > 0 {
			return ns
		}
	}
	if in.argInts != nil {
		if n, ok := in.argInts[obj]; ok {
			return []int{n}
		}
	}
	return nil
}

func (in *inspector) intCompareCond(cond ast.Expr) (obj types.Object, eq bool, n int, ok bool) {
	if cond == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil, false, 0, false
	}
	be, isBin := unparen(cond).(*ast.BinaryExpr)
	if !isBin {
		return nil, false, 0, false
	}
	if be.Op != token.EQL && be.Op != token.NEQ {
		return nil, false, 0, false
	}
	eq = be.Op == token.EQL
	obj, n, ok = in.identIntOperands(be)
	return obj, eq, n, ok
}

func (in *inspector) identIntOperands(be *ast.BinaryExpr) (types.Object, int, bool) {
	if be == nil {
		return nil, 0, false
	}
	if id, isID := unparen(be.X).(*ast.Ident); isID {
		if n, ok := in.p.intValue(in.pkg, be.Y); ok {
			obj := in.pkg.TypesInfo.ObjectOf(id)
			if obj != nil {
				return obj, n, true
			}
		}
	}
	if id, isID := unparen(be.Y).(*ast.Ident); isID {
		if n, ok := in.p.intValue(in.pkg, be.X); ok {
			obj := in.pkg.TypesInfo.ObjectOf(id)
			if obj != nil {
				return obj, n, true
			}
		}
	}
	return nil, 0, false
}

func (in *inspector) condSkipsZeroWrite(cond ast.Expr) bool {
	obj, eq, n, ok := in.intCompareCond(cond)
	if !ok || eq || n != 0 || obj == nil {
		return false
	}
	if in.intUnknown != nil && in.intUnknown[obj] {
		return false
	}
	return containsInt(in.intChoicesOf(obj), 0)
}

func (in *inspector) callReturnsHandlerStatus(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	if in.boundHandlerFun(call.Fun).expr != nil {
		return true
	}
	t := in.p.typeOf(in.pkg, call.Fun)
	if t == nil {
		return false
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok {
		return false
	}
	return signatureHasHTTPIO(sig)
}

func (in *inspector) callIntResultIndex(call *ast.CallExpr) int {
	if call == nil {
		return -1
	}
	t := in.p.typeOf(in.pkg, call)
	if t == nil {
		return -1
	}
	if tuple, ok := t.(*types.Tuple); ok {
		for i := 0; i < tuple.Len(); i++ {
			if isIntLikeType(tuple.At(i).Type()) {
				return i
			}
		}
		return -1
	}
	if isIntLikeType(t) {
		return 0
	}
	return -1
}

func (in *inspector) recordsReturnedStatus() bool {
	sig := funcSignature(in.pkg, in.bodyHelperFn)
	if sig == nil || sig.Results() == nil {
		return false
	}
	if !signatureHasHTTPIO(sig) {
		return false
	}
	for i := 0; i < sig.Results().Len(); i++ {
		if isIntLikeType(sig.Results().At(i).Type()) {
			return true
		}
	}
	return false
}

func (in *inspector) noteReturnedStatuses(s *ast.ReturnStmt) {
	if !in.recordsReturnedStatus() {
		return
	}
	expr, ok := in.statusReturnExpr(s)
	if !ok {
		in.retHas = true
		in.retUnknown = true
		return
	}
	in.retHas = true
	codes, unknown := in.intResultOf(expr)
	in.retCodes = uniqueInts(append(in.retCodes, codes...))
	if unknown {
		in.retUnknown = true
	}
}

func (in *inspector) statusReturnExpr(s *ast.ReturnStmt) (ast.Expr, bool) {
	if s == nil {
		return nil, false
	}
	if len(s.Results) == 0 {
		return nil, false
	}
	if len(s.Results) == 1 {
		return s.Results[0], true
	}
	for _, r := range s.Results {
		if isIntLikeType(in.typeOfArg(r)) || len(in.intValues(r)) > 0 {
			return r, true
		}
	}
	return nil, false
}

func (in *inspector) intResultOf(expr ast.Expr) ([]int, bool) {
	if expr == nil {
		return nil, true
	}
	codes := in.intValues(expr)
	unknown := in.intUnknownOf(expr)
	if call, ok := unparen(expr).(*ast.CallExpr); ok && call == in.lastCall && in.callReturnsHandlerStatus(call) {
		codes = uniqueInts(append(codes, in.lastCallInts...))
		if in.lastCallUnknown || (len(in.lastCallInts) == 0 && len(codes) == 0) {
			unknown = true
		}
		return codes, unknown
	}
	if len(codes) > 0 {
		return codes, unknown
	}
	if isIntLikeType(in.typeOfArg(expr)) {
		return nil, true
	}
	return nil, unknown
}

func (p *Program) callHandlerArgMap(pkg *packages.Package, call *ast.CallExpr) map[types.Object]handlerArgBind {
	if pkg == nil || call == nil {
		return nil
	}
	offset := methodExprArgOffset(pkg, call)
	var params *types.Tuple
	if fn := p.calleeFunc(pkg, call); fn != nil {
		if sig, ok := fn.Type().(*types.Signature); ok {
			params = sig.Params()
		}
	}
	if params == nil {
		if lit := p.calleeLocalFuncLit(pkg, call); lit != nil {
			objs := astParamObjects(pkg, lit)
			out := map[types.Object]handlerArgBind{}
			for i, obj := range objs {
				argIdx := i + offset
				if argIdx >= len(call.Args) || obj == nil || !isBindableHandlerParam(obj.Type()) {
					continue
				}
				out[obj] = handlerArgBind{pkg: pkg, expr: call.Args[argIdx]}
			}
			if len(out) == 0 {
				return nil
			}
			return out
		}
		return nil
	}
	out := map[types.Object]handlerArgBind{}
	for i := 0; i < params.Len(); i++ {
		argIdx := i + offset
		if argIdx >= len(call.Args) {
			break
		}
		param := params.At(i)
		if param == nil || !isBindableHandlerParam(param.Type()) {
			continue
		}
		out[param] = handlerArgBind{pkg: pkg, expr: call.Args[argIdx]}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeHandlerArgBinds(dst, src map[types.Object]handlerArgBind) map[types.Object]handlerArgBind {
	if len(src) == 0 {
		return dst
	}
	if len(dst) == 0 {
		return src
	}
	out := make(map[types.Object]handlerArgBind, len(dst)+len(src))
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range src {
		if _, ok := out[k]; ok {
			continue
		}
		out[k] = v
	}
	return out
}

func (in *inspector) calleeTargets(call *ast.CallExpr, sc staticCall) []resolvedHandler {
	// Bound handler-like parameters are not fully inspected here: their
	// returned statuses are collected by noteBoundHandlerResults without
	// schemaOf, so first-seen component names stay stable.
	// Don't follow well-known stdlib helpers we already handled, except
	// ServeHTTP on a middleware factory result (c.x402HTTP(inner).ServeHTTP).
	if sc.PkgPath == pkgNetHTTP {
		if sc.Name == "ServeHTTP" {
			return in.p.middlewareRecvTargets(in.pkg, sc.RecvExpr, in.depth+1)
		}
		return nil
	}
	if sc.PkgPath == pkgNetURL || sc.PkgPath == pkgEncodingJSON || sc.PkgPath == pkgEncodingXML || sc.PkgPath == pkgFmt || sc.PkgPath == pkgIO || sc.PkgPath == pkgGin || isChiPkgPath(sc.PkgPath) {
		return nil
	}
	targets := in.p.resolveHandler(in.pkg, call.Fun, in.depth+1)
	if len(targets) > 0 {
		return targets
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
		if hs := in.p.resolveFuncFieldInit(in.pkg, sel); len(hs) > 0 {
			return hs
		}
	}
	// Factory-style: foo() where foo returns a handler? Already resolved at registration.
	// Try resolving the call itself if Fun is an ident/selector of a function.
	if obj := in.p.objectOf(in.pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			if pkg, decl := in.p.findFuncDecl(fn); decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg,
					file: in.p.fileContaining(pkg, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
	}
	return nil
}

func (in *inspector) stringsPkgAuthPrefixFunc(sc staticCall) bool {
	if in.pkg == nil || in.pkg.TypesInfo == nil || sc.Call == nil {
		return false
	}
	fun := unwrapGenericInstantiation(in.pkg, sc.Call.Fun)
	var obj types.Object
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if f.Sel != nil {
			obj = in.pkg.TypesInfo.ObjectOf(f.Sel)
		}
	case *ast.Ident:
		obj = in.pkg.TypesInfo.ObjectOf(f)
	}
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil || fn.Pkg() == nil {
		return false
	}
	return fn.Pkg().Path() == pkgStrings
}

func (in *inspector) observeDelegation(call *ast.CallExpr, sc staticCall) {
	if !in.isDelegationCall(call, sc) {
		return
	}
	snap := in.snapshotMethodKnow()
	if !in.delegated {
		in.methodAtDelegation = snap
		in.delegated = true
		return
	}
	in.methodAtDelegation = joinMethodKnow(in.methodAtDelegation, snap)
}

func (in *inspector) isDelegationCall(call *ast.CallExpr, sc staticCall) bool {
	if sc.Name == "Next" && in.isGinContext(sc.RecvExpr) {
		return true
	}
	if sc.Name == "ServeHTTP" {
		return in.isNextHandlerExpr(sc.RecvExpr)
	}
	if call == nil {
		return false
	}
	return in.isNextHandlerExpr(call.Fun)
}

func (in *inspector) isLocalFuncLitCall(call *ast.CallExpr) bool {
	if call == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	return in.p.uniqueLocalFuncLit(in.pkg, in.pkg.TypesInfo.ObjectOf(id)) != nil
}

func (in *inspector) isMiddlewareFactoryFun(fun ast.Expr) bool {
	if fun == nil || in.p == nil {
		return false
	}
	t := in.p.typeOf(in.pkg, fun)
	if t == nil {
		return false
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok || sig.Results().Len() != 1 {
		return false
	}
	if !isHTTPHandlerType(sig.Results().At(0).Type()) {
		return false
	}
	for i := 0; i < sig.Params().Len(); i++ {
		if isHTTPHandlerType(sig.Params().At(i).Type()) {
			return true
		}
	}
	return false
}

func (in *inspector) seedNextHandlers(fn ast.Node) {
	if in.nextHandlers == nil {
		in.nextHandlers = map[types.Object]bool{}
	}
	for _, obj := range funcParamObjects(in.pkg, fn) {
		if obj == nil || obj.Type() == nil {
			continue
		}
		if isHTTPHandlerType(obj.Type()) {
			in.nextHandlers[obj] = true
		}
	}
}

func (in *inspector) isNextHandlerExpr(expr ast.Expr) bool {
	if expr == nil || in.pkg == nil || in.pkg.TypesInfo == nil || len(in.nextHandlers) == 0 {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident:
		obj := in.pkg.TypesInfo.ObjectOf(e)
		return obj != nil && in.nextHandlers[obj]
	case *ast.SelectorExpr:
		if e.Sel != nil && e.Sel.Name == "ServeHTTP" {
			return in.isNextHandlerExpr(e.X)
		}
		obj := in.pkg.TypesInfo.ObjectOf(e.Sel)
		return obj != nil && in.nextHandlers[obj]
	default:
		obj := in.p.objectOf(in.pkg, expr)
		return obj != nil && in.nextHandlers[obj]
	}
}

func (in *inspector) recordNextHandlerAssign(stmt *ast.AssignStmt) {
	if stmt == nil || in.pkg == nil || in.pkg.TypesInfo == nil || in.nextHandlers == nil {
		return
	}
	for i, lhs := range stmt.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok || id.Name == "" || id.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(id)
		if obj == nil {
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
		rhs = unparen(rhs)
		if in.isNextHandlerExpr(rhs) {
			in.nextHandlers[obj] = true
			continue
		}
		if sel, ok := rhs.(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "ServeHTTP" && in.isNextHandlerExpr(sel.X) {
			in.nextHandlers[obj] = true
			continue
		}
		delete(in.nextHandlers, obj)
	}
}

func (in *inspector) observeAuthPrefixCall(sc staticCall) {
	switch sc.Name {
	case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
	default:
		return
	}
	if !in.stringsPkgAuthPrefixFunc(sc) {
		return
	}
	if len(sc.Args) < 2 {
		return
	}
	if !in.readsAuthorizationHeader(sc.Args[0]) {
		return
	}
	s, ok := in.stringValue(sc.Args[1])
	if !ok {
		return
	}
	bearer, basic := isAuthPrefixLiteral(s)
	if bearer {
		in.auth.bearerPrefix = true
	}
	if basic {
		in.auth.basicPrefix = true
	}
}

func (in *inspector) readsAuthorizationHeader(expr ast.Expr) bool {
	return in.readsAuthorizationHeaderSeen(expr, map[types.Object]bool{}, map[string]bool{}, 0)
}

func (in *inspector) readsAuthorizationHeaderSeen(expr ast.Expr, objs map[types.Object]bool, names map[string]bool, depth int) bool {
	if expr == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		if id.Name == "" || id.Name == "_" {
			return false
		}
		if names[id.Name] {
			return false
		}
		names[id.Name] = true
		if next, ok := in.valueVars[id.Name]; ok {
			if in.readsAuthorizationHeaderSeen(next, objs, names, depth+1) {
				return true
			}
		}
		if in.pkg != nil && in.pkg.TypesInfo != nil {
			if obj := in.pkg.TypesInfo.ObjectOf(id); obj != nil && !objs[obj] {
				objs[obj] = true
				for _, init := range in.p.varInits[obj] {
					if in.readsAuthorizationHeaderSeen(init.expr, objs, names, depth+1) {
						return true
					}
				}
			}
		}
		return false
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		if in.isRequestHeader(idx.X) {
			return in.headerNameIsAuthorization(idx.Index)
		}
		if inner, ok := unparen(idx.X).(*ast.IndexExpr); ok && in.isRequestHeader(inner.X) {
			return in.headerNameIsAuthorization(inner.Index)
		}
		return in.readsAuthorizationHeaderSeen(idx.X, objs, names, depth+1)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if (sc.Name == "Get" || sc.Name == "Values") && in.isRequestHeader(sc.RecvExpr) && len(sc.Args) >= 1 {
		return in.headerNameIsAuthorization(sc.Args[0])
	}
	if sc.Name == "GetHeader" && in.isGinContext(sc.RecvExpr) && len(sc.Args) >= 1 {
		return in.headerNameIsAuthorization(sc.Args[0])
	}
	return false
}

func (in *inspector) headerNameIsAuthorization(expr ast.Expr) bool {
	s, ok := in.stringValue(expr)
	if !ok {
		return false
	}
	return http.CanonicalHeaderKey(s) == "Authorization"
}

func (in *inspector) recordAssign(stmt *ast.AssignStmt) {
	if in.encoderVars == nil {
		in.encoderVars = map[string]string{}
	}
	if in.encoderBufVars == nil {
		in.encoderBufVars = map[types.Object]bool{}
	}
	if in.encoderBufObjs == nil {
		in.encoderBufObjs = map[types.Object][]types.Object{}
	}
	if in.bufferEncodeBodies == nil {
		in.bufferEncodeBodies = map[types.Object][]*bufferEncode{}
	}
	if in.marshalVars == nil {
		in.marshalVars = map[string]*Body{}
	}
	if in.valueVars == nil {
		in.valueVars = map[string]ast.Expr{}
	}
	if len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return
	}
	for _, lhs := range stmt.Lhs {
		in.invalidateStatusExpr(lhs)
		in.noteQueryIndexMutation(lhs)
	}
	ident, ok := stmt.Lhs[0].(*ast.Ident)
	if ok && ident.Name != "_" {
		in.valueVars[ident.Name] = stmt.Rhs[0]
		if call, ok := stmt.Rhs[0].(*ast.CallExpr); ok {
			sc := in.p.resolveCall(in.pkg, call)
			switch sc.Name {
			case "NewEncoder":
				if ct := in.codecContentType(sc, call); ct != "" {
					in.encoderVars[ident.Name] = ct
				}
			case "Marshal", "MarshalIndent":
				if body := in.bodyFromMarshal(call, sc); body != nil {
					in.marshalVars[ident.Name] = body
				}
			}
		}
		in.updateEncoderBufVar(ident, stmt.Rhs[0])
	}
	in.recordBufferAssign(stmt)
	in.recordMuxVarsAssign(stmt)
	in.recordGinContextAssign(stmt)
	in.recordQueryAssign(stmt)
	in.recordMethodMutation(stmt)
	in.recordStringListAssign(stmt)
	in.recordBodyAssign(stmt)
	in.recordWrapAssign(stmt)
	in.recordArgBindingAssign(stmt)
	in.recordNextHandlerAssign(stmt)
}

func (in *inspector) recordArgBindingAssign(stmt *ast.AssignStmt) {
	if in.pkg == nil || in.pkg.TypesInfo == nil || stmt == nil {
		return
	}
	type rhsBind struct {
		typ       types.Type
		hasTyp    bool
		n         int
		hasN      bool
		ns        []int
		s         string
		hasS      bool
		kind      string
		hasKind   bool
		unknown   bool
		errNil    bool
		hasErrNil bool
		payloads  []types.Type
	}
	n := len(stmt.Lhs)
	vals := make([]rhsBind, n)
	tuple := len(stmt.Rhs) == 1 && n > 1
	for i := 0; i < n; i++ {
		if tuple {
			call, ok := unparen(stmt.Rhs[0]).(*ast.CallExpr)
			if !ok || call != in.lastCall {
				continue
			}
			if in.callReturnsHandlerStatus(call) {
				idx := in.callIntResultIndex(call)
				if idx >= 0 && i == idx {
					if len(in.lastCallInts) == 1 {
						vals[i].n = in.lastCallInts[0]
						vals[i].hasN = true
					} else if len(in.lastCallInts) > 1 {
						vals[i].ns = uniqueInts(in.lastCallInts)
					}
					vals[i].unknown = in.lastCallUnknown || len(in.lastCallInts) == 0
				}
				if errIdx := in.callErrorResultIndex(call); errIdx >= 0 && i == errIdx {
					vals[i].errNil = in.lastCallErrNil
					vals[i].hasErrNil = true
				}
			}
			if payloadIdx := in.callPayloadResultIndex(call); payloadIdx >= 0 && i == payloadIdx && len(in.lastCallPayloads) > 0 {
				vals[i].payloads = in.lastCallPayloads
			}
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
		rhs = unparen(rhs)
		if u, ok := rhs.(*ast.UnaryExpr); ok && u.Op == token.AND {
			rhs = unparen(u.X)
		}
		if t := in.typeOfArg(rhs); t != nil {
			vals[i].typ = t
			vals[i].hasTyp = true
		}
		if ns := in.intValues(rhs); len(ns) == 1 {
			vals[i].n = ns[0]
			vals[i].hasN = true
		} else if len(ns) > 1 {
			vals[i].ns = uniqueInts(ns)
		}
		vals[i].unknown = in.intRHSUnknown(rhs)
		if s, ok := in.stringValue(rhs); ok && s != "" {
			vals[i].s = s
			vals[i].hasS = true
		}
		if k := in.ginBindingKind(rhs); k != "" {
			vals[i].kind = k
			vals[i].hasKind = true
		}
		if call, ok := rhs.(*ast.CallExpr); ok && call == in.lastCall {
			if in.callReturnsHandlerStatus(call) {
				if in.callErrorResultIndex(call) == 0 || isErrorType(in.typeOfArg(rhs)) {
					vals[i].errNil = in.lastCallErrNil
					vals[i].hasErrNil = true
				}
			}
			if in.callPayloadResultIndex(call) == 0 && len(in.lastCallPayloads) > 0 {
				vals[i].payloads = in.lastCallPayloads
			}
		}
	}
	for i, lhs := range stmt.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		if in.argTypes != nil {
			delete(in.argTypes, obj)
		}
		if in.argPayloads != nil {
			delete(in.argPayloads, obj)
		}
		if in.argInts != nil {
			delete(in.argInts, obj)
		}
		if in.argStrs != nil {
			delete(in.argStrs, obj)
		}
		if in.argBindKinds != nil {
			delete(in.argBindKinds, obj)
		}
		if in.argIntChoices != nil {
			delete(in.argIntChoices, obj)
		}
		if in.intUnknown != nil {
			delete(in.intUnknown, obj)
		}
		if in.errAlwaysNil != nil {
			delete(in.errAlwaysNil, obj)
		}
		v := vals[i]
		if len(v.payloads) > 0 {
			in.setArgPayloads(obj, v.payloads)
		} else if v.hasTyp {
			if in.argTypes == nil {
				in.argTypes = map[types.Object]types.Type{}
			}
			in.argTypes[obj] = v.typ
		}
		if v.hasN {
			if in.argInts == nil {
				in.argInts = map[types.Object]int{}
			}
			in.argInts[obj] = v.n
		} else if len(v.ns) > 0 {
			if in.argIntChoices == nil {
				in.argIntChoices = map[types.Object][]int{}
			}
			in.argIntChoices[obj] = v.ns
		}
		if v.unknown {
			if in.intUnknown == nil {
				in.intUnknown = map[types.Object]bool{}
			}
			in.intUnknown[obj] = true
		}
		if v.hasS {
			if in.argStrs == nil {
				in.argStrs = map[types.Object]string{}
			}
			in.argStrs[obj] = v.s
		}
		if v.hasKind {
			if in.argBindKinds == nil {
				in.argBindKinds = map[types.Object]string{}
			}
			in.argBindKinds[obj] = v.kind
		}
		if v.hasErrNil && v.errNil {
			if in.errAlwaysNil == nil {
				in.errAlwaysNil = map[types.Object]bool{}
			}
			in.errAlwaysNil[obj] = true
		}
	}
}

func (in *inspector) callErrorResultIndex(call *ast.CallExpr) int {
	if call == nil {
		return -1
	}
	t := in.p.typeOf(in.pkg, call)
	if t == nil {
		return -1
	}
	if tuple, ok := t.(*types.Tuple); ok {
		for i := 0; i < tuple.Len(); i++ {
			if isErrorType(tuple.At(i).Type()) {
				return i
			}
		}
		return -1
	}
	if isErrorType(t) {
		return 0
	}
	return -1
}

type queryTrackKind int

const (
	trackNone queryTrackKind = iota
	trackQuery
	trackURL
	trackReq
)

type objTrack struct {
	query            map[types.Object]bool
	url              map[types.Object]bool
	req              map[types.Object]bool
	method           map[types.Object]bool
	path             map[types.Object]bool
	methodSnap       map[types.Object]methodKnow
	stringList       map[types.Object][]string
	rangeList        map[types.Object][]string
	listAlias        stringListStores
	bodyReader       map[types.Object]bool
	bodyBytes        map[types.Object]bool
	bodyDirect       map[types.Object]bool
	writerWrap       map[types.Object][]string
	readerWrap       map[types.Object][]string
	writerWrapFields map[string]bool
	readerWrapFields map[string]bool
	statusBinds      map[types.Object]int
	bufferEncodes    map[types.Object][]*bufferEncode
	encoderBufVars   map[types.Object]bool
	encoderBufObjs   map[types.Object][]types.Object
	queryValue       map[types.Object]queryValueBind
	queryDirty       bool
}

func emptyTrack() objTrack {
	return objTrack{}
}

func cloneObjBoolMap(m map[types.Object]bool) map[types.Object]bool {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

func unionObjBoolMap(a, b map[types.Object]bool) map[types.Object]bool {
	if a == nil && b == nil {
		return nil
	}
	out := cloneObjBoolMap(a)
	for k, v := range b {
		if !v {
			continue
		}
		if out == nil {
			out = map[types.Object]bool{}
		}
		out[k] = true
	}
	return out
}

func cloneStrBoolMap(m map[string]bool) map[string]bool {
	if m == nil {
		return nil
	}
	out := make(map[string]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

func unionStrBoolMap(a, b map[string]bool) map[string]bool {
	if a == nil && b == nil {
		return nil
	}
	out := cloneStrBoolMap(a)
	for k, v := range b {
		if !v {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[k] = true
	}
	return out
}

func (in *inspector) snapshotTrack() objTrack {
	return objTrack{
		query:            cloneObjBoolMap(in.queryVars),
		url:              cloneObjBoolMap(in.urlVars),
		req:              cloneObjBoolMap(in.reqVars),
		method:           cloneObjBoolMap(in.methodVars),
		path:             cloneObjBoolMap(in.pathVars),
		methodSnap:       cloneMethodKnowMap(in.methodSnapshots),
		stringList:       cloneStringListMap(in.stringLists),
		rangeList:        cloneStringListMap(in.rangeLists),
		listAlias:        cloneStringListAliases(in.stringListStores),
		bodyReader:       cloneObjBoolMap(in.bodyReaderVars),
		bodyBytes:        cloneObjBoolMap(in.bodyBytesVars),
		bodyDirect:       cloneObjBoolMap(in.bodyDirectVars),
		writerWrap:       cloneObjStrSliceMap(in.writerWrapVars),
		readerWrap:       cloneObjStrSliceMap(in.readerWrapVars),
		writerWrapFields: cloneStrBoolMap(in.writerWrapFields),
		readerWrapFields: cloneStrBoolMap(in.readerWrapFields),
		statusBinds:      cloneStatusBinds(in.statusBinds),
		bufferEncodes:    cloneBufferEncodeMap(in.bufferEncodeBodies),
		encoderBufVars:   cloneObjBoolMap(in.encoderBufVars),
		encoderBufObjs:   cloneObjObjSliceMap(in.encoderBufObjs),
		queryValue:       cloneQueryValueVars(in.queryValueVars),
		queryDirty:       in.queryValuesDirty,
	}
}

type argSnap struct {
	types      map[types.Object]types.Type
	payloads   map[types.Object][]types.Type
	ints       map[types.Object]int
	strs       map[types.Object]string
	bindKinds  map[types.Object]string
	intChoices map[types.Object][]int
	intUnknown map[types.Object]bool
	errNil     map[types.Object]bool
}

func (in *inspector) snapshotArgs() argSnap {
	return argSnap{
		types:      cloneObjTypeMap(in.argTypes),
		payloads:   cloneObjTypeSliceMap(in.argPayloads),
		ints:       cloneObjIntMap(in.argInts),
		strs:       cloneObjStrMap(in.argStrs),
		bindKinds:  cloneObjStrMap(in.argBindKinds),
		intChoices: cloneObjIntSliceMap(in.argIntChoices),
		intUnknown: cloneObjBoolMap(in.intUnknown),
		errNil:     cloneObjBoolMap(in.errAlwaysNil),
	}
}

func (in *inspector) restoreArgs(s argSnap) {
	in.argTypes = cloneObjTypeMap(s.types)
	in.argPayloads = cloneObjTypeSliceMap(s.payloads)
	in.argInts = cloneObjIntMap(s.ints)
	in.argStrs = cloneObjStrMap(s.strs)
	in.argBindKinds = cloneObjStrMap(s.bindKinds)
	in.argIntChoices = cloneObjIntSliceMap(s.intChoices)
	in.intUnknown = cloneObjBoolMap(s.intUnknown)
	in.errAlwaysNil = cloneObjBoolMap(s.errNil)
}

func joinArgs(a, b argSnap) argSnap {
	ints, choices, unknown := joinIntBinds(a.ints, a.intChoices, a.intUnknown, b.ints, b.intChoices, b.intUnknown)
	return argSnap{
		types:      joinObjTypeMap(a.types, b.types),
		payloads:   joinObjTypeSliceMap(a.payloads, b.payloads),
		ints:       ints,
		strs:       joinObjStrMap(a.strs, b.strs),
		bindKinds:  joinObjStrMap(a.bindKinds, b.bindKinds),
		intChoices: choices,
		intUnknown: unknown,
		errNil:     joinErrAlwaysNil(a.errNil, b.errNil),
	}
}

func joinErrAlwaysNil(a, b map[types.Object]bool) map[types.Object]bool {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	out := map[types.Object]bool{}
	for k, va := range a {
		if va && b[k] {
			out[k] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneObjTypeMap(m map[types.Object]types.Type) map[types.Object]types.Type {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]types.Type, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneObjTypeSliceMap(m map[types.Object][]types.Type) map[types.Object][]types.Type {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]types.Type, len(m))
	for k, v := range m {
		out[k] = append([]types.Type(nil), v...)
	}
	return out
}

func joinObjTypeSliceMap(a, b map[types.Object][]types.Type) map[types.Object][]types.Type {
	if a == nil || b == nil {
		return nil
	}
	var out map[types.Object][]types.Type
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !payloadTypesIdentical(va, vb) {
			continue
		}
		if out == nil {
			out = map[types.Object][]types.Type{}
		}
		out[k] = append([]types.Type(nil), va...)
	}
	return out
}

func cloneObjIntMap(m map[types.Object]int) map[types.Object]int {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneObjStrMap(m map[types.Object]string) map[types.Object]string {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneObjIntSliceMap(m map[types.Object][]int) map[types.Object][]int {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]int, len(m))
	for k, v := range m {
		out[k] = append([]int(nil), v...)
	}
	return out
}

func joinObjTypeMap(a, b map[types.Object]types.Type) map[types.Object]types.Type {
	if a == nil || b == nil {
		return nil
	}
	var out map[types.Object]types.Type
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va == nil || vb == nil || !types.Identical(va, vb) {
			continue
		}
		if out == nil {
			out = map[types.Object]types.Type{}
		}
		out[k] = va
	}
	return out
}

func joinObjStrMap(a, b map[types.Object]string) map[types.Object]string {
	if a == nil || b == nil {
		return nil
	}
	var out map[types.Object]string
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va != vb {
			continue
		}
		if out == nil {
			out = map[types.Object]string{}
		}
		out[k] = va
	}
	return out
}

func bindIntSet(single map[types.Object]int, multi map[types.Object][]int, obj types.Object) []int {
	if multi != nil {
		if ns, ok := multi[obj]; ok && len(ns) > 0 {
			return ns
		}
	}
	if single != nil {
		if n, ok := single[obj]; ok {
			return []int{n}
		}
	}
	return nil
}

func joinIntBinds(ai map[types.Object]int, ac map[types.Object][]int, au map[types.Object]bool, bi map[types.Object]int, bc map[types.Object][]int, bu map[types.Object]bool) (map[types.Object]int, map[types.Object][]int, map[types.Object]bool) {
	objs := map[types.Object]bool{}
	for k := range ai {
		objs[k] = true
	}
	for k := range ac {
		objs[k] = true
	}
	for k := range au {
		if au[k] {
			objs[k] = true
		}
	}
	for k := range bi {
		objs[k] = true
	}
	for k := range bc {
		objs[k] = true
	}
	for k := range bu {
		if bu[k] {
			objs[k] = true
		}
	}
	var ints map[types.Object]int
	var choices map[types.Object][]int
	var unknown map[types.Object]bool
	for obj := range objs {
		as := bindIntSet(ai, ac, obj)
		bs := bindIntSet(bi, bc, obj)
		merged := uniqueInts(append(append([]int(nil), as...), bs...))
		unk := (au != nil && au[obj]) || (bu != nil && bu[obj])
		// A reachable join arm with no known integer means the value may be
		// something we could not resolve. Keep known choices from the other arm.
		if (len(as) > 0 && len(bs) == 0) || (len(bs) > 0 && len(as) == 0) {
			unk = true
		}
		if len(merged) == 1 {
			if ints == nil {
				ints = map[types.Object]int{}
			}
			ints[obj] = merged[0]
		} else if len(merged) > 1 {
			if choices == nil {
				choices = map[types.Object][]int{}
			}
			choices[obj] = merged
		}
		if unk {
			if unknown == nil {
				unknown = map[types.Object]bool{}
			}
			unknown[obj] = true
		}
	}
	return ints, choices, unknown
}

func uniqueInts(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(in))
	var out []int
	for _, n := range in {
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func (in *inspector) restoreTrack(t objTrack) {
	in.queryVars = cloneObjBoolMap(t.query)
	in.urlVars = cloneObjBoolMap(t.url)
	in.reqVars = cloneObjBoolMap(t.req)
	in.methodVars = cloneObjBoolMap(t.method)
	in.pathVars = cloneObjBoolMap(t.path)
	in.methodSnapshots = cloneMethodKnowMap(t.methodSnap)
	in.stringLists = cloneStringListMap(t.stringList)
	in.rangeLists = cloneStringListMap(t.rangeList)
	in.stringListStores = cloneStringListAliases(t.listAlias)
	in.bodyReaderVars = cloneObjBoolMap(t.bodyReader)
	in.bodyBytesVars = cloneObjBoolMap(t.bodyBytes)
	in.bodyDirectVars = cloneObjBoolMap(t.bodyDirect)
	in.writerWrapVars = cloneObjStrSliceMap(t.writerWrap)
	in.readerWrapVars = cloneObjStrSliceMap(t.readerWrap)
	in.writerWrapFields = cloneStrBoolMap(t.writerWrapFields)
	in.readerWrapFields = cloneStrBoolMap(t.readerWrapFields)
	in.restoreStatusBinds(t.statusBinds)
	in.bufferEncodeBodies = cloneBufferEncodeMap(t.bufferEncodes)
	in.encoderBufVars = cloneObjBoolMap(t.encoderBufVars)
	in.encoderBufObjs = cloneObjObjSliceMap(t.encoderBufObjs)
	in.queryValueVars = cloneQueryValueVars(t.queryValue)
	in.queryValuesDirty = t.queryDirty
}

func unionTrack(a, b objTrack) objTrack {
	joinedLists, joinedAliases := joinStringListState(a.stringList, b.stringList, a.listAlias, b.listAlias)
	return objTrack{
		query:            unionObjBoolMap(a.query, b.query),
		url:              unionObjBoolMap(a.url, b.url),
		req:              unionObjBoolMap(a.req, b.req),
		method:           unionObjBoolMap(a.method, b.method),
		path:             unionObjBoolMap(a.path, b.path),
		methodSnap:       joinMethodKnowMap(a.methodSnap, b.methodSnap),
		stringList:       joinedLists,
		listAlias:        joinedAliases,
		rangeList:        joinStringListMap(a.rangeList, b.rangeList),
		bodyReader:       unionObjBoolMap(a.bodyReader, b.bodyReader),
		bodyBytes:        unionObjBoolMap(a.bodyBytes, b.bodyBytes),
		bodyDirect:       intersectObjBoolMap(a.bodyDirect, b.bodyDirect),
		writerWrap:       unionObjStrSliceMap(a.writerWrap, b.writerWrap),
		readerWrap:       unionObjStrSliceMap(a.readerWrap, b.readerWrap),
		writerWrapFields: unionStrBoolMap(a.writerWrapFields, b.writerWrapFields),
		readerWrapFields: unionStrBoolMap(a.readerWrapFields, b.readerWrapFields),
		statusBinds:      joinStatusBinds(a.statusBinds, b.statusBinds),
		bufferEncodes:    joinBufferEncodeMap(a.bufferEncodes, b.bufferEncodes),
		encoderBufVars:   unionObjBoolMap(a.encoderBufVars, b.encoderBufVars),
		encoderBufObjs:   joinEncoderBufObjMap(a.encoderBufObjs, b.encoderBufObjs),
		queryValue:       joinQueryValueVars(a.queryValue, b.queryValue),
		queryDirty:       a.queryDirty || b.queryDirty,
	}
}

// bufferEncodeArm is one control-flow arm's buffer-encode, encoder
// destination, and wrapper-association metadata. cont is true when that
// arm reaches the continuation.
type bufferEncodeArm struct {
	encodes          map[types.Object][]*bufferEncode
	encoderBufVars   map[types.Object]bool
	encoderBufObjs   map[types.Object][]types.Object
	writerWrap       map[types.Object][]string
	readerWrap       map[types.Object][]string
	writerWrapFields map[string]bool
	readerWrapFields map[string]bool
	cont             bool
}

func trackEncodeArm(t objTrack, cont bool) bufferEncodeArm {
	return bufferEncodeArm{
		encodes:          t.bufferEncodes,
		encoderBufVars:   t.encoderBufVars,
		encoderBufObjs:   t.encoderBufObjs,
		writerWrap:       t.writerWrap,
		readerWrap:       t.readerWrap,
		writerWrapFields: t.writerWrapFields,
		readerWrapFields: t.readerWrapFields,
		cont:             cont,
	}
}

func (t breakTarget) encodeArm() (bufferEncodeArm, bool) {
	if !t.breakEncSet {
		return bufferEncodeArm{}, false
	}
	return bufferEncodeArm{
		encoderBufVars:   t.breakEncVars,
		encoderBufObjs:   t.breakEncObjs,
		writerWrap:       t.breakWriterWrap,
		readerWrap:       t.breakReaderWrap,
		writerWrapFields: t.breakWriterWrapFields,
		readerWrapFields: t.breakReaderWrapFields,
		cont:             true,
	}, true
}

// applyContinueWrap unions wrapper associations from reachable continues
// into the inspector. Returning arms are omitted because they never call
// recordContinueState. Used for range loops and conditional for loops,
// where a continue is a backedge that can still leave the loop later.
func (in *inspector) applyContinueWrap(brk breakTarget) {
	if !brk.continueSet {
		return
	}
	in.writerWrapVars = unionObjStrSliceMap(in.writerWrapVars, brk.continueWriterWrap)
	in.readerWrapVars = unionObjStrSliceMap(in.readerWrapVars, brk.continueReaderWrap)
	in.writerWrapFields = unionStrBoolMap(in.writerWrapFields, brk.continueWriterWrapFields)
	in.readerWrapFields = unionStrBoolMap(in.readerWrapFields, brk.continueReaderWrapFields)
}

// applyPostToContinueWrap replays a for-loop post assignment against the
// wrap maps captured at continue. continue skips the rest of the body but
// still runs the post, so wr = New(w); continue with post wr = New(discard)
// must not look live after the loop.
func (in *inspector) applyPostToContinueWrap(post ast.Stmt, brk *breakTarget) {
	if brk == nil || !brk.continueSet || post == nil {
		return
	}
	as, ok := post.(*ast.AssignStmt)
	if !ok {
		return
	}
	savedW := in.writerWrapVars
	savedR := in.readerWrapVars
	savedWF := in.writerWrapFields
	savedRF := in.readerWrapFields
	in.writerWrapVars = cloneObjStrSliceMap(brk.continueWriterWrap)
	in.readerWrapVars = cloneObjStrSliceMap(brk.continueReaderWrap)
	in.writerWrapFields = cloneStrBoolMap(brk.continueWriterWrapFields)
	in.readerWrapFields = cloneStrBoolMap(brk.continueReaderWrapFields)
	in.recordWrapAssign(as)
	brk.continueWriterWrap = in.writerWrapVars
	brk.continueReaderWrap = in.readerWrapVars
	brk.continueWriterWrapFields = in.writerWrapFields
	brk.continueReaderWrapFields = in.readerWrapFields
	in.writerWrapVars = savedW
	in.readerWrapVars = savedR
	in.writerWrapFields = savedWF
	in.readerWrapFields = savedRF
}

func loopContinuingEncodeArms(body objTrack, bodyCont bool, snap objTrack, brk breakTarget) []bufferEncodeArm {
	arms := []bufferEncodeArm{
		trackEncodeArm(body, bodyCont),
		trackEncodeArm(snap, true),
	}
	if arm, ok := brk.encodeArm(); ok {
		arms = append(arms, arm)
	}
	return arms
}

func applyContinuing(joined *objTrack, fallback objTrack, arms ...bufferEncodeArm) {
	if joined == nil {
		return
	}
	joined.bufferEncodes = continuingBufferEncodes(fallback.bufferEncodes, arms...)
	joined.encoderBufVars, joined.encoderBufObjs = continuingEncoderBuf(fallback.encoderBufVars, fallback.encoderBufObjs, arms...)
	joined.writerWrap, joined.readerWrap = continuingWrapMaps(fallback.writerWrap, fallback.readerWrap, arms...)
	joined.writerWrapFields, joined.readerWrapFields = continuingWrapFieldMaps(fallback.writerWrapFields, fallback.readerWrapFields, arms...)
}

// continuingBufferEncodes merges buffer-encode lists from arms that reach
// the continuation. Terminated (returned) arms are omitted so a later
// w.Write(buf.Bytes()) does not attach payloads encoded on a path that
// already returned. fallback is the pre-construct snapshot, used when no
// arm continues.
func continuingBufferEncodes(fallback map[types.Object][]*bufferEncode, arms ...bufferEncodeArm) map[types.Object][]*bufferEncode {
	var acc map[types.Object][]*bufferEncode
	any := false
	for _, arm := range arms {
		if !arm.cont {
			continue
		}
		if !any {
			acc = cloneBufferEncodeMap(arm.encodes)
			any = true
			continue
		}
		acc = joinBufferEncodeMap(acc, arm.encodes)
	}
	if !any {
		return cloneBufferEncodeMap(fallback)
	}
	return acc
}

// continuingEncoderBuf merges encoder destination state from arms that
// reach the continuation. A returned writer-dest reassignment must not
// clear encoderBufVars on the path that still encodes into a buffer.
func continuingEncoderBuf(fallbackVars map[types.Object]bool, fallbackObjs map[types.Object][]types.Object, arms ...bufferEncodeArm) (map[types.Object]bool, map[types.Object][]types.Object) {
	var vars map[types.Object]bool
	var objs map[types.Object][]types.Object
	any := false
	for _, arm := range arms {
		if !arm.cont {
			continue
		}
		if !any {
			vars = cloneObjBoolMap(arm.encoderBufVars)
			objs = cloneObjObjSliceMap(arm.encoderBufObjs)
			any = true
			continue
		}
		vars = joinEncoderBufVars(vars, arm.encoderBufVars)
		objs = joinEncoderBufObjMap(objs, arm.encoderBufObjs)
	}
	if !any {
		return cloneObjBoolMap(fallbackVars), cloneObjObjSliceMap(fallbackObjs)
	}
	return vars, objs
}

// continuingWrapMaps merges wrapper associations from arms that reach the
// continuation. A wrap assigned on a returned path must not make a later
// write through that variable look live.
func continuingWrapMaps(fallbackW, fallbackR map[types.Object][]string, arms ...bufferEncodeArm) (map[types.Object][]string, map[types.Object][]string) {
	var w, r map[types.Object][]string
	any := false
	for _, arm := range arms {
		if !arm.cont {
			continue
		}
		if !any {
			w = cloneObjStrSliceMap(arm.writerWrap)
			r = cloneObjStrSliceMap(arm.readerWrap)
			any = true
			continue
		}
		w = unionObjStrSliceMap(w, arm.writerWrap)
		r = unionObjStrSliceMap(r, arm.readerWrap)
	}
	if !any {
		return cloneObjStrSliceMap(fallbackW), cloneObjStrSliceMap(fallbackR)
	}
	return w, r
}

// continuingWrapFieldMaps merges receiver-field wrapper associations from
// arms that reach the continuation. A branch that clears x.dst and returns
// must not drop the association on the path that still writes through it.
func continuingWrapFieldMaps(fallbackW, fallbackR map[string]bool, arms ...bufferEncodeArm) (map[string]bool, map[string]bool) {
	var w, r map[string]bool
	any := false
	for _, arm := range arms {
		if !arm.cont {
			continue
		}
		if !any {
			w = cloneStrBoolMap(arm.writerWrapFields)
			r = cloneStrBoolMap(arm.readerWrapFields)
			any = true
			continue
		}
		w = unionStrBoolMap(w, arm.writerWrapFields)
		r = unionStrBoolMap(r, arm.readerWrapFields)
	}
	if !any {
		return cloneStrBoolMap(fallbackW), cloneStrBoolMap(fallbackR)
	}
	return w, r
}

// joinTrack merges object tracking for statements after a branch. Buffer
// encode metadata is merged too; control-flow join sites overwrite it with
// continuingBufferEncodes so payloads from returned arms are not attached
// to a later write. unionTrack has no callers and keeps a full union.
func joinTrack(a, b objTrack) objTrack {
	joinedLists, joinedAliases := joinStringListState(a.stringList, b.stringList, a.listAlias, b.listAlias)
	return objTrack{
		query:            unionObjBoolMap(a.query, b.query),
		url:              unionObjBoolMap(a.url, b.url),
		req:              unionObjBoolMap(a.req, b.req),
		method:           intersectObjBoolMap(a.method, b.method),
		path:             intersectObjBoolMap(a.path, b.path),
		methodSnap:       joinMethodKnowMap(a.methodSnap, b.methodSnap),
		stringList:       joinedLists,
		listAlias:        joinedAliases,
		rangeList:        joinStringListMap(a.rangeList, b.rangeList),
		bodyReader:       unionObjBoolMap(a.bodyReader, b.bodyReader),
		bodyBytes:        unionObjBoolMap(a.bodyBytes, b.bodyBytes),
		bodyDirect:       intersectObjBoolMap(a.bodyDirect, b.bodyDirect),
		writerWrap:       unionObjStrSliceMap(a.writerWrap, b.writerWrap),
		readerWrap:       unionObjStrSliceMap(a.readerWrap, b.readerWrap),
		writerWrapFields: unionStrBoolMap(a.writerWrapFields, b.writerWrapFields),
		readerWrapFields: unionStrBoolMap(a.readerWrapFields, b.readerWrapFields),
		statusBinds:      joinStatusBinds(a.statusBinds, b.statusBinds),
		bufferEncodes:    joinBufferEncodeMap(a.bufferEncodes, b.bufferEncodes),
		encoderBufVars:   joinEncoderBufVars(a.encoderBufVars, b.encoderBufVars),
		encoderBufObjs:   joinEncoderBufObjMap(a.encoderBufObjs, b.encoderBufObjs),
		queryValue:       joinQueryValueVars(a.queryValue, b.queryValue),
		queryDirty:       a.queryDirty || b.queryDirty,
	}
}

func cloneObjObjSliceMap(m map[types.Object][]types.Object) map[types.Object][]types.Object {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]types.Object, len(m))
	for k, v := range m {
		out[k] = append([]types.Object(nil), v...)
	}
	return out
}

func uniqueObjects(objs []types.Object) []types.Object {
	if len(objs) == 0 {
		return nil
	}
	seen := make(map[types.Object]bool, len(objs))
	out := make([]types.Object, 0, len(objs))
	for _, o := range objs {
		if o == nil || seen[o] {
			continue
		}
		seen[o] = true
		out = append(out, o)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// joinEncoderBufVars keeps an encoder as buffer-only only when every
// continuing arm agrees. Disagreement retains the writer destination so a
// later Encode is still a response, while joinEncoderBufObjMap unions the
// buffer destinations from both arms.
func joinEncoderBufVars(a, b map[types.Object]bool) map[types.Object]bool {
	return intersectObjBoolMap(a, b)
}

func joinEncoderBufObjMap(a, b map[types.Object][]types.Object) map[types.Object][]types.Object {
	if a == nil {
		return cloneObjObjSliceMap(b)
	}
	if b == nil {
		return cloneObjObjSliceMap(a)
	}
	out := cloneObjObjSliceMap(a)
	for k, vb := range b {
		out[k] = uniqueObjects(append(append([]types.Object(nil), out[k]...), vb...))
	}
	return out
}

func cloneBufferEncodeMap(m map[types.Object][]*bufferEncode) map[types.Object][]*bufferEncode {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]*bufferEncode, len(m))
	for k, v := range m {
		out[k] = append([]*bufferEncode(nil), v...)
	}
	return out
}

func joinBufferEncodeMap(a, b map[types.Object][]*bufferEncode) map[types.Object][]*bufferEncode {
	if a == nil {
		return cloneBufferEncodeMap(b)
	}
	if b == nil {
		return cloneBufferEncodeMap(a)
	}
	out := cloneBufferEncodeMap(a)
	for k, bv := range b {
		out[k] = mergeBufferEncodeList(out[k], bv)
	}
	return out
}

func mergeBufferEncodeList(a, b []*bufferEncode) []*bufferEncode {
	if len(b) == 0 {
		return append([]*bufferEncode(nil), a...)
	}
	out := append([]*bufferEncode(nil), a...)
	for _, be := range b {
		found := false
		for _, ex := range out {
			if ex == be {
				found = true
				break
			}
		}
		if !found {
			out = append(out, be)
		}
	}
	return out
}

func cloneMethodKnowMap(m map[types.Object]methodKnow) map[types.Object]methodKnow {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]methodKnow, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func joinMethodKnowMap(a, b map[types.Object]methodKnow) map[types.Object]methodKnow {
	if a == nil || b == nil {
		return nil
	}
	var out map[types.Object]methodKnow
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			continue
		}
		if out == nil {
			out = map[types.Object]methodKnow{}
		}
		out[k] = joinMethodKnow(va, vb)
	}
	return out
}

func intersectObjBoolMap(a, b map[types.Object]bool) map[types.Object]bool {
	if a == nil || b == nil {
		return nil
	}
	var out map[types.Object]bool
	for k, v := range a {
		if !v || !b[k] {
			continue
		}
		if out == nil {
			out = map[types.Object]bool{}
		}
		out[k] = true
	}
	return out
}

type methodKnow struct {
	known   bool
	value   string
	invalid bool
}

func (in *inspector) snapshotMethodKnow() methodKnow {
	return methodKnow{known: in.methodKnown, value: in.knownMethod, invalid: in.methodInvalid}
}

func (in *inspector) restoreMethodKnow(k methodKnow) {
	in.methodKnown = k.known
	in.knownMethod = k.value
	in.methodInvalid = k.invalid
}

func joinMethodKnow(a, b methodKnow) methodKnow {
	if a.invalid || b.invalid {
		return methodKnow{invalid: true}
	}
	if a.known && b.known && a.value == b.value {
		return a
	}
	if !a.known && !b.known {
		return methodKnow{}
	}
	return methodKnow{invalid: true}
}

func (in *inspector) seedIncomingRequest(fn ast.Node) {
	if in.rName == "" || in.rName == "_" {
		return
	}
	seed := func(obj types.Object) bool {
		if obj == nil || obj.Name() != in.rName {
			return false
		}
		if in.reqVars == nil {
			in.reqVars = map[types.Object]bool{}
		}
		in.reqVars[obj] = true
		return true
	}
	for _, obj := range funcParamObjects(in.pkg, fn) {
		if seed(obj) {
			return
		}
	}
	for _, obj := range astParamObjects(in.pkg, fn) {
		if seed(obj) {
			return
		}
	}
}

func (in *inspector) recordMuxVarsAssign(stmt *ast.AssignStmt) {
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	for i, lhs := range stmt.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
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
		if in.isMuxVars(rhs) {
			if in.muxVars == nil {
				in.muxVars = map[types.Object]bool{}
			}
			in.muxVars[obj] = true
			continue
		}
		if in.muxVars != nil {
			delete(in.muxVars, obj)
		}
	}
}

func (in *inspector) bodyFromEncode(call *ast.CallExpr, sc staticCall) *Body {
	ct := ""
	if sc.PkgPath == pkgEncodingJSON {
		ct = "application/json"
	} else if sc.PkgPath == pkgEncodingXML {
		ct = "application/xml"
	}
	if ct == "" {
		if inner, ok := sc.RecvExpr.(*ast.CallExpr); ok {
			ct = in.codecContentType(in.p.resolveCall(in.pkg, inner), inner)
		}
	}
	if ct == "" {
		if ident, ok := sc.RecvExpr.(*ast.Ident); ok {
			ct = in.encoderVars[ident.Name]
		}
	}
	if ct == "" {
		ct = in.encodeSchemaContentType(call)
	}
	if ct == "" || len(call.Args) == 0 {
		return nil
	}
	if in.encodeWritesToClientBuffer(call, sc) {
		in.recordBufferEncode(sc, call, ct)
		return nil
	}
	arg := in.resolveValue(call.Args[0])
	tag := tagForContentType(ct)
	body := in.finishBody(&Body{
		ContentType: in.preferredContentType(ct),
		Schema:      in.schemaOfEncodedArg(call.Args[0], ct),
		Example:     in.p.exampleFromExprTag(in.pkg, arg, tag),
	})
	// Mixed writer + buffer destinations: the writer arm is a response, but
	// encoderBufVars is false so the buffer dest would otherwise lose the
	// payload. Record both without committing 200, so a later WriteHeader
	// can still become the buffer-write status.
	if len(in.encoderBufferObjects(sc)) > 0 {
		in.recordBufferEncode(sc, call, ct)
		if body != nil {
			in.emitMixedEncoderWriterBody(body)
		}
		return nil
	}
	return body
}

func (in *inspector) emitMixedEncoderWriterBody(body *Body) {
	if body == nil {
		return
	}
	if in.activeStatus > 0 && in.activeStatus != statusUnknownCommitted && !isInformationalStatus(in.activeStatus) {
		in.attachBodyToStatuses(body, []int{in.activeStatus})
		return
	}
	if len(in.statusChoices) > 0 {
		in.attachBodyToStatuses(body, in.statusChoices)
		return
	}
	if in.sawWrite && in.activeStatus == 0 && len(in.responses) == 0 {
		return
	}
	unknown := in.activeStatus == statusUnknownCommitted
	in.recordResponse(http.StatusOK, markUnknownCodeBody(body, unknown))
}

func (in *inspector) encodeWritesToClientBuffer(_ *ast.CallExpr, sc staticCall) bool {
	if sc.RecvExpr == nil {
		return false
	}
	if inner, ok := sc.RecvExpr.(*ast.CallExpr); ok {
		innerSC := in.p.resolveCall(in.pkg, inner)
		if in.isStdlibNewEncoder(innerSC) && len(inner.Args) > 0 {
			return in.p.isClientBufferExpr(in.pkg, inner.Args[0])
		}
	}
	if ident, ok := unparen(sc.RecvExpr).(*ast.Ident); ok {
		if obj := in.identObject(ident); obj != nil && in.encoderBufVars[obj] {
			return true
		}
	}
	return false
}

func (in *inspector) clearBufferOnCall(sc staticCall, call *ast.CallExpr) bool {
	if sc.RecvExpr == nil {
		return false
	}
	if sc.Name != "Reset" && sc.Name != "Truncate" {
		return false
	}
	if !in.p.isClientBufferExpr(in.pkg, sc.RecvExpr) {
		return false
	}
	obj := in.bufferObject(sc.RecvExpr)
	if obj == nil {
		return false
	}
	switch sc.Name {
	case "Reset":
		in.clearBufferEncodes(obj)
		return true
	case "Truncate":
		if call != nil && len(call.Args) > 0 {
			if n, ok := in.intValue(call.Args[0]); ok && n == 0 {
				in.clearBufferEncodes(obj)
			}
		}
		return true
	}
	return false
}

func (in *inspector) clearBufferEncodes(obj types.Object) {
	if obj == nil || in.bufferEncodeBodies == nil {
		return
	}
	delete(in.bufferEncodeBodies, obj)
}

func (in *inspector) recordBufferAssign(stmt *ast.AssignStmt) {
	if stmt == nil {
		return
	}
	// Snapshot every source against the pre-assignment map, then apply
	// buffer copies and enclosing invalidations left-to-right so
	// h, h.buf = holder{}, other keeps other's payload.
	snap := map[types.Object][]*bufferEncode{}
	rhsAt := func(i int) ast.Expr {
		if len(stmt.Rhs) == 1 {
			return stmt.Rhs[0]
		}
		if i < len(stmt.Rhs) {
			return stmt.Rhs[i]
		}
		return nil
	}
	for i := range stmt.Lhs {
		rhs := rhsAt(i)
		if rhs == nil {
			continue
		}
		src := in.bufferObject(rhs)
		if src == nil {
			continue
		}
		if _, ok := snap[src]; ok {
			continue
		}
		if in.bufferEncodeBodies != nil {
			snap[src] = append([]*bufferEncode(nil), in.bufferEncodeBodies[src]...)
		}
	}
	for i, lhs := range stmt.Lhs {
		rhs := rhsAt(i)
		if in.p.isClientBufferExpr(in.pkg, lhs) {
			obj := in.bufferObject(lhs)
			if obj == nil {
				continue
			}
			var src types.Object
			if rhs != nil {
				src = in.bufferObject(rhs)
			}
			if src != nil {
				if in.bufferEncodeBodies == nil {
					in.bufferEncodeBodies = map[types.Object][]*bufferEncode{}
				}
				in.bufferEncodeBodies[obj] = append([]*bufferEncode(nil), snap[src]...)
				continue
			}
			in.clearBufferEncodes(obj)
			continue
		}
		if rhs != nil && in.sameVarPath(lhs, rhs) {
			continue
		}
		in.invalidateEnclosingFieldBuffers(lhs)
	}
}

func (in *inspector) sameVarPath(a, b ast.Expr) bool {
	if a == nil || b == nil {
		return false
	}
	a, b = unparen(a), unparen(b)
	identA, okA := a.(*ast.Ident)
	identB, okB := b.(*ast.Ident)
	if okA && okB {
		va, oka := in.identObject(identA).(*types.Var)
		vb, okb := in.identObject(identB).(*types.Var)
		return oka && okb && va != nil && va == vb
	}
	ra, pa := in.selectorVarPath(a)
	rb, pb := in.selectorVarPath(b)
	return ra != nil && ra == rb && pa != "" && pa == pb
}

func (in *inspector) invalidateEnclosingFieldBuffers(lhs ast.Expr) {
	if lhs == nil {
		return
	}
	lhs = unparen(lhs)
	if unary, ok := lhs.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		lhs = unparen(unary.X)
	}
	if ident, ok := lhs.(*ast.Ident); ok {
		in.clearFieldBuffersUnder(in.identObject(ident), "")
		return
	}
	root, path := in.selectorVarPath(lhs)
	if root == nil || path == "" {
		return
	}
	in.clearFieldBuffersUnder(root, path)
}

func (in *inspector) clearFieldBuffersUnder(root types.Object, prefix string) {
	if root == nil || in.fieldBufObjs == nil {
		return
	}
	for key, obj := range in.fieldBufObjs {
		if key.root != root {
			continue
		}
		if prefix == "" || key.path == prefix || strings.HasPrefix(key.path, prefix+".") {
			in.clearBufferEncodes(obj)
		}
	}
}

func (in *inspector) recordBufferEncode(sc staticCall, call *ast.CallExpr, ct string) {
	if call == nil || len(call.Args) == 0 {
		return
	}
	objs := in.encoderBufferObjects(sc)
	if len(objs) == 0 {
		return
	}
	if in.bufferEncodeBodies == nil {
		in.bufferEncodeBodies = map[types.Object][]*bufferEncode{}
	}
	arg := in.resolveValue(call.Args[0])
	tag := tagForContentType(ct)
	statuses := in.encodeTimeStatuses()
	be := &bufferEncode{
		ct:          ct,
		argType:     in.p.typeOf(in.pkg, call.Args[0]),
		example:     in.p.exampleFromExprTag(in.pkg, arg, tag),
		statuses:    statuses,
		uncommitted: len(statuses) == 0,
	}
	for _, obj := range objs {
		if obj == nil {
			continue
		}
		in.bufferEncodeBodies[obj] = append(in.bufferEncodeBodies[obj], be)
	}
}

func (in *inspector) encodeTimeStatuses() []int {
	if len(in.statusChoices) > 0 {
		return append([]int(nil), in.statusChoices...)
	}
	if in.activeStatus > 0 && in.activeStatus != statusUnknownCommitted && !isInformationalStatus(in.activeStatus) {
		return []int{in.activeStatus}
	}
	return nil
}

func (in *inspector) encoderBufferObjects(sc staticCall) []types.Object {
	if sc.RecvExpr == nil {
		return nil
	}
	if inner, ok := unparen(sc.RecvExpr).(*ast.CallExpr); ok {
		innerSC := in.p.resolveCall(in.pkg, inner)
		if in.isStdlibNewEncoder(innerSC) && len(inner.Args) > 0 {
			if in.p.isClientBufferExpr(in.pkg, inner.Args[0]) {
				if obj := in.bufferObject(inner.Args[0]); obj != nil {
					return []types.Object{obj}
				}
			}
			return nil
		}
	}
	if ident, ok := unparen(sc.RecvExpr).(*ast.Ident); ok {
		if obj := in.identObject(ident); obj != nil && in.encoderBufObjs != nil {
			return uniqueObjects(in.encoderBufObjs[obj])
		}
	}
	return nil
}

func (in *inspector) updateEncoderBufVar(ident *ast.Ident, rhs ast.Expr) {
	obj := in.identObject(ident)
	if obj == nil {
		return
	}
	if in.encoderBufVars == nil {
		in.encoderBufVars = map[types.Object]bool{}
	}
	if in.encoderBufObjs == nil {
		in.encoderBufObjs = map[types.Object][]types.Object{}
	}
	isEnc, isBuf, bufObjs := in.rhsEncoderBuffer(rhs)
	if !isEnc {
		return
	}
	if isBuf {
		in.encoderBufVars[obj] = true
	} else {
		delete(in.encoderBufVars, obj)
	}
	bufObjs = uniqueObjects(bufObjs)
	if len(bufObjs) > 0 {
		in.encoderBufObjs[obj] = bufObjs
	} else {
		delete(in.encoderBufObjs, obj)
	}
}

func (in *inspector) isStdlibNewEncoder(sc staticCall) bool {
	if sc.Name != "NewEncoder" {
		return false
	}
	switch sc.PkgPath {
	case pkgEncodingJSON, pkgEncodingXML:
		return true
	case "":
		return in.pkg == nil || in.pkg.TypesInfo == nil
	}
	return false
}

func (in *inspector) rhsEncoderBuffer(rhs ast.Expr) (isEnc, isBuf bool, bufObjs []types.Object) {
	rhs = unparen(rhs)
	if call, ok := rhs.(*ast.CallExpr); ok {
		sc := in.p.resolveCall(in.pkg, call)
		if in.isStdlibNewEncoder(sc) {
			if len(call.Args) > 0 && in.p.isClientBufferExpr(in.pkg, call.Args[0]) {
				if obj := in.bufferObject(call.Args[0]); obj != nil {
					return true, true, []types.Object{obj}
				}
				return true, true, nil
			}
			return true, false, nil
		}
	}
	if ident, ok := rhs.(*ast.Ident); ok {
		other := in.identObject(ident)
		var dests []types.Object
		if other != nil && in.encoderBufObjs != nil {
			dests = append([]types.Object(nil), in.encoderBufObjs[other]...)
		}
		if other != nil && in.encoderBufVars[other] {
			return true, true, dests
		}
		if in.encoderVars[ident.Name] != "" {
			return true, false, dests
		}
		if len(dests) > 0 {
			return true, false, dests
		}
	}
	return false, false, nil
}

func (in *inspector) identObject(ident *ast.Ident) types.Object {
	if ident == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	return in.pkg.TypesInfo.ObjectOf(ident)
}

func (in *inspector) bufferObject(expr ast.Expr) types.Object {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return in.identObject(ident)
	}
	return in.fieldBufferObject(expr)
}

func (in *inspector) fieldBufferObject(expr ast.Expr) types.Object {
	root, path := in.selectorVarPath(expr)
	if root == nil || path == "" {
		return nil
	}
	if in.fieldBufObjs == nil {
		in.fieldBufObjs = map[bufferFieldKey]types.Object{}
	}
	key := bufferFieldKey{root: root, path: path}
	if obj, ok := in.fieldBufObjs[key]; ok {
		return obj
	}
	obj := types.NewVar(token.NoPos, root.Pkg(), root.Name()+"."+path, root.Type())
	in.fieldBufObjs[key] = obj
	return obj
}

func (in *inspector) selectorVarPath(expr ast.Expr) (types.Object, string) {
	expr = unparen(expr)
	var fields []string
	for expr != nil {
		switch e := expr.(type) {
		case *ast.SelectorExpr:
			if e.Sel == nil {
				return nil, ""
			}
			if names := in.selectionFieldNames(e); len(names) > 0 {
				fields = append(names, fields...)
			} else {
				fields = append([]string{e.Sel.Name}, fields...)
			}
			expr = unparen(e.X)
		case *ast.StarExpr:
			expr = unparen(e.X)
		case *ast.ParenExpr:
			expr = unparen(e.X)
		default:
			ident, ok := expr.(*ast.Ident)
			if !ok || len(fields) == 0 {
				return nil, ""
			}
			obj := in.identObject(ident)
			if _, ok := obj.(*types.Var); !ok {
				return nil, ""
			}
			return obj, strings.Join(fields, ".")
		}
	}
	return nil, ""
}

func (in *inspector) selectionFieldNames(e *ast.SelectorExpr) []string {
	if e == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	sel, ok := in.pkg.TypesInfo.Selections[e]
	if !ok || sel == nil || sel.Kind() != types.FieldVal {
		return nil
	}
	idx := sel.Index()
	if len(idx) <= 1 {
		return nil
	}
	t := sel.Recv()
	if t == nil {
		return nil
	}
	names := make([]string, 0, len(idx))
	for _, i := range idx {
		t = deref(types.Unalias(t))
		if t == nil {
			return nil
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok || i < 0 || i >= st.NumFields() {
			return nil
		}
		f := st.Field(i)
		if f == nil {
			return nil
		}
		names = append(names, f.Name())
		t = f.Type()
	}
	return names
}

func (in *inspector) emitUncommittedBufferBody(body *Body) {
	if body == nil {
		return
	}
	if in.activeStatus > 0 && in.activeStatus != statusUnknownCommitted && !isInformationalStatus(in.activeStatus) {
		in.attachBodyToStatuses(body, []int{in.activeStatus})
		return
	}
	if len(in.statusChoices) > 0 {
		in.attachBodyToStatuses(body, in.statusChoices)
		return
	}
	// Inherited unknown WriteHeader from the caller (inspectResolved
	// seeded sawWrite without a concrete code). Inventing 200 here
	// would let a buffered error helper after WriteHeader(code) steal
	// a later success 200 via mergeBody. Sibling-arm 202 isolation
	// still records the 202, so len(responses) > 0 and this is skipped.
	if in.sawWrite && in.activeStatus == 0 && len(in.responses) == 0 {
		return
	}
	// Implicit 200. Do not attach to a 2xx recorded on a sibling arm
	// (WriteHeader(202) joined with an uncommitted else). Commit 200
	// so a later WriteHeader cannot take over this payload.
	in.addResponse(http.StatusOK, body)
}

func (in *inspector) bodyFromBufferWrite(expr ast.Expr) *Body {
	obj := in.writtenBufferObject(expr)
	if obj == nil || in.bufferEncodeBodies == nil {
		return nil
	}
	list := in.bufferEncodeBodies[obj]
	if len(list) == 0 {
		return nil
	}
	be := list[len(list)-1]
	if be == nil {
		return nil
	}
	return in.finishBody(&Body{
		ContentType: in.preferredContentType(be.ct),
		Schema:      in.schemaOfEncodedType(be.argType, be.ct),
		Example:     be.example,
	})
}

func (in *inspector) emitBufferWrite(expr ast.Expr) bool {
	obj := in.writtenBufferObject(expr)
	if obj == nil || in.bufferEncodeBodies == nil {
		return false
	}
	list := in.bufferEncodeBodies[obj]
	if len(list) == 0 {
		return false
	}
	for _, be := range list {
		if be == nil {
			continue
		}
		body := in.finishBody(&Body{
			ContentType: in.preferredContentType(be.ct),
			Schema:      in.schemaOfEncodedType(be.argType, be.ct),
			Example:     be.example,
		})
		if len(be.statuses) > 0 {
			in.attachBodyToStatuses(body, be.statuses)
		} else if be.uncommitted {
			in.emitUncommittedBufferBody(body)
		} else {
			in.emitWriterBody(body)
		}
	}
	return true
}

func (in *inspector) attachBodyToStatuses(body *Body, codes []int) {
	if body == nil {
		return
	}
	for _, code := range codes {
		if code <= 0 {
			continue
		}
		found := false
		for i := range in.responses {
			if in.responses[i].Status == code {
				in.responses[i].Body = in.attachMergedBody(in.responses[i].Body, body)
				found = true
				break
			}
		}
		if !found {
			in.recordResponse(code, body)
		}
	}
	in.sawWrite = true
	in.sawBody = true
}

func (in *inspector) writtenBufferObject(expr ast.Expr) types.Object {
	expr = unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok {
		sc := in.p.resolveCall(in.pkg, call)
		if (sc.Name == "Bytes" || sc.Name == "String") && sc.RecvExpr != nil {
			return in.bufferObject(sc.RecvExpr)
		}
		if _, ok := unparen(call.Fun).(*ast.ArrayType); ok && len(call.Args) == 1 {
			return in.writtenBufferObject(call.Args[0])
		}
	}
	return in.bufferObject(expr)
}

func (in *inspector) emitWriterBody(body *Body) {
	if !in.sawWrite {
		in.addResponse(http.StatusOK, body)
	} else if body != nil {
		in.attachBody(body)
	}
	in.ginHTTPWrite()
}

func (p *Program) isClientBufferExpr(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if isClientBufferType(p.typeOf(pkg, expr)) {
		return true
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		if isClientBufferType(p.typeOf(pkg, call)) {
			return true
		}
		sc := p.resolveCall(pkg, call)
		if sc.PkgPath == "bytes" {
			switch sc.Name {
			case "NewBuffer", "NewBufferString":
				return true
			}
		}
	}
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		if t.Sel == nil {
			return false
		}
		switch t.Sel.Name {
		case "Buffer":
			return p.isPkgName(pkg, t.X, "bytes")
		case "Builder":
			return p.isPkgName(pkg, t.X, "strings")
		}
	case *ast.CompositeLit:
		return p.isClientBufferExpr(pkg, t.Type)
	}
	return false
}

func isClientBufferType(t types.Type) bool {
	if t == nil {
		return false
	}
	path, name := typePkgPath(t), typeName(t)
	if path == "bytes" && name == "Buffer" {
		return true
	}
	return path == "strings" && name == "Builder"
}

func (in *inspector) finishBody(body *Body) *Body {
	if body == nil {
		return nil
	}
	if !exampleMatches(body.Example, body.Schema, in.schemas) {
		body.Example = nil
	}
	return body
}

func (in *inspector) resolveValue(expr ast.Expr) ast.Expr {
	ident, ok := expr.(*ast.Ident)
	if !ok || in.valueVars == nil {
		return expr
	}
	if alt, ok := in.valueVars[ident.Name]; ok && alt != nil {
		return alt
	}
	return expr
}

func (in *inspector) encodeSchemaContentType(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	inner, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return ""
	}
	return in.codecContentType(in.p.resolveCall(in.pkg, inner), inner)
}

func (in *inspector) bodyFromMarshal(call *ast.CallExpr, sc staticCall) *Body {
	ct := in.codecContentType(sc, call)
	if ct == "" || len(call.Args) == 0 {
		return nil
	}
	arg := call.Args[0]
	return in.finishBody(&Body{
		ContentType: ct,
		Schema:      in.schemaOfEncodedArg(arg, ct),
		Example:     in.p.exampleFromExprTag(in.pkg, in.resolveValue(arg), tagForContentType(ct)),
	})
}

func (in *inspector) codecContentType(sc staticCall, call *ast.CallExpr) string {
	switch sc.PkgPath {
	case pkgEncodingJSON:
		return "application/json"
	case pkgEncodingXML:
		return "application/xml"
	}
	fun := call.Fun
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if in.p.isPkgName(in.pkg, sel.X, pkgEncodingJSON) {
			return "application/json"
		}
		if in.p.isPkgName(in.pkg, sel.X, pkgEncodingXML) {
			return "application/xml"
		}
		if ident, ok := sel.X.(*ast.Ident); ok {
			switch ident.Name {
			case "json":
				return "application/json"
			case "xml":
				return "application/xml"
			}
		}
	}
	return ""
}

func (in *inspector) decodeSchema(call *ast.CallExpr) (contentType string, schema *Schema) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	inner, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	contentType = in.codecContentType(in.p.resolveCall(in.pkg, inner), inner)
	if contentType == "" || len(call.Args) == 0 {
		return contentType, nil
	}
	if len(inner.Args) < 1 || !in.isBodyReaderExpr(inner.Args[0]) {
		return "", nil
	}
	return contentType, in.schemaOfBodyTarget(call.Args[0], codecTag(contentType))
}

func (in *inspector) bodyFromWriteArg(arg ast.Expr) *Body {
	if ident, ok := arg.(*ast.Ident); ok {
		if body, ok := in.marshalVars[ident.Name]; ok && body != nil {
			cp := *body
			cp.ContentType = in.preferredContentType(cp.ContentType)
			return &cp
		}
	}
	if body := in.bodyFromBufferWrite(arg); body != nil {
		return body
	}
	ex := in.p.exampleFromExpr(in.pkg, arg)
	if s, ok := ex.(string); ok && s != "" {
		ct := in.preferredContentType(guessContentType(s))
		sch := &Schema{Type: "string"}
		if ct == "application/json" || ct == "application/xml" {
			sch = &Schema{Type: "object"}
		}
		return in.finishBody(&Body{ContentType: ct, Schema: sch, Example: s})
	}
	if ct := in.headerContentType(); ct != "" {
		return &Body{ContentType: ct, Schema: &Schema{Type: "string"}}
	}
	return nil
}

func (in *inspector) bodyFromPrint(sc staticCall) *Body {
	var ex any
	if sc.Name == "Fprint" || sc.Name == "Fprintln" {
		if len(sc.Args) >= 2 {
			ex = in.p.exampleFromExpr(in.pkg, sc.Args[1])
		}
	} else if sc.Name == "Fprintf" && len(sc.Args) >= 2 {
		if format, ok := in.p.stringValue(in.pkg, sc.Args[1]); ok && !strings.Contains(format, "%") {
			ex = format
		}
	}
	return in.finishBody(&Body{
		ContentType: in.preferredContentType("text/plain"),
		Schema:      &Schema{Type: "string"},
		Example:     ex,
	})
}

func (in *inspector) headerContentType() string {
	for _, h := range in.headers {
		if strings.EqualFold(h.Name, "Content-Type") && h.Description != "" {
			return normalizeContentType(h.Description)
		}
	}
	return ""
}

func (in *inspector) preferredContentType(fallback string) string {
	if ct := in.headerContentType(); ct != "" {
		return ct
	}
	return fallback
}

func tagForContentType(ct string) string {
	if strings.Contains(ct, "xml") {
		return "xml"
	}
	return "json"
}

func nonempty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (in *inspector) addHeader(key, value string) {
	in.addHeaderAt(key, value, false)
}

func (in *inspector) setHeader(key, value string) {
	in.addHeaderAt(key, value, true)
}

func (in *inspector) addHeaderAt(key, value string, replace bool) {
	key = http.CanonicalHeaderKey(key)
	if key == "" {
		return
	}
	for i, h := range in.headers {
		if strings.EqualFold(h.Name, key) {
			if value != "" && (replace || h.Description == "") {
				in.headers[i].Description = value
			}
			return
		}
	}
	in.headers = append(in.headers, Header{
		Name:        key,
		Description: value,
		Schema:      &Schema{Type: "string"},
	})
}

func (in *inspector) snapshotHeaders() []Header {
	return cloneHeaders(in.headers)
}

func (in *inspector) restoreHeaders(h []Header) {
	in.headers = cloneHeaders(h)
}

func cloneHeaders(h []Header) []Header {
	if len(h) == 0 {
		return nil
	}
	out := make([]Header, len(h))
	copy(out, h)
	return out
}

// joinHeaders unions response headers from continuing control-flow arms.
// A header set on any continuing arm is kept; descriptions fill in when
// one arm observed a value and the other did not.
func joinHeaders(a, b []Header) []Header {
	if len(a) == 0 {
		return cloneHeaders(b)
	}
	if len(b) == 0 {
		return cloneHeaders(a)
	}
	out := cloneHeaders(a)
	seen := make(map[string]int, len(out))
	for i, h := range out {
		seen[strings.ToLower(h.Name)] = i
	}
	for _, h := range b {
		key := strings.ToLower(h.Name)
		if i, ok := seen[key]; ok {
			if out[i].Description == "" && h.Description != "" {
				out[i].Description = h.Description
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, h)
	}
	return out
}

// joinBranchHeaders is the header analogue of if-statement status joining:
// a returning arm does not contribute headers to statements after the if.
func joinBranchHeaders(bodyUnreach, elseUnreach, hasElse bool, before, body, elseHdr []Header) []Header {
	if !hasElse {
		if bodyUnreach {
			return cloneHeaders(before)
		}
		return joinHeaders(body, before)
	}
	switch {
	case bodyUnreach && elseUnreach:
		return cloneHeaders(before)
	case bodyUnreach:
		return cloneHeaders(elseHdr)
	case elseUnreach:
		return cloneHeaders(body)
	default:
		return joinHeaders(body, elseHdr)
	}
}

func joinLoopHeaders(before, body []Header, bodyUnreach bool, brk breakTarget) []Header {
	out := cloneHeaders(before)
	if !bodyUnreach {
		out = joinHeaders(out, body)
	}
	if brk.breakSet {
		out = joinHeaders(out, brk.breakHdr)
	}
	if brk.continueSet {
		out = joinHeaders(out, brk.continueHdr)
	}
	return out
}

// joinLoopSawBody is true only when every path that can leave the loop
// already wrote a response body: zero iterations, normal completion, and
// reachable breaks. Mixed written and unwritten exits stay unwritten so a
// later write is an exclusive alternative.
func joinLoopSawBody(bodyBefore, bodyWrote bool, bodyUnreach bool, brk breakTarget) bool {
	all := bodyBefore
	if !bodyUnreach {
		all = all && bodyWrote
	}
	if brk.breakSet {
		all = all && brk.breakBody
	}
	return all
}

// loopBackedgeHeaders is the header state a later iteration can start with:
// headers at a normal body completion, plus headers at continue.
func loopBackedgeHeaders(body []Header, bodyUnreach bool, brk breakTarget) []Header {
	var out []Header
	if !bodyUnreach {
		out = cloneHeaders(body)
	}
	if brk.continueSet {
		out = joinHeaders(out, brk.continueHdr)
	}
	return out
}

func (in *inspector) finishLoopHeaders(hdrBefore, hdrBody []Header, bodyUnreach bool, brk breakTarget, touched map[int]bool) {
	in.joinResponseHeadersTouched(touched, loopBackedgeHeaders(hdrBody, bodyUnreach, brk))
	in.restoreHeaders(joinLoopHeaders(hdrBefore, hdrBody, bodyUnreach, brk))
}

func (in *inspector) joinResponseHeadersTouched(touched map[int]bool, extra []Header) {
	if len(extra) == 0 || len(touched) == 0 {
		return
	}
	for i := range in.responses {
		if touched[i] {
			in.responses[i].Headers = joinHeaders(in.responses[i].Headers, extra)
		}
	}
}

func (in *inspector) pushLoopRespTouch() map[int]bool {
	m := make(map[int]bool)
	in.loopRespTouch = append(in.loopRespTouch, m)
	return m
}

func (in *inspector) popLoopRespTouch() {
	n := len(in.loopRespTouch)
	if n == 0 {
		return
	}
	in.loopRespTouch = in.loopRespTouch[:n-1]
}

func (in *inspector) noteLoopResponseIndex(code int) {
	if len(in.loopRespTouch) == 0 {
		return
	}
	idx := -1
	for i, r := range in.responses {
		if r.Status == code {
			idx = i
		}
	}
	if idx < 0 {
		return
	}
	for _, m := range in.loopRespTouch {
		m[idx] = true
	}
}

func accumulateContinuingHeaders(acc []Header, valid *bool, unreach bool, hdr []Header) []Header {
	if unreach {
		return acc
	}
	if !*valid {
		*valid = true
		return cloneHeaders(hdr)
	}
	return joinHeaders(acc, hdr)
}

func (in *inspector) addResponse(code int, body *Body) {
	if isInformationalStatus(code) {
		// Informational responses do not commit the final status.
		in.recordResponse(code, body)
		return
	}
	if in.finalStatusCommitted() {
		// net/http ignores a superfluous WriteHeader after the final status
		// was committed; keep the first committed status. The occurrence is
		// still recorded, but a body passed here belongs to the committed status.
		in.sawWrite = true
		in.recordResponse(code, nil)
		if body != nil {
			in.attachBody(body)
		}
		return
	}
	in.sawWrite = true
	in.activeStatus = code
	in.statusChoices = nil
	in.mustWrite = true
	in.recordResponse(code, body)
	in.attachGinBindShadowBody(body)
}

// addStatusCodes records the status codes of one WriteHeader-like call. Several
// codes are alternatives of that single call (a status argument with several
// possible values), not successive writes, so they are all recorded. When the
// path already committed a final status, net/http ignores the call; a body is
// then attached to the committed status.
func (in *inspector) addStatusCodes(codes []int, body *Body) {
	if in.finalStatusCommitted() {
		for _, code := range codes {
			if code > 0 {
				in.recordResponse(code, nil)
			}
		}
		if body != nil {
			in.sawWrite = true
			in.attachBody(body)
		}
		return
	}
	var finals []int
	for _, code := range codes {
		if code <= 0 {
			continue
		}
		in.recordResponse(code, body)
		if !isInformationalStatus(code) && !containsInt(finals, code) {
			finals = append(finals, code)
		}
	}
	if len(finals) == 0 {
		in.attachGinBindShadowBody(body)
		return
	}
	in.sawWrite = true
	in.mustWrite = true
	if len(finals) == 1 {
		in.activeStatus = finals[0]
		in.statusChoices = nil
		in.attachGinBindShadowBody(body)
		return
	}
	sort.Ints(finals)
	in.activeStatus = 0
	in.statusChoices = finals
	in.attachGinBindShadowBody(body)
}

// finalStatusCommitted reports whether this path already committed a final
// status (including an unresolved one or differing branch statuses).
func (in *inspector) finalStatusCommitted() bool {
	if len(in.statusChoices) > 0 {
		return true
	}
	if in.activeStatus == statusUnknownCommitted {
		return true
	}
	return in.activeStatus > 0 && !isInformationalStatus(in.activeStatus)
}

// noteUnresolvedStatusWrite records a WriteHeader/http.Error whose code cannot
// be resolved. net/http keeps the first committed final status, so a later
// unresolved call must not replace activeStatus or statusChoices; attachBody
// would then put the body on the wrong response. When nothing is committed yet,
// the unknown sentinel still applies (same-function Encode attaches to 200).
func (in *inspector) noteUnresolvedStatusWrite() {
	in.pendingZeroOK = false
	in.unknownStatus = true
	in.sawWrite = true
	in.mustWrite = true
	in.ginHTTPWrite()
	if !in.finalStatusCommitted() {
		in.activeStatus = statusUnknownCommitted
	}
}

func (in *inspector) recordResponse(code int, body *Body) {
	in.pendingZeroOK = false
	if body != nil && body.ContentType != "" {
		body.ContentType = normalizeContentType(body.ContentType)
	}
	if body != nil {
		in.sawBody = true
	}
	// Path-local copy: branch walkers snapshot/restore in.headers so a
	// Set on one arm is not attached to statuses written on other arms.
	headers := append([]Header(nil), in.headers...)
	if body != nil && body.ContentType != "" {
		hasCT := false
		for _, h := range headers {
			if strings.EqualFold(h.Name, "Content-Type") {
				hasCT = true
				break
			}
		}
		if !hasCT {
			headers = append(headers, Header{
				Name:        "Content-Type",
				Description: body.ContentType,
				Schema:      &Schema{Type: "string"},
			})
		}
	}
	resp := Response{
		Status:      code,
		Description: statusText(code),
		Headers:     headers,
		Body:        body,
	}
	in.responses = mergeResponses(in.responses, []Response{resp}, in.schemas)
	in.noteLoopResponseIndex(code)
	in.noteOnPathAuthGate(code)
}

func markUnknownCodeBody(body *Body, unknown bool) *Body {
	if body == nil || !unknown {
		return body
	}
	cp := *body
	cp.fromUnknownCode = true
	return &cp
}

func (in *inspector) attachBody(body *Body) {
	if body == nil {
		return
	}
	defer in.attachGinBindShadowBody(body)
	if len(in.statusChoices) > 0 {
		// Branches committed different final statuses; the body is written
		// under whichever of them the request committed.
		for _, code := range in.statusChoices {
			found := false
			for i := range in.responses {
				if in.responses[i].Status == code {
					in.responses[i].Body = in.attachMergedBody(in.responses[i].Body, body)
					found = true
					break
				}
			}
			if !found {
				in.recordResponse(code, body)
			}
		}
		in.sawWrite = true
		in.sawBody = true
		return
	}
	if len(in.responses) == 0 {
		if in.activeStatus > 0 && !isInformationalStatus(in.activeStatus) {
			in.recordResponse(in.activeStatus, body)
			return
		}
		if in.sawWrite && in.activeStatus == 0 {
			// Inherited unknown WriteHeader from the caller (inspectResolved
			// seeded sawWrite without a concrete code). Inventing 200 here
			// would let encodeError after ErrorResponseStatus(w, status, err)
			// steal a later success 200 via mergeBody.
			return
		}
		// No status yet, or unknown WriteHeader in this same function
		// (activeStatus == statusUnknownCommitted): attach to implicit 200
		// like master (writeStatusResponse(w, code, Status)). Marked so a
		// later known-status 200 (writeJSON(w, StatusOK, Success)) wins.
		in.sawWrite = true
		in.mustWrite = true
		unknown := in.activeStatus == statusUnknownCommitted
		if !unknown {
			in.activeStatus = http.StatusOK
		}
		in.recordResponse(http.StatusOK, markUnknownCodeBody(body, unknown))
		return
	}
	idx := len(in.responses) - 1
	if in.activeStatus > 0 && !isInformationalStatus(in.activeStatus) {
		found := false
		for i := len(in.responses) - 1; i >= 0; i-- {
			if in.responses[i].Status == in.activeStatus {
				idx = i
				found = true
				break
			}
		}
		if !found {
			// The committed status was recorded elsewhere (e.g. inherited from
			// the caller); attach the body to it rather than to a superfluous
			// later WriteHeader occurrence.
			in.recordResponse(in.activeStatus, body)
			return
		}
	} else {
		for i := len(in.responses) - 1; i >= 0; i-- {
			if in.responses[i].Status >= 200 && in.responses[i].Status < 300 {
				idx = i
				break
			}
		}
	}
	if !(in.responses[idx].Status >= 200 && in.responses[idx].Status < 300) && !(in.activeStatus > 0 && !isInformationalStatus(in.activeStatus) && in.responses[idx].Status == in.activeStatus) {
		onlyInfo := true
		for _, r := range in.responses {
			if !isInformationalStatus(r.Status) {
				onlyInfo = false
				break
			}
		}
		if onlyInfo {
			in.sawWrite = true
			in.mustWrite = true
			unknown := in.activeStatus == statusUnknownCommitted
			if !unknown {
				in.activeStatus = http.StatusOK
			}
			in.recordResponse(http.StatusOK, markUnknownCodeBody(body, unknown))
			return
		}
	}
	in.responses[idx].Body = in.attachMergedBody(in.responses[idx].Body, body)
	in.sawBody = true
}

// attachGinBindShadowBody copies a later write onto the 400 that Gin already
// committed when Bind failed and the handler ignored the error.
func (in *inspector) attachGinBindShadowBody(body *Body) {
	if in == nil || !in.ginBindShadow400 || body == nil {
		return
	}
	found := false
	for i := range in.responses {
		if in.responses[i].Status != http.StatusBadRequest {
			continue
		}
		in.responses[i].Body = in.attachMergedBody(in.responses[i].Body, body)
		in.sawBody = true
		if body.ContentType != "" {
			ct := normalizeContentType(body.ContentType)
			hasCT := false
			for _, h := range in.responses[i].Headers {
				if strings.EqualFold(h.Name, "Content-Type") {
					hasCT = true
					break
				}
			}
			if !hasCT {
				in.responses[i].Headers = append(in.responses[i].Headers, Header{
					Name:        "Content-Type",
					Description: ct,
					Schema:      &Schema{Type: "string"},
				})
			}
		}
		found = true
		break
	}
	if !found {
		in.recordResponse(http.StatusBadRequest, body)
	}
}

// attachMergedBody attaches a later write to a status already recorded.
// A write on a path that already produced a body continues that
// representation. A path that has not written a body is an exclusive
// branch and keeps each content type with its own schema.
func (in *inspector) attachMergedBody(dst, src *Body) *Body {
	if in.sawBody {
		return continueCommittedBody(dst, src, in.schemas)
	}
	return mergeBody(dst, src, in.schemas)
}

// continueCommittedBody attaches a later write on the same path to the
// representation that is active on that path (matching content type,
// including an alternate). Bodies recorded on completed paths are left
// unchanged. Exclusive branches use mergeBody so each content type keeps
// its own schema.
func continueCommittedBody(dst, src *Body, schemas map[string]*Schema) *Body {
	if src == nil {
		return finishMergedBody(dst, schemas)
	}
	if dst == nil {
		cp := *src
		return finishMergedBody(&cp, schemas)
	}
	if dst.ContentType == "" {
		dst.ContentType = src.ContentType
		mergeSameTypeResponseBody(dst, src, schemas)
		return finishMergedBody(dst, schemas)
	}
	srcCT := normalizeContentType(src.ContentType)
	if srcCT == "" || normalizeContentType(dst.ContentType) == srcCT {
		mergeSameTypeResponseBody(dst, src, schemas)
		return finishMergedBody(dst, schemas)
	}
	for i, alt := range dst.Alternates {
		if alt == nil {
			continue
		}
		if normalizeContentType(alt.ContentType) == srcCT {
			mergeSameTypeResponseBody(dst.Alternates[i], src, schemas)
			return finishMergedBody(dst, schemas)
		}
	}
	mergeSameTypeResponseBody(dst, src, schemas)
	return finishMergedBody(dst, schemas)
}

func mergeBody(dst, src *Body, schemas map[string]*Schema) *Body {
	if src == nil {
		return finishMergedBody(dst, schemas)
	}
	if dst == nil {
		cp := *src
		return finishMergedBody(&cp, schemas)
	}
	if dst == src {
		return finishMergedBody(dst, schemas)
	}
	mergeBodyPart(dst, src, schemas)
	for _, alt := range src.Alternates {
		mergeBodyPart(dst, alt, schemas)
	}
	return finishMergedBody(dst, schemas)
}

func mergeBodyPart(dst, part *Body, schemas map[string]*Schema) {
	if dst == nil || part == nil {
		return
	}
	dstCT := normalizeContentType(dst.ContentType)
	partCT := normalizeContentType(part.ContentType)
	if dstCT == "" || partCT == "" || dstCT == partCT {
		if dst.ContentType == "" {
			dst.ContentType = part.ContentType
		}
		mergeSameTypeResponseBody(dst, part, schemas)
		return
	}
	for i, alt := range dst.Alternates {
		if alt == nil {
			continue
		}
		altCT := normalizeContentType(alt.ContentType)
		if altCT != partCT && altCT != "" {
			continue
		}
		if alt.ContentType == "" {
			dst.Alternates[i].ContentType = part.ContentType
		}
		mergeSameTypeResponseBody(dst.Alternates[i], part, schemas)
		if part.Required {
			dst.Required = true
		}
		return
	}
	cp := *part
	cp.Alternates = nil
	dst.Alternates = append(dst.Alternates, finishMergedBody(&cp, schemas))
	if part.Required {
		dst.Required = true
	}
}

func mergeSameTypeResponseBody(dst, src *Body, schemas map[string]*Schema) {
	if src != nil && dst.fromUnknownCode && !src.fromUnknownCode {
		dst.Schema = src.Schema
		dst.fromUnknownCode = false
	} else if src != nil && src.fromUnknownCode && !dst.fromUnknownCode {
		// Known-status body already on dst; keep it.
	} else if dst.Schema == nil || (dst.Schema.Type == "string" && src.Schema != nil && src.Schema.Type != "string") {
		dst.Schema = src.Schema
	}
	if src != nil && !src.fromUnknownCode {
		dst.fromUnknownCode = false
	}
	ex := dst.Example
	if ex != nil && !exampleMatches(ex, dst.Schema, schemas) {
		ex = nil
	}
	if ex == nil && src.Example != nil && exampleMatches(src.Example, dst.Schema, schemas) {
		ex = src.Example
	}
	dst.Example = ex
	if src.Required {
		dst.Required = true
	}
}

func finishMergedBody(body *Body, schemas map[string]*Schema) *Body {
	if body == nil {
		return nil
	}
	if !exampleMatches(body.Example, body.Schema, schemas) {
		body.Example = nil
	}
	return body
}

func (in *inspector) isWriterRecv(expr ast.Expr) bool {
	if identName(expr) == in.wName {
		return true
	}
	return in.isHTTPContextWriterExpr(expr)
}

// helperRejectNotOnLiveWriter reports whether h takes a ResponseWriter or
// gin.Context parameter that this call does not bind to the live writer.
// Capturing helpers with no writer parameter are left alone.
func (in *inspector) helperRejectNotOnLiveWriter(call *ast.CallExpr, h resolvedHandler) bool {
	if call == nil || h.fn == nil {
		return false
	}
	params := astParamObjects(h.pkg, h.fn)
	args := call.Args
	offset := in.methodExprArgOffset(call)
	if offset > 0 && offset <= len(args) {
		args = args[offset:]
	}
	hasWriterParam := false
	writerLive := false
	for i, obj := range params {
		if obj == nil || !isLiveWriterType(obj.Type()) {
			continue
		}
		hasWriterParam = true
		if i < len(args) && in.isLiveWriterExpr(args[i]) {
			writerLive = true
		}
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && in.isLiveWriterExpr(sel.X) {
		writerLive = true
	}
	if !hasWriterParam {
		return false
	}
	return !writerLive
}

func (in *inspector) isLiveWriterExpr(expr ast.Expr) bool {
	if !in.isLiveWriterExprAt(expr, map[types.Object]bool{}, 0) {
		return false
	}
	return in.p.writeHeaderHitsLiveWriter(in.pkg, in.p.typeOf(in.pkg, expr))
}

func (in *inspector) isLiveWriterExprAt(expr ast.Expr, seen map[types.Object]bool, depth int) bool {
	if in == nil || expr == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if in.isWriterRecv(expr) || in.isGinContext(expr) {
		return true
	}
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.isLiveWriterExprAt(star.X, seen, depth+1)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		return in.isLiveWriterExprAt(unary.X, seen, depth+1)
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return in.p.compositeLitHasLiveEmbeddedWriter(in.pkg, lit, func(e ast.Expr) bool {
			return in.isLiveWriterExprAt(e, seen, depth+1)
		})
	}
	obj := in.p.objectOf(in.pkg, expr)
	if obj == nil {
		return false
	}
	if seen[obj] {
		return false
	}
	seen[obj] = true
	init, ok := in.p.varInitAt(obj, expr.Pos())
	if !ok || init == nil || init == expr {
		return false
	}
	// Capture visit state before walking the latest initializer so each
	// earlier initializer is checked with an independent copy. Resolving
	// the latest alias (rw = out) must not make the earlier rw := out
	// look like a cycle.
	baseSeen := cloneObjBoolMap(seen)
	if !in.isLiveWriterExprAt(init, seen, depth+1) {
		return false
	}
	// Latest initializer may sit on one branch of an if/else while another
	// branch assigns a private writer. Treat the alias as not live so the
	// inspector agrees with sequential joinLiveWriterIf. An unconditional
	// assignment after those branches supersedes them, including when a
	// later branch assigns the live writer again.
	if !in.p.exprAssignedInIf(in.pkg, init) {
		return true
	}
	okSoFar := true
	for _, prev := range in.p.varInitExprsBefore(obj, expr.Pos()) {
		if prev == nil || prev == init {
			continue
		}
		branchSeen := cloneObjBoolMap(baseSeen)
		live := in.isLiveWriterExprAt(prev, branchSeen, depth+1)
		if !in.p.exprAssignedInIf(in.pkg, prev) {
			okSoFar = live
			continue
		}
		if !live {
			okSoFar = false
		}
	}
	return okSoFar
}

func (p *Program) exprAssignedInIf(pkg *packages.Package, expr ast.Expr) bool {
	if p == nil || pkg == nil || expr == nil || !expr.Pos().IsValid() {
		return false
	}
	fn := enclosingFunc(pkg, expr.Pos())
	body := funcBodyOf(fn)
	if body == nil {
		return false
	}
	pos := expr.Pos()
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		ifs, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if stmtContainsPos(ifs.Body, pos) || stmtContainsPos(ifs.Else, pos) {
			found = true
			return false
		}
		return true
	})
	return found
}

func stmtContainsPos(stmt ast.Stmt, pos token.Pos) bool {
	if stmt == nil || !pos.IsValid() {
		return false
	}
	return stmt.Pos() <= pos && pos < stmt.End()
}

func (in *inspector) isRequestIdent(expr ast.Expr) bool {
	if in.isTrackedRequest(expr) {
		return true
	}
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Request" && in.isGinContext(sel.X)
}

func (in *inspector) isHeaderSet(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	// w.Header().Set
	if inner, ok := sel.X.(*ast.CallExpr); ok {
		innerSel, ok := inner.Fun.(*ast.SelectorExpr)
		if ok && innerSel.Sel.Name == "Header" && (in.isWriterRecv(innerSel.X) || in.isWrappedLiveWriter(innerSel.X)) {
			return true
		}
	}
	return false
}

func (in *inspector) isRequestHeader(expr ast.Expr) bool {
	// r.Header or gin c.Request.Header
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Header" {
		return false
	}
	if in.isTrackedRequest(sel.X) {
		return true
	}
	reqSel, ok := unparen(sel.X).(*ast.SelectorExpr)
	return ok && reqSel.Sel.Name == "Request" && in.isGinContext(reqSel.X)
}

func (in *inspector) isRequestQuery(expr ast.Expr) bool {
	// r.URL.Query(), tracked u.Query(), or gin c.Request.URL.Query()
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Query" {
		return false
	}
	return in.isTrackedURL(unparen(sel.X))
}

func (in *inspector) observeMethodCompare(e *ast.BinaryExpr) {
	if e.Op != token.EQL {
		return
	}
	check := func(x, y ast.Expr) {
		if !in.isRequestMethod(x) {
			return
		}
		if m, ok := in.p.methodValue(in.pkg, y); ok && isHTTPMethod(m) {
			in.methods = append(in.methods, m)
		}
	}
	check(e.X, e.Y)
	check(e.Y, e.X)
}

func (in *inspector) isMethodSwitch(s *ast.SwitchStmt) bool {
	if in.isRequestMethod(s.Tag) {
		return true
	}
	if s.Init == nil || s.Tag == nil {
		return false
	}
	as, ok := s.Init.(*ast.AssignStmt)
	if !ok {
		return false
	}
	tagName := identName(s.Tag)
	if tagName == "" {
		return false
	}
	for i, lhs := range as.Lhs {
		if identName(lhs) != tagName {
			continue
		}
		var rhs ast.Expr
		if len(as.Rhs) == 1 {
			rhs = as.Rhs[0]
		} else if i < len(as.Rhs) {
			rhs = as.Rhs[i]
		} else {
			continue
		}
		if in.isRequestMethod(rhs) {
			return true
		}
	}
	return false
}

func (in *inspector) isLiveRequestMethod(expr ast.Expr) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Method" {
		return false
	}
	// stdlib r.Method and gin c.Request.Method / ctx.Request.Method.
	return in.isRequestIdent(sel.X)
}

func (in *inspector) isRequestMethod(expr ast.Expr) bool {
	expr = unparen(expr)
	if in.isLiveRequestMethod(expr) {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return false
	}
	if in.pkg != nil && in.pkg.TypesInfo != nil && in.methodVars != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			return in.methodVars[obj]
		}
	}
	return false
}

func (in *inspector) isRequestPath(expr ast.Expr) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "Path" {
		return in.isTrackedURL(sel.X)
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return false
	}
	if in.pkg != nil && in.pkg.TypesInfo != nil && in.pathVars != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			return in.pathVars[obj]
		}
	}
	return false
}

func (in *inspector) observeSelector(sel *ast.SelectorExpr) {
	// r.URL.Path compared elsewhere; mux.Vars handled in index.
}

func (in *inspector) observeIndex(e *ast.IndexExpr) {
	if e == nil {
		return
	}
	// mux.Vars(r)["id"] or vars["id"] where vars := mux.Vars(r)
	if in.isMuxVars(e.X) {
		in.emitPathKeys(e.Index)
		return
	}
	// r.URL.Query()["foo"] or queryParams["foo"] (including q.Values[name]
	// inside a wrapper method with a bound name parameter).
	if in.isQueryValues(e.X) {
		in.emitQueryKeys(e.Index)
		return
	}
	if in.isRequestHeader(e.X) {
		in.emitHeaderKeys(e.Index)
	}
}

func (in *inspector) isMuxVars(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		return in.p.isGorillaMuxVars(in.pkg, e)
	case *ast.Ident:
		if in.pkg == nil || in.pkg.TypesInfo == nil || in.muxVars == nil {
			return false
		}
		obj := in.pkg.TypesInfo.ObjectOf(e)
		return obj != nil && in.muxVars[obj]
	case *ast.ParenExpr:
		return in.isMuxVars(e.X)
	}
	return false
}

func (in *inspector) addQueryParam(name string) {
	if name == "" {
		return
	}
	in.addParams([]Param{{
		Name:   name,
		In:     InQuery,
		Schema: &Schema{Type: "string"},
	}})
}

// addParams merges params observed on the current function's request path
// and records header names as on-path security provenance. Off-path nested
// literals go through mergeChildKeep after their provenance is cleared.
func (in *inspector) addParams(params []Param) {
	if len(params) == 0 {
		return
	}
	in.params = mergeParams(in.params, params)
	in.noteOnPathHeaderParams(params)
}

func (in *inspector) noteOnPathHeaderParams(params []Param) {
	for _, p := range params {
		if p.In != InHeader || p.Name == "" {
			continue
		}
		in.onPathHeaders = mergeHeaderNames(in.onPathHeaders, []string{http.CanonicalHeaderKey(p.Name)})
	}
}

func (in *inspector) noteOnPathAuthGate(code int) {
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		in.onPathAuthGate = true
	}
}

func (in *inspector) mergeSecurityProvenance(src handlerInfo) {
	in.onPathHeaders = mergeHeaderNames(in.onPathHeaders, src.onPathHeaders)
	in.onPathAuthGate = in.onPathAuthGate || src.onPathAuthGate
}

func (in *inspector) recordQueryAssign(stmt *ast.AssignStmt) {
	if stmt == nil {
		return
	}
	in.recordQueryTracking(stmt.Lhs, stmt.Rhs, stmt.Tok)
}

func (in *inspector) recordQueryValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	lhs := make([]ast.Expr, len(vs.Names))
	for i, n := range vs.Names {
		lhs[i] = n
	}
	in.recordQueryTracking(lhs, vs.Values, token.DEFINE)
}

func (in *inspector) recordQueryTracking(lhs, rhs []ast.Expr, op token.Token) {
	if in.pkg == nil || in.pkg.TypesInfo == nil || len(lhs) == 0 || len(rhs) == 0 {
		return
	}
	type pending struct {
		obj       types.Object
		kind      queryTrackKind
		pathAlias bool
		hasSnap   bool
		snap      methodKnow
	}
	type pendingField struct {
		obj  types.Object
		kind queryTrackKind
	}
	// Classify every RHS against the pre-assignment maps, then apply. Parallel
	// assignment evaluates all operands before any write (a.Values, b.Values =
	// b.Values, a.Values and other, name = name, other).
	updates := make([]pending, 0, len(lhs))
	fieldUpdates := make([]pendingField, 0)
	stringUpdates := make([]queryStringArgUpdate, 0)
	valueUpdates := make([]queryValueVarUpdate, 0)
	for i, lhsExpr := range lhs {
		if len(rhs) != 1 && i >= len(rhs) {
			continue
		}
		rhsExpr := queryAssignRHS(rhs, i)
		lhsExpr = unparen(lhsExpr)
		if ident, ok := lhsExpr.(*ast.Ident); ok {
			if u, take := in.classifyQueryStringArg(ident, rhsExpr, op); take {
				stringUpdates = append(stringUpdates, u)
			}
			if u, take := in.classifyQueryValueVar(ident, rhsExpr, op); take {
				valueUpdates = append(valueUpdates, u)
			}
		}
		if sel, ok := lhsExpr.(*ast.SelectorExpr); ok {
			if obj, kind, ok := in.classifyEmbeddedQueryFieldAssign(sel, rhsExpr); ok {
				fieldUpdates = append(fieldUpdates, pendingField{obj: obj, kind: kind})
			}
			continue
		}
		ident, ok := lhsExpr.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		kind := in.classifyQueryTrack(rhsExpr)
		if kind == trackQuery && !in.p.destKeepsQueryTrack(obj.Type()) {
			kind = trackNone
		}
		u := pending{
			obj:       obj,
			kind:      kind,
			pathAlias: in.isRequestPath(rhsExpr),
		}
		if in.isRequestMethod(rhsExpr) {
			u.hasSnap = true
			u.snap = in.aliasMethodKnow(rhsExpr)
		} else if snap, ok := in.resolvedMethodSnapshot(rhsExpr); ok {
			u.hasSnap = true
			u.snap = snap
		}
		updates = append(updates, u)
	}
	for _, u := range stringUpdates {
		in.applyQueryStringArg(u.obj, u.ok, u.s)
	}
	for _, u := range valueUpdates {
		in.applyQueryValueVar(u)
	}
	for _, u := range fieldUpdates {
		in.applyQueryTrack(u.obj, u.kind)
	}
	for _, u := range updates {
		in.applyQueryTrack(u.obj, u.kind)
		in.applyMethodSnapshotUpdate(u.obj, op, u.hasSnap, u.snap)
		in.applyPathAliasUpdate(u.obj, u.pathAlias)
	}
}

func queryAssignRHS(rhs []ast.Expr, i int) ast.Expr {
	if len(rhs) == 1 {
		return rhs[0]
	}
	if i >= 0 && i < len(rhs) {
		return rhs[i]
	}
	return nil
}

func (in *inspector) classifyEmbeddedQueryFieldAssign(sel *ast.SelectorExpr, rhs ast.Expr) (types.Object, queryTrackKind, bool) {
	if !in.isEmbeddedValuesField(sel) {
		return nil, trackNone, false
	}
	obj := in.wrapperBaseObject(sel.X)
	if obj == nil {
		return nil, trackNone, false
	}
	if in.isQueryValues(rhs) {
		return obj, trackQuery, true
	}
	return obj, trackNone, true
}

func (in *inspector) wrapperBaseObject(expr ast.Expr) types.Object {
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident:
		return in.pkg.TypesInfo.ObjectOf(e)
	case *ast.StarExpr:
		ident, ok := unparen(e.X).(*ast.Ident)
		if !ok {
			return nil
		}
		return in.pkg.TypesInfo.ObjectOf(ident)
	case *ast.UnaryExpr:
		if e.Op == token.MUL {
			ident, ok := unparen(e.X).(*ast.Ident)
			if !ok {
				return nil
			}
			return in.pkg.TypesInfo.ObjectOf(ident)
		}
	}
	return nil
}

type queryStringArgUpdate struct {
	obj types.Object
	ok  bool
	s   string
}

func (in *inspector) classifyQueryStringArg(ident *ast.Ident, rhs ast.Expr, op token.Token) (queryStringArgUpdate, bool) {
	if ident == nil || ident.Name == "_" || in.queryStringArgs == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return queryStringArgUpdate{}, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return queryStringArgUpdate{}, false
	}
	if _, bound := in.queryStringArgs[obj]; !bound {
		return queryStringArgUpdate{}, false
	}
	if op != token.ASSIGN && op != token.DEFINE {
		return queryStringArgUpdate{obj: obj}, true
	}
	if s, ok := in.queryArgString(rhs); ok {
		return queryStringArgUpdate{obj: obj, ok: true, s: s}, true
	}
	return queryStringArgUpdate{obj: obj}, true
}

func (in *inspector) applyQueryStringArg(obj types.Object, ok bool, s string) {
	if obj == nil || in.queryStringArgs == nil {
		return
	}
	if !ok {
		delete(in.queryStringArgs, obj)
		return
	}
	in.queryStringArgs[obj] = s
}

func (in *inspector) invalidateQueryStringArg(expr ast.Expr) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "_" || in.queryStringArgs == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	delete(in.queryStringArgs, obj)
}

func (in *inspector) isNetURLValuesMethod(call *ast.CallExpr, sc staticCall) bool {
	if sc.PkgPath == pkgNetURL {
		return true
	}
	fn := in.selectedFunc(call)
	if fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == pkgNetURL {
		return true
	}
	return false
}

func (in *inspector) selectedFunc(call *ast.CallExpr) *types.Func {
	if call == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	switch fun := unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if seln, ok := in.pkg.TypesInfo.Selections[fun]; ok {
			if fn, ok := seln.Obj().(*types.Func); ok {
				return fn
			}
		}
		if obj := in.pkg.TypesInfo.ObjectOf(fun.Sel); obj != nil {
			if fn, ok := obj.(*types.Func); ok {
				return fn
			}
		}
	case *ast.Ident:
		if obj := in.pkg.TypesInfo.ObjectOf(fun); obj != nil {
			if fn, ok := obj.(*types.Func); ok {
				return fn
			}
		}
	}
	return nil
}

func (in *inspector) applyMethodSnapshotUpdate(obj types.Object, op token.Token, hasSnap bool, snap methodKnow) {
	if obj == nil {
		return
	}
	switch {
	case op == token.ADD_ASSIGN:
		in.applyMethodSnapshotConcat(obj, hasSnap, snap)
		return
	case op == token.SUB_ASSIGN || op == token.MUL_ASSIGN || op == token.QUO_ASSIGN ||
		op == token.REM_ASSIGN || op == token.AND_ASSIGN || op == token.OR_ASSIGN ||
		op == token.XOR_ASSIGN || op == token.SHL_ASSIGN || op == token.SHR_ASSIGN ||
		op == token.AND_NOT_ASSIGN:
		if in.isTrackedMethodObj(obj) {
			in.invalidateMethodSnapshot(obj)
		}
		return
	default:
		// token.ASSIGN, token.DEFINE, and any other token: replace the snapshot.
	}
	if hasSnap {
		if in.methodVars == nil {
			in.methodVars = map[types.Object]bool{}
		}
		in.methodVars[obj] = true
		in.setMethodSnapshot(obj, snap)
		return
	}
	if in.methodVars != nil {
		delete(in.methodVars, obj)
	}
	if in.methodSnapshots != nil {
		delete(in.methodSnapshots, obj)
	}
}

func (in *inspector) applyMethodSnapshotConcat(obj types.Object, hasSnap bool, snap methodKnow) {
	cur, ok := in.objectMethodSnapshot(obj)
	if ok && cur.known && !cur.invalid && hasSnap && snap.known && !snap.invalid {
		if in.methodVars == nil {
			in.methodVars = map[types.Object]bool{}
		}
		in.methodVars[obj] = true
		in.setMethodSnapshot(obj, methodKnow{known: true, value: cur.value + snap.value})
		return
	}
	if in.isTrackedMethodObj(obj) || ok {
		in.invalidateMethodSnapshot(obj)
	}
}

func (in *inspector) invalidateMethodSnapshot(obj types.Object) {
	if in.methodVars == nil {
		in.methodVars = map[types.Object]bool{}
	}
	in.methodVars[obj] = true
	in.setMethodSnapshot(obj, methodKnow{invalid: true})
}

func (in *inspector) isTrackedMethodObj(obj types.Object) bool {
	return obj != nil && in.methodVars != nil && in.methodVars[obj]
}

func (in *inspector) objectMethodSnapshot(obj types.Object) (methodKnow, bool) {
	if obj == nil || in.methodSnapshots == nil {
		return methodKnow{}, false
	}
	k, ok := in.methodSnapshots[obj]
	return k, ok
}

func (in *inspector) applyPathAliasUpdate(obj types.Object, pathAlias bool) {
	if obj == nil {
		return
	}
	if pathAlias {
		if in.pathVars == nil {
			in.pathVars = map[types.Object]bool{}
		}
		in.pathVars[obj] = true
		return
	}
	if in.pathVars != nil {
		delete(in.pathVars, obj)
	}
}

func (in *inspector) setMethodSnapshot(obj types.Object, k methodKnow) {
	if obj == nil {
		return
	}
	if in.methodSnapshots == nil {
		in.methodSnapshots = map[types.Object]methodKnow{}
	}
	in.methodSnapshots[obj] = k
}

func (in *inspector) aliasMethodKnow(rhs ast.Expr) methodKnow {
	if in.isLiveRequestMethod(rhs) {
		if m, ok := in.effectiveMethod(); ok {
			return methodKnow{known: true, value: m}
		}
		if in.methodInvalid {
			return methodKnow{invalid: true}
		}
		return methodKnow{}
	}
	if k, ok := in.identMethodSnapshot(rhs); ok {
		return k
	}
	if m, ok := in.effectiveMethod(); ok {
		return methodKnow{known: true, value: m}
	}
	return methodKnow{}
}

func (in *inspector) resolvedMethodSnapshot(rhs ast.Expr) (methodKnow, bool) {
	if k, ok := in.identMethodSnapshot(rhs); ok {
		return k, true
	}
	if s, ok := in.p.assignedMethodString(in.pkg, rhs); ok {
		return methodKnow{known: true, value: s}, true
	}
	return methodKnow{}, false
}

func (in *inspector) identMethodSnapshot(expr ast.Expr) (methodKnow, bool) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil || in.methodSnapshots == nil {
		return methodKnow{}, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return methodKnow{}, false
	}
	k, ok := in.methodSnapshots[obj]
	return k, ok
}

func (in *inspector) recordMethodMutation(stmt *ast.AssignStmt) {
	if stmt == nil {
		return
	}
	for i, lhs := range stmt.Lhs {
		sel, ok := unparen(lhs).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Method" || !in.isRequestIdent(sel.X) {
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
		assigned, aok := in.p.assignedMethodString(in.pkg, rhs)
		if stmt.Tok == token.ADD_ASSIGN {
			cur, cok := in.effectiveMethod()
			if cok && aok {
				in.methodKnown = true
				in.knownMethod = cur + assigned
				in.methodInvalid = false
				continue
			}
			in.methodKnown = false
			in.knownMethod = ""
			in.methodInvalid = true
			continue
		}
		if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
			in.methodKnown = false
			in.knownMethod = ""
			in.methodInvalid = true
			continue
		}
		if aok {
			in.methodKnown = true
			in.knownMethod = assigned
			in.methodInvalid = false
			continue
		}
		in.methodKnown = false
		in.knownMethod = ""
		in.methodInvalid = true
	}
}

func (in *inspector) classifyQueryTrack(expr ast.Expr) queryTrackKind {
	if in.isQueryValues(expr) {
		return trackQuery
	}
	if in.isTrackedURL(expr) {
		return trackURL
	}
	if in.isTrackedRequest(expr) {
		return trackReq
	}
	return trackNone
}

func (in *inspector) applyQueryTrack(obj types.Object, kind queryTrackKind) {
	if obj == nil {
		return
	}
	if in.queryVars != nil {
		delete(in.queryVars, obj)
	}
	if in.urlVars != nil {
		delete(in.urlVars, obj)
	}
	if in.reqVars != nil {
		delete(in.reqVars, obj)
	}
	switch kind {
	case trackNone:
		return
	case trackQuery:
		if in.queryVars == nil {
			in.queryVars = map[types.Object]bool{}
		}
		in.queryVars[obj] = true
	case trackURL:
		if in.urlVars == nil {
			in.urlVars = map[types.Object]bool{}
		}
		in.urlVars[obj] = true
	case trackReq:
		if in.reqVars == nil {
			in.reqVars = map[types.Object]bool{}
		}
		in.reqVars[obj] = true
	}
}

func (in *inspector) isQueryValues(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.MUL {
			return in.isQueryValues(e.X)
		}
	case *ast.StarExpr:
		return in.isQueryValues(e.X)
	}
	if in.isRequestQuery(expr) {
		return true
	}
	if in.isQueryWrapperLit(expr) {
		return true
	}
	if in.isQueryTypeConversion(expr) {
		return true
	}
	if in.isQueryWrapperCtor(expr) {
		return true
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && in.isEmbeddedValuesField(sel) {
		return in.isQueryValues(sel.X)
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil || in.queryVars == nil {
		return false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	return obj != nil && in.queryVars[obj]
}

func (in *inspector) isTrackedRequest(expr ast.Expr) bool {
	expr = unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok {
		if in.isRequestWithContext(call) {
			return true
		}
		return in.isHTTPContextRequestExpr(call)
	}
	if in.isHTTPContextRequestExpr(expr) {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	if in.pkg != nil && in.pkg.TypesInfo != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			return in.reqVars != nil && in.reqVars[obj]
		}
	}
	return ident.Name == in.rName
}

// isRequestWithContext reports whether call is (*net/http.Request).WithContext
// on a tracked request. WithContext returns a shallow copy of the request that
// shares its Body, so r.WithContext(ctx) still refers to the request.
func (in *inspector) isRequestWithContext(call *ast.CallExpr) bool {
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "WithContext" || len(call.Args) != 1 {
		return false
	}
	if in.pkg != nil && in.pkg.TypesInfo != nil {
		obj, ok := in.pkg.TypesInfo.ObjectOf(sel.Sel).(*types.Func)
		if !ok || obj.Pkg() == nil || obj.Pkg().Path() != pkgNetHTTP {
			return false
		}
		sig, ok := obj.Type().(*types.Signature)
		if !ok || sig.Recv() == nil {
			return false
		}
	}
	return in.isTrackedRequest(sel.X)
}

func (in *inspector) isTrackedURL(expr ast.Expr) bool {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel.Name == "URL" {
		if in.isTrackedRequest(sel.X) {
			return true
		}
		reqSel, ok := unparen(sel.X).(*ast.SelectorExpr)
		if ok && reqSel.Sel.Name == "Request" && in.isGinContext(reqSel.X) {
			return true
		}
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil || in.urlVars == nil {
		return false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	return obj != nil && in.urlVars[obj]
}

type queryHelperResult struct {
	params         []Param
	onPathHeaders  []string
	onPathAuthGate bool
	queryDirty     bool
}

func (in *inspector) followQueryHelper(call *ast.CallExpr, sc staticCall) {
	if in.queryDepth >= maxQueryHelperDepth {
		return
	}
	if !in.callPassesTrackedQuerySource(sc) {
		return
	}
	if in.queryVisited == nil {
		in.queryVisited = map[string]bool{}
	}
	for _, h := range in.calleeTargets(call, sc) {
		if h.body == nil {
			continue
		}
		key := in.queryHelperVisitKey(h, call, sc)
		if in.queryVisited[key] {
			continue
		}
		in.queryVisited[key] = true
		if in.p != nil && in.p.sharedHelperCacheOK() && in.p.queryHelperCache != nil {
			if cached, ok := in.p.queryHelperCache[key]; ok {
				in.applyQueryHelperResult(cached)
				delete(in.queryVisited, key)
				continue
			}
		}
		child := in.newQueryChild(h)
		in.seedQueryTracking(child, h, call, sc)
		child.walkBlock(h.body)
		res := queryHelperResult{
			params:         append([]Param(nil), child.params...),
			onPathHeaders:  append([]string(nil), child.onPathHeaders...),
			onPathAuthGate: child.onPathAuthGate,
			queryDirty:     child.queryValuesDirty,
		}
		if in.p != nil && in.p.sharedHelperCacheOK() {
			if in.p.queryHelperCache == nil {
				in.p.queryHelperCache = map[string]queryHelperResult{}
			}
			in.p.queryHelperCache[key] = res
		}
		in.applyQueryHelperResult(res)
		delete(in.queryVisited, key)
	}
}

func (in *inspector) applyQueryHelperResult(res queryHelperResult) {
	in.mergeHelperParams(res.params)
	in.onPathHeaders = mergeHeaderNames(in.onPathHeaders, res.onPathHeaders)
	in.onPathAuthGate = in.onPathAuthGate || res.onPathAuthGate
	if res.queryDirty {
		in.markQueryValuesDirty()
	}
}

func (in *inspector) methodExprArgOffset(call *ast.CallExpr) int {
	return methodExprArgOffset(in.pkg, call)
}

func methodExprArgOffset(pkg *packages.Package, call *ast.CallExpr) int {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return 0
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return 0
	}
	seln, ok := pkg.TypesInfo.Selections[sel]
	if !ok || seln.Kind() != types.MethodExpr {
		return 0
	}
	return 1
}

func (in *inspector) queryHelperVisitKey(h resolvedHandler, call *ast.CallExpr, sc staticCall) string {
	var b strings.Builder
	b.WriteString(h.pkg.PkgPath)
	b.WriteString(":query:")
	b.WriteString(h.name)
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(int(h.body.Pos())))
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(maxQueryHelperDepth - in.queryDepth))
	b.WriteByte(':')
	if in.queryValuesDirty {
		b.WriteByte('d')
	} else {
		b.WriteByte('c')
	}
	b.WriteByte(':')
	offset := in.methodExprArgOffset(call)
	recvExpr := sc.RecvExpr
	if offset > 0 && len(sc.Args) > 0 {
		recvExpr = sc.Args[0]
	}
	if recvExpr != nil && in.isQueryValues(recvExpr) {
		in.writeQueryValuesKey(&b, recvExpr, 'q', 'f')
	} else if recvExpr != nil && in.isTrackedURL(recvExpr) {
		b.WriteByte('u')
	} else if recvExpr != nil && (in.isTrackedRequest(recvExpr) || in.isHTTPContextExpr(recvExpr)) {
		b.WriteByte('r')
	} else {
		b.WriteByte('-')
	}
	mapped := sc.Args
	if offset > 0 && offset <= len(sc.Args) {
		mapped = sc.Args[offset:]
	}
	objs := funcParamObjects(h.pkg, h.fn)
	for i := range objs {
		var arg ast.Expr
		if i < len(mapped) {
			arg = mapped[i]
		}
		switch {
		case arg != nil && in.isQueryValues(arg):
			in.writeQueryValuesKey(&b, arg, 'Q', 'F')
		case arg != nil && in.isTrackedURL(arg):
			b.WriteByte('U')
		case arg != nil && in.isTrackedRequest(arg):
			b.WriteByte('R')
		default:
			if arg != nil {
				if bind, ok := in.queryValueBindOf(arg); ok && bind.name != "" {
					b.WriteByte('V')
					switch bind.src {
					case queryReqSrcQuery:
						b.WriteByte('q')
					case queryReqSrcForm:
						b.WriteByte('f')
					case queryReqSrcOther:
						b.WriteByte('o')
					default:
						b.WriteByte('o')
					}
					b.WriteString(strconv.Itoa(len(bind.name)))
					b.WriteByte(':')
					b.WriteString(bind.name)
					break
				}
				if s, ok := in.queryArgString(arg); ok {
					b.WriteByte('S')
					b.WriteString(strconv.Itoa(len(s)))
					b.WriteByte(':')
					b.WriteString(s)
					break
				}
			}
			b.WriteByte('-')
		}
	}
	return b.String()
}

func (in *inspector) writeQueryValuesKey(b *strings.Builder, expr ast.Expr, stored, fresh byte) {
	if in.isRequestQuery(expr) {
		b.WriteByte(fresh)
		return
	}
	b.WriteByte(stored)
}

func (in *inspector) callPassesTrackedQuerySource(sc staticCall) bool {
	if in.isQuerySourceExpr(sc.RecvExpr) {
		return true
	}
	for _, a := range sc.Args {
		if in.isQuerySourceExpr(a) {
			return true
		}
	}
	return false
}

func (in *inspector) newQueryChild(h resolvedHandler) *inspector {
	wName, rName, cName := handlerParamNames(h.pkg, h.fn)
	return &inspector{
		p:                  in.p,
		pkg:                h.pkg,
		file:               h.file,
		schemas:            in.schemas,
		visited:            in.visited,
		wName:              wName,
		rName:              rName,
		cName:              cName,
		depth:              in.depth + 1,
		queryReqLive:       true,
		queryHasGoto:       stmtContainsGoto(h.body),
		queryDepth:         in.queryDepth + 1,
		encoderVars:        map[string]string{},
		encoderBufVars:     map[types.Object]bool{},
		encoderBufObjs:     map[types.Object][]types.Object{},
		bufferEncodeBodies: map[types.Object][]*bufferEncode{},
		marshalVars:        map[string]*Body{},
		valueVars:          map[string]ast.Expr{},
		muxVars:            map[types.Object]bool{},
		ginCtxVars:         map[types.Object]bool{},
		queryVars:          map[types.Object]bool{},
		urlVars:            map[types.Object]bool{},
		reqVars:            map[types.Object]bool{},
		methodVars:         map[types.Object]bool{},
		pathVars:           map[types.Object]bool{},
		methodSnapshots:    map[types.Object]methodKnow{},
		queryVisited:       in.queryVisited,
		bodyReaderVars:     map[types.Object]bool{},
		bodyBytesVars:      map[types.Object]bool{},
		bodyDirectVars:     map[types.Object]bool{},
		paramTypes:         map[types.Object]types.Type{},
		bodyInProgress:     map[string]bool{},
		bodyHelperCache:    map[string]bodyHelperResult{},
		queryStringArgs:    map[types.Object]string{},
		queryValueVars:     map[types.Object]queryValueBind{},
	}
}

func (in *inspector) seedQueryTracking(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	offset := in.methodExprArgOffset(call)
	objs := funcParamObjects(h.pkg, h.fn)
	mapped := sc.Args
	if offset > 0 && offset <= len(sc.Args) {
		mapped = sc.Args[offset:]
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
		case in.isQueryValues(arg):
			child.queryVars[obj] = true
			in.seedQueryValuesDirty(child, arg)
		case in.isTrackedURL(arg):
			child.urlVars[obj] = true
		case in.isTrackedRequest(arg):
			child.reqVars[obj] = true
			if name := obj.Name(); name != "" && name != "_" {
				child.rName = name
			}
		}
	}
	in.seedQueryReceiver(child, h, call, sc)
	in.seedQueryStringArgs(child, h, call, sc)
	in.seedQueryValueArgs(child, h, call, sc)
}

func funcParamObjects(pkg *packages.Package, fn ast.Node) []types.Object {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	if fd, ok := fn.(*ast.FuncDecl); ok && fd.Name != nil {
		if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
			if f, ok := obj.(*types.Func); ok {
				if sig, ok := f.Type().(*types.Signature); ok {
					return signatureParamObjects(sig)
				}
			}
		}
	}
	if lit, ok := fn.(*ast.FuncLit); ok {
		if tv, ok := pkg.TypesInfo.Types[lit]; ok {
			if sig, ok := tv.Type.(*types.Signature); ok {
				return signatureParamObjects(sig)
			}
		}
	}
	return astParamObjects(pkg, fn)
}

func signatureParamObjects(sig *types.Signature) []types.Object {
	if sig == nil {
		return nil
	}
	params := sig.Params()
	out := make([]types.Object, params.Len())
	for i := 0; i < params.Len(); i++ {
		out[i] = params.At(i)
	}
	return out
}

func astParamObjects(pkg *packages.Package, fn ast.Node) []types.Object {
	var fields []*ast.Field
	switch n := fn.(type) {
	case *ast.FuncDecl:
		if n.Type != nil && n.Type.Params != nil {
			fields = n.Type.Params.List
		}
	case *ast.FuncLit:
		if n.Type != nil && n.Type.Params != nil {
			fields = n.Type.Params.List
		}
	}
	var out []types.Object
	for _, f := range fields {
		if len(f.Names) == 0 {
			out = append(out, nil)
			continue
		}
		for _, n := range f.Names {
			if pkg != nil && pkg.TypesInfo != nil {
				out = append(out, pkg.TypesInfo.Defs[n])
			} else {
				out = append(out, nil)
			}
		}
	}
	return out
}

func (in *inspector) methodEquality(expr ast.Expr) (method string, eq bool, ok bool) {
	bin, isBin := unparen(expr).(*ast.BinaryExpr)
	if !isBin || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return "", false, false
	}
	var methodExpr ast.Expr
	switch {
	case in.isRequestMethod(bin.X):
		methodExpr = bin.Y
	case in.isRequestMethod(bin.Y):
		methodExpr = bin.X
	default:
		return "", false, false
	}
	m, mok := in.p.assignedMethodString(in.pkg, methodExpr)
	if !mok || m == "" || !isHTTPMethod(m) {
		return "", false, false
	}
	return m, bin.Op == token.EQL, true
}

type tribool int

const (
	triUnknown tribool = iota
	triTrue
	triFalse
)

func triAnd(a, b tribool) tribool {
	if a == triFalse || b == triFalse {
		return triFalse
	}
	if a == triTrue && b == triTrue {
		return triTrue
	}
	return triUnknown
}

func triOr(a, b tribool) tribool {
	if a == triTrue || b == triTrue {
		return triTrue
	}
	if a == triFalse && b == triFalse {
		return triFalse
	}
	return triUnknown
}

func triNot(a tribool) tribool {
	if a == triTrue {
		return triFalse
	}
	if a == triFalse {
		return triTrue
	}
	return triUnknown
}

func (in *inspector) effectiveMethod() (string, bool) {
	if in.methodInvalid {
		return "", false
	}
	if in.methodKnown {
		return in.knownMethod, true
	}
	if in.filterMethod != "" {
		return in.filterMethod, true
	}
	return "", false
}

func (in *inspector) condReachable(expr ast.Expr) tribool {
	if expr == nil {
		return triUnknown
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		switch {
		case e.Op == token.LAND:
			return triAnd(in.condReachable(e.X), in.condReachable(e.Y))
		case e.Op == token.LOR:
			return triOr(in.condReachable(e.X), in.condReachable(e.Y))
		case e.Op == token.EQL || e.Op == token.NEQ:
			if m, eq, mok := in.methodEquality(e); mok {
				candidate, cok := in.methodOperandValue(e)
				if !cok {
					return triUnknown
				}
				if methodBranchTaken(m, eq, candidate) {
					return triTrue
				}
				return triFalse
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return triNot(in.condReachable(e.X))
		}
	case *ast.CallExpr:
		method, ok := in.effectiveMethod()
		if !ok {
			return triUnknown
		}
		return in.p.boolHelperMethodReachable(in.pkg, e, method, 0, nil, in.liveHelperReqParam(e))
	}
	return triUnknown
}

func (p *Program) hasMethodGuardHelper(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool) bool {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return false
	}
	if seen == nil {
		seen = map[token.Pos]bool{}
	}
	for _, h := range p.resolveHandler(pkg, expr, depth) {
		if h.body == nil {
			continue
		}
		hPkg := h.pkg
		if hPkg == nil {
			hPkg = pkg
		}
		if p.bodyHasMethodGuardHelper(hPkg, h.body, depth+1, seen) {
			return true
		}
	}
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	bodyPkg, body, _, _ := p.constructorCallBody(pkg, call)
	if body == nil {
		return false
	}
	if bodyPkg == nil {
		bodyPkg = pkg
	}
	return p.bodyHasMethodGuardHelper(bodyPkg, body, depth+1, seen)
}

func (p *Program) bodyHasMethodGuardHelper(pkg *packages.Package, body *ast.BlockStmt, depth int, seen map[token.Pos]bool) bool {
	if pkg == nil || body == nil {
		return false
	}
	if body.Pos().IsValid() {
		if seen[body.Pos()] {
			return false
		}
		seen[body.Pos()] = true
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ifs, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if p.condHasMethodGuardHelper(pkg, ifs.Cond, depth, seen) {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) condHasMethodGuardHelper(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND || e.Op == token.LOR {
			return p.condHasMethodGuardHelper(pkg, e.X, depth, seen) || p.condHasMethodGuardHelper(pkg, e.Y, depth, seen)
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return p.condHasMethodGuardHelper(pkg, e.X, depth, seen)
		}
	case *ast.CallExpr:
		_, param := p.calleeRequestParam(pkg, e)
		return p.boolHelperMethodReachable(pkg, e, http.MethodPost, depth, seen, param) == triFalse
	case *ast.ParenExpr:
		return p.condHasMethodGuardHelper(pkg, e.X, depth, seen)
	}
	return false
}

// boolHelperMethodReachable is the helper's boolean result given filterMethod
// when the helper returns false unless r.Method is GET (early `return false`
// on a non-GET check, or `return r.Method == http.MethodGet`). liveReq is the
// callee *http.Request parameter bound to the live handler request; method
// comparisons on any other request are unknown.
func (p *Program) boolHelperMethodReachable(pkg *packages.Package, call *ast.CallExpr, filterMethod string, depth int, seen map[token.Pos]bool, liveReq types.Object) tribool {
	if pkg == nil || call == nil || filterMethod == "" || depth > maxHandlerDepth {
		return triUnknown
	}
	cands := p.boolCalleeBodies(pkg, call)
	if len(cands) == 0 {
		return triUnknown
	}
	if seen == nil {
		seen = map[token.Pos]bool{}
	}
	idx, firstParam := p.calleeRequestParam(pkg, call)
	argIsLive := false
	if liveReq != nil && idx >= 0 && idx < len(call.Args) {
		argObj := p.objectOf(pkg, call.Args[idx])
		if argObj == liveReq || (firstParam != nil && liveReq == firstParam) {
			argIsLive = true
		}
	}
	var agreed tribool
	for i, c := range cands {
		if c.body == nil || c.body.List == nil {
			return triUnknown
		}
		pos := c.body.Pos()
		if pos.IsValid() {
			if seen[pos] {
				return triUnknown
			}
			seen[pos] = true
		}
		bodyPkg := c.pkg
		if bodyPkg == nil {
			bodyPkg = pkg
		}
		var candLive types.Object
		if argIsLive {
			candLive = p.funcRequestParam(bodyPkg, c.fn)
		}
		got := p.evalMethodGuardBool(bodyPkg, c.body.List, filterMethod, depth+1, seen, candLive)
		if pos.IsValid() {
			delete(seen, pos)
		}
		if i == 0 {
			agreed = got
			continue
		}
		if got != agreed {
			return triUnknown
		}
	}
	return agreed
}

type boolCallee struct {
	pkg  *packages.Package
	body *ast.BlockStmt
	fn   ast.Node
}

func (p *Program) boolCalleeBodies(pkg *packages.Package, call *ast.CallExpr) []boolCallee {
	if call == nil {
		return nil
	}
	var out []boolCallee
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil && lit.Body != nil && p.exprReturnsBool(pkg, lit) {
		out = append(out, boolCallee{pkg: pkg, body: lit.Body, fn: lit})
	}
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil {
			return nil
		}
		refPkg := ref.pkg
		if refPkg == nil {
			refPkg = pkg
		}
		if !p.funcDeclReturnsBool(refPkg, ref.decl) {
			continue
		}
		if ref.decl.Body == nil {
			return nil
		}
		out = append(out, boolCallee{pkg: refPkg, body: ref.decl.Body, fn: ref.decl})
	}
	return out
}

func (p *Program) exprReturnsBool(pkg *packages.Package, expr ast.Expr) bool {
	return signatureReturnsBool(signatureOf(p.typeOf(pkg, expr)))
}

func (p *Program) funcDeclReturnsBool(pkg *packages.Package, decl *ast.FuncDecl) bool {
	if decl == nil {
		return false
	}
	if pkg != nil && pkg.TypesInfo != nil && decl.Name != nil {
		if obj := pkg.TypesInfo.ObjectOf(decl.Name); obj != nil {
			if sig := signatureOf(obj.Type()); signatureReturnsBool(sig) {
				return true
			}
		}
	}
	return p.exprReturnsBool(pkg, decl.Name)
}

func signatureReturnsBool(sig *types.Signature) bool {
	if sig == nil || sig.Results() == nil || sig.Results().Len() != 1 {
		return false
	}
	basic, ok := sig.Results().At(0).Type().Underlying().(*types.Basic)
	return ok && basic.Kind() == types.Bool
}

func (p *Program) evalMethodGuardBool(pkg *packages.Package, stmts []ast.Stmt, filterMethod string, depth int, seen map[token.Pos]bool, liveReq types.Object) tribool {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.ReturnStmt:
			if len(s.Results) != 1 {
				return triUnknown
			}
			return p.evalMethodGuardCond(pkg, s.Results[0], filterMethod, depth, seen, liveReq)
		case *ast.IfStmt:
			reach := p.evalMethodGuardCond(pkg, s.Cond, filterMethod, depth, seen, liveReq)
			if reach == triTrue {
				return p.evalMethodGuardBool(pkg, elseStmts(s.Body), filterMethod, depth, seen, liveReq)
			}
			if reach == triFalse {
				if s.Else != nil {
					return p.evalMethodGuardBool(pkg, elseStmts(s.Else), filterMethod, depth, seen, liveReq)
				}
				continue
			}
			return triUnknown
		case *ast.BlockStmt:
			return p.evalMethodGuardBool(pkg, s.List, filterMethod, depth, seen, liveReq)
		case *ast.EmptyStmt, *ast.ExprStmt:
			continue
		default:
			return triUnknown
		}
	}
	return triUnknown
}

func (p *Program) evalMethodGuardCond(pkg *packages.Package, expr ast.Expr, filterMethod string, depth int, seen map[token.Pos]bool, liveReq types.Object) tribool {
	if expr == nil || filterMethod == "" {
		return triUnknown
	}
	expr = unparen(expr)
	if v, ok := p.exprBoolConst(pkg, expr); ok {
		if v {
			return triTrue
		}
		return triFalse
	}
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND {
			return triAnd(p.evalMethodGuardCond(pkg, e.X, filterMethod, depth, seen, liveReq), p.evalMethodGuardCond(pkg, e.Y, filterMethod, depth, seen, liveReq))
		}
		if e.Op == token.LOR {
			return triOr(p.evalMethodGuardCond(pkg, e.X, filterMethod, depth, seen, liveReq), p.evalMethodGuardCond(pkg, e.Y, filterMethod, depth, seen, liveReq))
		}
		if e.Op == token.EQL || e.Op == token.NEQ {
			reqObj, m, eq, ok := p.methodEqualityReq(pkg, e)
			if !ok || liveReq == nil || reqObj != liveReq {
				return triUnknown
			}
			if methodBranchTaken(m, eq, filterMethod) {
				return triTrue
			}
			return triFalse
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return triNot(p.evalMethodGuardCond(pkg, e.X, filterMethod, depth, seen, liveReq))
		}
	case *ast.CallExpr:
		return p.boolHelperMethodReachable(pkg, e, filterMethod, depth+1, seen, liveReq)
	case *ast.ParenExpr:
		return p.evalMethodGuardCond(pkg, e.X, filterMethod, depth, seen, liveReq)
	}
	return triUnknown
}

func (p *Program) methodEqualityReq(pkg *packages.Package, bin *ast.BinaryExpr) (req types.Object, method string, eq bool, ok bool) {
	m, eq, ok := p.methodEqualityOf(pkg, bin)
	if !ok {
		return nil, "", false, false
	}
	var methodSel ast.Expr
	switch {
	case p.isRequestMethodExpr(pkg, bin.X):
		methodSel = bin.X
	case p.isRequestMethodExpr(pkg, bin.Y):
		methodSel = bin.Y
	default:
		return nil, "", false, false
	}
	sel, sok := unparen(methodSel).(*ast.SelectorExpr)
	if !sok {
		return nil, "", false, false
	}
	return p.objectOf(pkg, sel.X), m, eq, true
}

func (in *inspector) liveHelperReqParam(call *ast.CallExpr) types.Object {
	idx, param := in.p.calleeRequestParam(in.pkg, call)
	if param == nil || idx < 0 || idx >= len(call.Args) {
		return nil
	}
	if !in.isRequestIdent(call.Args[idx]) {
		return nil
	}
	return param
}

func (p *Program) calleeRequestParam(pkg *packages.Package, call *ast.CallExpr) (int, types.Object) {
	if call == nil {
		return -1, nil
	}
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil {
		if idx, obj := p.funcTypeRequestParam(pkg, lit.Type); obj != nil {
			return idx, obj
		}
	}
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil {
			continue
		}
		refPkg := ref.pkg
		if refPkg == nil {
			refPkg = pkg
		}
		if idx, obj := p.funcTypeRequestParam(refPkg, ref.decl.Type); obj != nil {
			return idx, obj
		}
	}
	return -1, nil
}

func (p *Program) funcTypeRequestParam(pkg *packages.Package, ft *ast.FuncType) (int, types.Object) {
	if ft == nil || ft.Params == nil {
		return -1, nil
	}
	idx := 0
	for _, field := range ft.Params.List {
		n := len(field.Names)
		if n == 0 {
			n = 1
		}
		if isHTTPRequestType(deref(types.Unalias(p.typeOf(pkg, field.Type)))) {
			if len(field.Names) > 0 {
				if pkg != nil && pkg.TypesInfo != nil {
					if obj := pkg.TypesInfo.Defs[field.Names[0]]; obj != nil {
						return idx, obj
					}
				}
				return idx, p.objectOf(pkg, field.Names[0])
			}
			return idx, nil
		}
		idx += n
	}
	return -1, nil
}

func (p *Program) funcRequestParam(pkg *packages.Package, fn ast.Node) types.Object {
	switch n := fn.(type) {
	case *ast.FuncDecl:
		if n == nil {
			return nil
		}
		_, obj := p.funcTypeRequestParam(pkg, n.Type)
		return obj
	case *ast.FuncLit:
		if n == nil {
			return nil
		}
		_, obj := p.funcTypeRequestParam(pkg, n.Type)
		return obj
	}
	return nil
}

func (in *inspector) methodOperandValue(e *ast.BinaryExpr) (string, bool) {
	if e == nil {
		return "", false
	}
	var operand ast.Expr
	switch {
	case in.isLiveRequestMethod(e.X) || in.isRequestMethod(e.X):
		operand = e.X
	case in.isLiveRequestMethod(e.Y) || in.isRequestMethod(e.Y):
		operand = e.Y
	default:
		return "", false
	}
	return in.exprMethodValue(operand)
}

// switchTagMethod is the method value of a switch tag. A captured alias
// (method := r.Method) uses its snapshot, not a later write to r.Method.
func (in *inspector) switchTagMethod(s *ast.SwitchStmt) (string, bool) {
	if s == nil || s.Tag == nil {
		return "", false
	}
	return in.exprMethodValue(s.Tag)
}

func (in *inspector) exprMethodValue(expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	expr = unparen(expr)
	if in.isLiveRequestMethod(expr) {
		return in.effectiveMethod()
	}
	if k, ok := in.identMethodSnapshot(expr); ok {
		if k.invalid || !k.known {
			return "", false
		}
		return k.value, true
	}
	return in.effectiveMethod()
}

func (in *inspector) walkCondEffects(expr ast.Expr) {
	in.walkCondEffectsSkip(expr, false)
}

func (in *inspector) walkCondEffectsSkip(expr ast.Expr, skip bool) {
	if skip || expr == nil {
		return
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND {
			in.walkCondEffectsSkip(e.X, false)
			in.walkShortCircuitOperand(e.Y, in.condReachable(e.X), triFalse)
			return
		}
		if e.Op == token.LOR {
			in.walkCondEffectsSkip(e.X, false)
			in.walkShortCircuitOperand(e.Y, in.condReachable(e.X), triTrue)
			return
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			in.walkCondEffectsSkip(e.X, false)
			return
		}
	case *ast.ParenExpr:
		in.walkCondEffectsSkip(e.X, false)
		return
	}
	in.walkExpr(expr)
}

func (in *inspector) walkShortCircuitOperand(expr ast.Expr, left, skipWhen tribool) {
	if left == skipWhen {
		return
	}
	if left == triUnknown {
		in.queryReqCond++
		in.walkCondEffectsSkip(expr, false)
		in.queryReqCond--
		return
	}
	in.walkCondEffectsSkip(expr, false)
}

func (in *inspector) inferMethodsFromIfElse(s *ast.IfStmt) {
	method, eq, ok := in.methodEquality(s.Cond)
	if !ok {
		return
	}
	if eq {
		if s.Else != nil && in.branchDocumentsDefaultGET(elseStmts(s.Else)) {
			in.methods = append(in.methods, http.MethodGet)
		}
		return
	}
	if in.isMethodRejectStmts(s.Body.List, http.MethodGet) {
		in.methods = append(in.methods, method)
	}
	// The else of `r.Method != POST` is the POST path, not GET.
}

func (in *inspector) inferMethodsFromIfFallthrough(s *ast.IfStmt, rest []ast.Stmt) {
	_, eq, ok := in.methodEquality(s.Cond)
	if !ok || !eq || len(rest) == 0 {
		return
	}
	if !in.branchDocumentsDefaultGET(rest) {
		return
	}
	in.methods = append(in.methods, http.MethodGet)
}

func elseStmts(elseStmt ast.Stmt) []ast.Stmt {
	switch s := elseStmt.(type) {
	case *ast.BlockStmt:
		return s.List
	case nil:
		return nil
	default:
		return []ast.Stmt{s}
	}
}

type statusScan struct {
	has2xx    bool
	hasReject bool
	sawStatus bool
	committed int
}

func (s *statusScan) classifyCommitted() {
	if s.committed >= 200 && s.committed < 300 {
		s.has2xx = true
	}
	if s.committed == http.StatusMethodNotAllowed {
		s.hasReject = true
	}
}

func (s *statusScan) noteCode(code int) {
	if code <= 0 {
		return
	}
	s.sawStatus = true
	if s.committed == 0 {
		s.committed = code
	}
	s.classifyCommitted()
}

func (s *statusScan) noteImplicitOK() {
	s.sawStatus = true
	if s.committed == 0 {
		s.committed = http.StatusOK
	}
	s.classifyCommitted()
}

// noteUnknownWrite records a WriteHeader/http.Error whose status is not a
// constant (struct field, variable). The branch still serves a response, so
// GET can be inferred for else/fallthrough/default without treating it as 405.
func (s *statusScan) noteUnknownWrite() {
	s.sawStatus = true
}

func (s *statusScan) mergeFlags(other statusScan) {
	s.has2xx = s.has2xx || other.has2xx
	s.hasReject = s.hasReject || other.hasReject
	s.sawStatus = s.sawStatus || other.sawStatus
}

func (s statusScan) documentsDefaultGET() bool {
	if s.has2xx {
		return true
	}
	if s.hasReject {
		return false
	}
	return s.sawStatus
}

func methodBranchTaken(condMethod string, eq bool, candidate string) bool {
	if eq {
		return condMethod == candidate
	}
	return condMethod != candidate
}

func (in *inspector) scanStmts(stmts []ast.Stmt, candidate string) statusScan {
	var scan statusScan
	in.scanStmtStatuses(stmts, &scan, candidate)
	return scan
}

func (in *inspector) isMethodRejectStmts(stmts []ast.Stmt, candidate string) bool {
	scan := in.scanStmts(stmts, candidate)
	return scan.hasReject && !scan.has2xx
}

func (in *inspector) branchDocumentsDefaultGET(stmts []ast.Stmt) bool {
	return in.scanStmts(stmts, http.MethodGet).documentsDefaultGET()
}

func (in *inspector) scanStmtStatuses(stmts []ast.Stmt, scan *statusScan, candidate string) {
	for _, stmt := range stmts {
		in.scanStmtStatus(stmt, scan, candidate)
	}
}

func (in *inspector) scanStmtStatus(stmt ast.Stmt, scan *statusScan, candidate string) {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		in.scanStmtStatuses(s.List, scan, candidate)
	case *ast.IfStmt:
		if s.Init != nil {
			in.scanStmtStatus(s.Init, scan, candidate)
		}
		if method, eq, ok := in.methodEquality(s.Cond); ok {
			if methodBranchTaken(method, eq, candidate) {
				in.scanStmtStatus(s.Body, scan, candidate)
			} else if s.Else != nil {
				in.scanStmtStatus(s.Else, scan, candidate)
			}
			return
		}
		before := *scan
		in.scanStmtStatus(s.Body, scan, candidate)
		thenScan := *scan
		*scan = before
		if s.Else != nil {
			in.scanStmtStatus(s.Else, scan, candidate)
		}
		scan.mergeFlags(thenScan)
		if scan.committed != thenScan.committed {
			scan.committed = 0
		}
	case *ast.SwitchStmt:
		in.scanSwitchStatus(s, scan, candidate)
	case *ast.ExprStmt:
		in.scanExprStatus(s.X, scan)
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			in.scanExprStatus(r, scan)
		}
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			in.scanExprStatus(rhs, scan)
		}
	}
}

func (in *inspector) scanSwitchStatus(s *ast.SwitchStmt, scan *statusScan, candidate string) {
	if s == nil || s.Body == nil {
		return
	}
	if s.Init != nil {
		in.scanStmtStatus(s.Init, scan, candidate)
	}
	methodSwitch := in.isMethodSwitch(s)
	var defaultBody []ast.Stmt
	matched := false
	before := *scan
	var union statusScan
	unionSet := false
	mergeCase := func(after statusScan) {
		if !unionSet {
			union = after
			unionSet = true
			return
		}
		union.mergeFlags(after)
		if union.committed != after.committed {
			union.committed = 0
		}
	}
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if cc.List == nil {
			defaultBody = cc.Body
			continue
		}
		if !methodSwitch {
			for _, e := range cc.List {
				if _, _, ok := in.methodEquality(e); ok {
					methodSwitch = true
					break
				}
			}
		}
		if methodSwitch {
			take := false
			for _, e := range cc.List {
				if m, ok := in.p.methodValue(in.pkg, e); ok && m == candidate {
					take = true
					break
				}
				if m, eq, ok := in.methodEquality(e); ok && methodBranchTaken(m, eq, candidate) {
					take = true
					break
				}
			}
			if !take {
				continue
			}
			matched = true
			tmp := before
			in.scanStmtStatuses(cc.Body, &tmp, candidate)
			mergeCase(tmp)
			continue
		}
		tmp := before
		in.scanStmtStatuses(cc.Body, &tmp, candidate)
		mergeCase(tmp)
	}
	if methodSwitch && !matched && defaultBody != nil {
		tmp := before
		in.scanStmtStatuses(defaultBody, &tmp, candidate)
		mergeCase(tmp)
	} else if !methodSwitch && defaultBody != nil {
		tmp := before
		in.scanStmtStatuses(defaultBody, &tmp, candidate)
		mergeCase(tmp)
	}
	if unionSet {
		*scan = union
	}
}

func (in *inspector) scanExprStatus(expr ast.Expr, scan *statusScan) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.isImplicitOKWrite(sc) {
		scan.noteImplicitOK()
		return
	}
	switch {
	case sc.Name == "WriteHeader" && in.isWriterRecv(sc.RecvExpr) && len(sc.Args) == 1:
		if code, okCode := in.p.intValue(in.pkg, sc.Args[0]); okCode {
			scan.noteCode(code)
			return
		}
		scan.noteUnknownWrite()
		return
	case sc.Name == "Error" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 3:
		if code, okCode := in.p.intValue(in.pkg, sc.Args[2]); okCode {
			scan.noteCode(code)
			return
		}
		scan.noteUnknownWrite()
		return
	}
}

func (in *inspector) isImplicitOKWrite(sc staticCall) bool {
	if sc.Name == "Write" && in.isWriterRecv(sc.RecvExpr) {
		return true
	}
	if (sc.Name == "Write" || sc.Name == "WriteString" || sc.Name == "Flush") && in.isWrappedLiveWriter(sc.RecvExpr) {
		return true
	}
	if sc.Name == "Encode" {
		if inner, ok := sc.RecvExpr.(*ast.CallExpr); ok {
			innerSC := in.p.resolveCall(in.pkg, inner)
			if innerSC.Name == "NewEncoder" && len(innerSC.Args) > 0 && in.isWriterRecv(innerSC.Args[0]) {
				return true
			}
		}
		if ident, ok := sc.RecvExpr.(*ast.Ident); ok {
			if _, ok := in.encoderVars[ident.Name]; ok {
				return true
			}
		}
	}
	if strings.HasPrefix(sc.Name, "Fprint") {
		if len(sc.Args) > 0 && in.isWriterRecv(sc.Args[0]) && (sc.PkgPath == pkgFmt || sc.PkgPath == "") {
			return true
		}
		if len(sc.Args) > 0 && in.isWrappedLiveWriter(sc.Args[0]) && sc.PkgPath == pkgFmt {
			return true
		}
	}
	if sc.Name == "WriteString" {
		if len(sc.Args) > 0 && in.isWriterRecv(sc.Args[0]) && (sc.PkgPath == pkgIO || sc.PkgPath == "") {
			return true
		}
		if len(sc.Args) > 0 && in.isWrappedLiveWriter(sc.Args[0]) && sc.PkgPath == pkgIO {
			return true
		}
	}
	if sc.Name == "Copy" && sc.PkgPath == pkgIO {
		return len(sc.Args) > 0 && in.isWrappedLiveWriter(sc.Args[0])
	}
	if sc.Name == "WriteTo" && len(sc.Args) > 0 && in.isWrappedLiveWriter(sc.Args[0]) {
		return true
	}
	return false
}

// isGorillaMuxVars reports whether call is github.com/gorilla/mux.Vars,
// resolved through types.Info. A local function variable named Vars is not a
// match, and neither is an empty package path.
func (p *Program) isGorillaMuxVars(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	var obj types.Object
	switch fun := unparen(call.Fun).(type) {
	case *ast.Ident:
		obj = pkg.TypesInfo.ObjectOf(fun)
	case *ast.SelectorExpr:
		obj = pkg.TypesInfo.ObjectOf(fun.Sel)
	}
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil {
		return false
	}
	if fn.Pkg() == nil || fn.Pkg().Path() != pkgGorillaMux {
		return false
	}
	return fn.Name() == "Vars"
}

func identName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.ParenExpr:
		return identName(e.X)
	}
	return ""
}

func mergeResponses(dst, src []Response, schemas map[string]*Schema) []Response {
	return mergeResponsesMode(dst, src, schemas, false)
}

func mergeResponsesContinue(dst, src []Response, schemas map[string]*Schema) []Response {
	return mergeResponsesMode(dst, src, schemas, true)
}

func mergeResponsesMode(dst, src []Response, schemas map[string]*Schema, samePath bool) []Response {
	if len(src) == 0 {
		return dst
	}
	byStatus := make(map[int]int, len(dst))
	for i, r := range dst {
		byStatus[r.Status] = i
	}
	for _, r := range src {
		if i, ok := byStatus[r.Status]; ok {
			dst[i] = mergeResponse(dst[i], r, schemas, samePath)
			continue
		}
		byStatus[r.Status] = len(dst)
		dst = append(dst, r)
	}
	return dst
}

func mergeResponse(a, b Response, schemas map[string]*Schema, samePath bool) Response {
	if a.Description == "" {
		a.Description = b.Description
	}
	if samePath {
		a.Body = continueCommittedBody(a.Body, b.Body, schemas)
	} else {
		a.Body = mergeBody(a.Body, b.Body, schemas)
	}
	seen := make(map[string]bool)
	for _, h := range a.Headers {
		seen[strings.ToLower(h.Name)] = true
	}
	for _, h := range b.Headers {
		if !seen[strings.ToLower(h.Name)] {
			a.Headers = append(a.Headers, h)
		}
	}
	return a
}

func (p *Program) resolveHandler(pkg *packages.Package, expr ast.Expr, depth int) []resolvedHandler {
	if expr == nil || depth > maxHandlerDepth {
		return nil
	}
	switch e := expr.(type) {
	case *ast.FuncLit:
		return []resolvedHandler{{
			pkg:  pkg,
			file: p.fileContaining(pkg, e.Pos()),
			body: e.Body,
			fn:   e,
			name: "funcLit",
		}}
	case *ast.Ident:
		return p.resolveObjHandler(pkg, pkg.TypesInfo.ObjectOf(e), e.Name, depth)
	case *ast.SelectorExpr:
		return p.resolveSelectorHandler(pkg, e, depth)
	case *ast.CallExpr:
		return p.resolveCallHandler(pkg, e, depth)
	case *ast.IndexExpr, *ast.IndexListExpr:
		base := unwrapGenericInstantiation(pkg, e)
		if base != ast.Expr(e) {
			hs := p.resolveHandler(pkg, base, depth)
			if sub := substForInstantiation(pkg, e); sub != nil {
				for i := range hs {
					if hs[i].subst == nil {
						hs[i].subst = sub
					}
				}
			}
			return hs
		}
		idx, ok := e.(*ast.IndexExpr)
		if !ok {
			return nil
		}
		return p.resolveIndexedHandler(pkg, idx, depth)
	case *ast.UnaryExpr:
		return p.resolveHandler(pkg, e.X, depth+1)
	case *ast.ParenExpr:
		return p.resolveHandler(pkg, e.X, depth)
	case *ast.CompositeLit:
		return p.resolveTypeHandler(pkg, p.typeOf(pkg, e), depth)
	}
	return nil
}

// resolveIndexedHandler follows hs[i] / m[key] to handlers stored in a
// slice, array, or map composite literal. Runtime indexes are not generic
// instantiations; unwrapGenericInstantiation leaves them intact.
func (p *Program) resolveIndexedHandler(pkg *packages.Package, idx *ast.IndexExpr, depth int) []resolvedHandler {
	if idx == nil {
		return nil
	}
	lit := p.collectionLitOf(pkg, idx.X, 0)
	if lit == nil {
		return nil
	}
	var out []resolvedHandler
	seen := map[string]bool{}
	for _, elt := range p.collectionIndexValues(pkg, lit, idx.Index) {
		out = appendUniqueResolvedHandlers(out, seen, p.resolveHandler(pkg, elt, depth+1))
	}
	return out
}

// resolveCollectionIndexInits follows a local variable assigned from a
// slice/map index (chosen := selected[0]). When that variable is also
// assigned a non-index handler, those assignments are resolved too so
// the indexed subset is not treated as the complete result. Variables
// with no index initializer are left to uniqueLocalFuncLit / type lookup.
func (p *Program) resolveCollectionIndexInits(pkg *packages.Package, obj types.Object, depth int) []resolvedHandler {
	if obj == nil || p.varInits == nil {
		return nil
	}
	inits := p.varInits[obj]
	hasIndex := false
	hasOther := false
	for _, init := range inits {
		if _, ok := unparen(init.expr).(*ast.IndexExpr); ok {
			hasIndex = true
		} else {
			hasOther = true
		}
	}
	if !hasIndex {
		return nil
	}
	var out []resolvedHandler
	seen := map[string]bool{}
	for _, init := range inits {
		if !hasOther {
			if _, ok := unparen(init.expr).(*ast.IndexExpr); !ok {
				continue
			}
		}
		out = appendUniqueResolvedHandlers(out, seen, p.resolveHandler(pkg, init.expr, depth+1))
	}
	return out
}

// appendUniqueResolvedHandlers keeps handlers with the same body but
// different generic substitutions, matching inspectVisitKey.
func appendUniqueResolvedHandlers(dst []resolvedHandler, seen map[string]bool, hs []resolvedHandler) []resolvedHandler {
	for _, h := range hs {
		if h.body == nil {
			continue
		}
		key := strconv.Itoa(int(h.body.Pos())) + inspectKeySuffix(h)
		if seen[key] {
			continue
		}
		seen[key] = true
		dst = append(dst, h)
	}
	return dst
}

func (p *Program) collectionLitOf(pkg *packages.Package, expr ast.Expr, depth int) *ast.CompositeLit {
	if expr == nil {
		return nil
	}
	return p.collectionLitAt(pkg, expr, expr.Pos(), depth)
}

func (p *Program) collectionLitAt(pkg *packages.Package, expr ast.Expr, use token.Pos, depth int) *ast.CompositeLit {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return nil
	}
	expr = unparen(expr)
	if lit := compositeLitOf(expr); lit != nil && p.isSliceArrayOrMapLit(pkg, lit) {
		return lit
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		outer := p.collectionLitAt(pkg, idx.X, use, depth+1)
		if outer == nil {
			return nil
		}
		elt, ok := p.collectionIndexValue(pkg, outer, idx.Index)
		if !ok {
			return nil
		}
		return p.collectionLitAt(pkg, elt, use, depth+1)
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		return nil
	}
	obj := p.objectOf(pkg, id)
	if obj == nil || p.varInits == nil {
		return nil
	}
	at := id.Pos()
	if p.aggregateMutated(obj, at) {
		// Element writes after the last full assignment make the
		// initializer stale. Leave unresolved rather than report a
		// handler that is no longer at this index or key.
		return nil
	}
	// Slice and map aliases share backing storage. Check mutations
	// through the original indexed use; copied arrays keep the
	// captured initializer.
	if isRefCollectionType(obj.Type()) && p.aggregateMutated(obj, use) {
		return nil
	}
	in, ok := p.uniqueReachingCollectionInit(obj, at)
	if !ok {
		return nil
	}
	if len(p.varInits[obj]) > 1 && compositeLitOf(in.expr) == nil {
		// Reassigned to append, an alias, or another non-literal.
		// Do not fall back to an earlier composite literal.
		return nil
	}
	return p.collectionLitAt(pkg, in.expr, use, depth+1)
}

// uniqueReachingCollectionInit is the single initializer of obj that still
// holds at the use. A later assignment that dominates the use kills earlier
// inits (straight-line hs = []T{b}). Multiple reaching assignments, including
// conditional reassignment, are left unresolved. Self-referential RHS
// (hs = []T{hs[0]}) is skipped so the assignment sees the preceding value.
func (p *Program) uniqueReachingCollectionInit(obj types.Object, at token.Pos) (varInit, bool) {
	inits := p.reachingCollectionInits(obj, at)
	if len(inits) != 1 {
		return varInit{}, false
	}
	return inits[0], true
}

func (p *Program) ambiguousCollectionIdent(pkg *packages.Package, expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return false
	}
	return len(p.reachingCollectionInits(obj, id.Pos())) > 1
}

// reachingCollectionInits is every initializer of obj that may still hold
// at the use. A later assignment that dominates the use kills earlier
// inits. Conditional assignments do not, so both branch literals remain.
func (p *Program) reachingCollectionInits(obj types.Object, at token.Pos) []varInit {
	if obj == nil || p.varInits == nil {
		return nil
	}
	inits := p.varInits[obj]
	var candidates []varInit
	for _, in := range inits {
		if at.IsValid() && in.pos >= at {
			continue
		}
		if in.expr != nil && exprContainsPos(in.expr, at) {
			continue
		}
		candidates = append(candidates, in)
	}
	if len(candidates) == 0 && isPackageLevel(obj) {
		for _, in := range inits {
			if in.expr != nil && exprContainsPos(in.expr, at) {
				continue
			}
			candidates = append(candidates, in)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	killer := -1
	for i, in := range candidates {
		if p.assignDominatesUse(in.pos, at) {
			killer = i
		}
	}
	if killer >= 0 {
		return candidates[killer:]
	}
	return candidates
}

// assignDominatesUse reports whether the assignment at initPos is a
// direct statement of a block, case, or comm clause that also contains
// usePos, so every path to the use sees that assignment.
func (p *Program) assignDominatesUse(initPos, usePos token.Pos) bool {
	if p == nil || !initPos.IsValid() || !usePos.IsValid() || initPos >= usePos {
		return false
	}
	for _, pkg := range p.pkgs {
		for _, file := range pkg.Syntax {
			if file == nil || initPos < file.Pos() || initPos >= file.End() {
				continue
			}
			return stmtListAssignDominates(file, initPos, usePos)
		}
	}
	return false
}

func stmtListAssignDominates(root ast.Node, initPos, usePos token.Pos) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		var stmts []ast.Stmt
		switch s := n.(type) {
		case *ast.BlockStmt:
			stmts = s.List
		case *ast.CaseClause:
			stmts = s.Body
		case *ast.CommClause:
			stmts = s.Body
		default:
			return true
		}
		if !nodeContainsPos(n, usePos) {
			return true
		}
		for _, stmt := range stmts {
			if stmt == nil {
				continue
			}
			if stmtContainsAssignPos(stmt, initPos) && stmt.End() <= usePos {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func stmtContainsAssignPos(stmt ast.Stmt, pos token.Pos) bool {
	switch s := stmt.(type) {
	case *ast.AssignStmt, *ast.DeclStmt:
		return s.Pos() <= pos && pos < s.End()
	}
	return false
}

func exprContainsPos(expr ast.Expr, pos token.Pos) bool {
	return expr != nil && pos.IsValid() && expr.Pos() <= pos && pos < expr.End()
}

func (p *Program) isSliceArrayOrMapLit(pkg *packages.Package, lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	switch unparen(lit.Type).(type) {
	case *ast.ArrayType, *ast.MapType:
		return true
	}
	t := p.typeOf(pkg, lit)
	if t == nil {
		return false
	}
	switch types.Unalias(t).Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
		return true
	}
	return false
}

func (p *Program) isMapLit(pkg *packages.Package, lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	if _, ok := unparen(lit.Type).(*ast.MapType); ok {
		return true
	}
	t := p.typeOf(pkg, lit)
	if t == nil {
		return false
	}
	_, ok := types.Unalias(t).Underlying().(*types.Map)
	return ok
}

func isRefCollectionType(t types.Type) bool {
	if t == nil {
		return false
	}
	switch types.Unalias(t).Underlying().(type) {
	case *types.Slice, *types.Map:
		return true
	}
	return false
}

func (p *Program) collectionIndexValues(pkg *packages.Package, lit *ast.CompositeLit, index ast.Expr) []ast.Expr {
	if elt, ok := p.collectionIndexValue(pkg, lit, index); ok {
		return []ast.Expr{elt}
	}
	if p.collectionIndexProvenMissing(pkg, lit, index) {
		// Known index or key is absent from this literal. Do not
		// resolve to unrelated entries.
		return nil
	}
	return compositeLitValues(lit)
}

func (p *Program) collectionIndexProvenMissing(pkg *packages.Package, lit *ast.CompositeLit, index ast.Expr) bool {
	if !p.collectionIndexLookupKnown(pkg, lit, index) {
		return false
	}
	return !p.collectionLitHasUnresolvedIndex(pkg, lit)
}

func (p *Program) collectionIndexLookupKnown(pkg *packages.Package, lit *ast.CompositeLit, index ast.Expr) bool {
	if p.isMapLit(pkg, lit) {
		return p.mapKeyEvalKnown(pkg, index)
	}
	n, ok := p.intValue(pkg, index)
	return ok && n >= 0
}

func (p *Program) mapKeyEvalKnown(pkg *packages.Package, index ast.Expr) bool {
	if index == nil {
		return false
	}
	index = unparen(index)
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[index]; ok && tv.Value != nil {
			return true
		}
	}
	if _, ok := p.provenStringValue(pkg, index); ok {
		return true
	}
	_, ok := p.intValue(pkg, index)
	return ok
}

func (p *Program) collectionLitHasUnresolvedIndex(pkg *packages.Package, lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	isMap := p.isMapLit(pkg, lit)
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if isMap {
			if !p.mapKeyEvalKnown(pkg, kv.Key) {
				return true
			}
			continue
		}
		if _, ok := p.intValue(pkg, kv.Key); !ok {
			return true
		}
	}
	return false
}

func (p *Program) collectionIndexValue(pkg *packages.Package, lit *ast.CompositeLit, index ast.Expr) (ast.Expr, bool) {
	if lit == nil || index == nil {
		return nil, false
	}
	if p.isMapLit(pkg, lit) {
		return p.mapLitElem(pkg, lit, index)
	}
	if n, ok := p.intValue(pkg, index); ok && n >= 0 {
		elt := p.compositeLitElem(pkg, lit, n)
		return elt, elt != nil
	}
	return nil, false
}

func (p *Program) mapLitElem(pkg *packages.Package, lit *ast.CompositeLit, index ast.Expr) (ast.Expr, bool) {
	if lit == nil || index == nil {
		return nil, false
	}
	keyType := p.mapLitKeyType(pkg, lit)
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if p.collectionKeysEqual(pkg, keyType, kv.Key, index) {
			return kv.Value, true
		}
	}
	return nil, false
}

func (p *Program) mapLitKeyType(pkg *packages.Package, lit *ast.CompositeLit) types.Type {
	if lit == nil {
		return nil
	}
	if t := p.typeOf(pkg, lit); t != nil {
		if m, ok := types.Unalias(t).Underlying().(*types.Map); ok {
			return m.Key()
		}
	}
	mt, ok := unparen(lit.Type).(*ast.MapType)
	if !ok {
		return nil
	}
	return p.typeOf(pkg, mt.Key)
}

func (p *Program) collectionKeysEqual(pkg *packages.Package, mapKey types.Type, a, b ast.Expr) bool {
	a, b = unparen(a), unparen(b)
	if a == nil || b == nil {
		return false
	}
	if pkg != nil && pkg.TypesInfo != nil {
		ta, oka := pkg.TypesInfo.Types[a]
		tb, okb := pkg.TypesInfo.Types[b]
		if oka && okb && ta.Value != nil && tb.Value != nil {
			if ta.Value.Kind() != tb.Value.Kind() {
				return false
			}
			if isInterfaceType(mapKey) {
				if ta.Type == nil || tb.Type == nil {
					return false
				}
				if !types.Identical(types.Default(ta.Type), types.Default(tb.Type)) {
					return false
				}
			}
			return constant.Compare(ta.Value, token.EQL, tb.Value)
		}
	}
	if sa, ok := p.provenStringValue(pkg, a); ok {
		sb, ok := p.provenStringValue(pkg, b)
		return ok && sa == sb
	}
	if ia, ok := p.intValue(pkg, a); ok {
		ib, ok := p.intValue(pkg, b)
		return ok && ia == ib
	}
	return false
}

// provenStringValue is stringValue when the reaching value is unique.
// Multiple assignments keep the key unresolved so every possible entry
// is retained.
func (p *Program) provenStringValue(pkg *packages.Package, expr ast.Expr) (string, bool) {
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		if obj := p.objectOf(pkg, id); obj != nil && len(p.varInits[obj]) > 1 {
			return "", false
		}
	}
	return p.stringValue(pkg, expr)
}

func compositeLitValues(lit *ast.CompositeLit) []ast.Expr {
	if lit == nil {
		return nil
	}
	var out []ast.Expr
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			out = append(out, kv.Value)
			continue
		}
		out = append(out, elt)
	}
	return out
}

func (p *Program) resolveSelectorHandler(pkg *packages.Package, sel *ast.SelectorExpr, depth int) []resolvedHandler {
	obj := pkg.TypesInfo.ObjectOf(sel.Sel)
	if obj != nil {
		if hs := p.resolveObjHandler(pkg, obj, sel.Sel.Name, depth); len(hs) > 0 {
			return hs
		}
	}
	// Method value: c.initiate — look up method on the receiver type.
	if t := p.typeOf(pkg, sel.X); t != nil {
		if fn := lookupMethod(t, sel.Sel.Name); fn != nil {
			if pkg2, decl := p.findFuncDecl(fn); decl != nil {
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
	// Interface method value: resolve the concrete type flowing into sel.X.
	// Only HTTP-related methods (ServeHTTP, ResponseWriter/*Request params,
	// Handler results). Walking every interface method (ForwardMessage) leaks
	// unreferenced schemas from json.Marshal of internal types.
	seen := map[token.Pos]bool{}
	var out []resolvedHandler
	for _, t := range p.concreteRecvTypes(pkg, sel.X, depth) {
		fn := lookupMethod(t, sel.Sel.Name)
		if fn == nil || !isHTTPRelatedFunc(fn) {
			continue
		}
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || seen[decl.Pos()] {
			continue
		}
		seen[decl.Pos()] = true
		out = append(out, resolvedHandler{
			pkg:  pkg2,
			file: p.fileContaining(pkg2, decl.Pos()),
			body: decl.Body,
			fn:   decl,
			name: decl.Name.Name,
		})
	}
	if len(out) > 0 {
		return out
	}
	if hs := p.resolveUniqueFuncFieldHandler(pkg, sel, depth); len(hs) > 0 {
		return hs
	}
	if hs := p.resolveFuncFieldInit(pkg, sel); len(hs) > 0 {
		return hs
	}
	return nil
}

func isSignatureType(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := types.Unalias(t).Underlying().(*types.Signature)
	return ok
}

func (p *Program) selectedFuncField(pkg *packages.Package, sel *ast.SelectorExpr) *types.Var {
	if pkg == nil || pkg.TypesInfo == nil || sel == nil || sel.Sel == nil {
		return nil
	}
	var field *types.Var
	if seln, ok := pkg.TypesInfo.Selections[sel]; ok && seln.Kind() == types.FieldVal {
		field, _ = seln.Obj().(*types.Var)
	}
	if field == nil {
		obj := pkg.TypesInfo.ObjectOf(sel.Sel)
		field, _ = obj.(*types.Var)
	}
	if field == nil || !field.IsField() || !isSignatureType(field.Type()) {
		return nil
	}
	return field
}

// resolveUniqueFuncFieldHandler follows a function-typed struct field when
// that field's typed identity is assigned a single known function or method
// value (composite-literal key or straightforward assignment). Several
// possible values, or any unknown value, leave the call generic.
func (p *Program) resolveUniqueFuncFieldHandler(pkg *packages.Package, sel *ast.SelectorExpr, depth int) []resolvedHandler {
	if sel == nil || sel.Sel == nil || depth > maxHandlerDepth {
		return nil
	}
	field := p.selectedFuncField(pkg, sel)
	if field == nil {
		return nil
	}
	inits, ok := p.funcFieldInits(field)
	if !ok || len(inits) == 0 {
		return nil
	}
	var out []resolvedHandler
	seen := map[token.Pos]bool{}
	for _, init := range inits {
		if init.field != nil && init.field != field {
			continue
		}
		if init.expr == nil || init.pkg == nil {
			return nil
		}
		h, ok := p.resolveStrictFuncValue(init.pkg, init.expr, depth+1)
		if !ok || h.body == nil {
			return nil
		}
		if seen[h.body.Pos()] {
			continue
		}
		seen[h.body.Pos()] = true
		out = append(out, h)
		if len(out) > 1 {
			return nil
		}
	}
	if len(out) != 1 {
		return nil
	}
	return out
}

func (p *Program) funcFieldInits(field *types.Var) ([]fieldInit, bool) {
	if field == nil {
		return nil, false
	}
	inits := p.fieldInitsOfVar(field)
	if len(inits) == 0 {
		return nil, false
	}
	return inits, true
}

func (p *Program) resolveStrictFuncValue(pkg *packages.Package, expr ast.Expr, depth int) (resolvedHandler, bool) {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return resolvedHandler{}, false
	}
	expr = unparen(expr)
	if lit, ok := expr.(*ast.FuncLit); ok {
		if lit.Body == nil {
			return resolvedHandler{}, false
		}
		return resolvedHandler{
			pkg:  pkg,
			file: p.fileContaining(pkg, lit.Pos()),
			body: lit.Body,
			fn:   lit,
			name: "funcLit",
		}, true
	}
	if id, ok := expr.(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if fn, ok := obj.(*types.Func); ok {
			return p.strictFuncDecl(fn)
		}
		v, ok := obj.(*types.Var)
		if !ok || v == nil || v.IsField() {
			return resolvedHandler{}, false
		}
		init := p.uniqueLocalInitExpr(v)
		if init == nil || p.callReturnsMultiple(pkg, init) {
			return resolvedHandler{}, false
		}
		return p.resolveStrictFuncValue(pkg, init, depth+1)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if sel.Sel != nil {
			if t := p.typeOf(pkg, sel.X); t != nil {
				if fn := lookupMethod(t, sel.Sel.Name); fn != nil {
					return p.strictFuncDecl(fn)
				}
			}
		}
		obj := p.objectOf(pkg, sel)
		if fn, ok := obj.(*types.Func); ok {
			return p.strictFuncDecl(fn)
		}
		return resolvedHandler{}, false
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		return p.resolveStrictFactory(pkg, call, depth)
	}
	return resolvedHandler{}, false
}

func (p *Program) callReturnsMultiple(pkg *packages.Package, expr ast.Expr) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || pkg == nil {
		return false
	}
	if t := p.typeOf(pkg, call); t != nil {
		if tuple, ok := t.(*types.Tuple); ok && tuple.Len() > 1 {
			return true
		}
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	return ok && sig.Results() != nil && sig.Results().Len() > 1
}

func (p *Program) strictFuncDecl(fn *types.Func) (resolvedHandler, bool) {
	pkg2, decl := p.findFuncDecl(fn)
	if pkg2 == nil || decl == nil || decl.Body == nil {
		return resolvedHandler{}, false
	}
	return resolvedHandler{
		pkg:  pkg2,
		file: p.fileContaining(pkg2, decl.Pos()),
		body: decl.Body,
		fn:   decl,
		name: decl.Name.Name,
	}, true
}

func (p *Program) resolveStrictFactory(pkg *packages.Package, call *ast.CallExpr, depth int) (resolvedHandler, bool) {
	if call == nil {
		return resolvedHandler{}, false
	}
	if obj := p.objectOf(pkg, call.Fun); obj != nil {
		if _, isType := obj.(*types.TypeName); isType {
			return resolvedHandler{}, false
		}
	}
	bodyPkg, body, _, _ := p.constructorCallBody(pkg, call)
	if bodyPkg == nil || body == nil {
		return resolvedHandler{}, false
	}
	var found *resolvedHandler
	ok := true
	ast.Inspect(body, func(n ast.Node) bool {
		if !ok || n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ret, isRet := n.(*ast.ReturnStmt)
		if !isRet {
			return true
		}
		if len(ret.Results) != 1 {
			ok = false
			return false
		}
		if p.callReturnsMultiple(bodyPkg, ret.Results[0]) {
			ok = false
			return false
		}
		h, rok := p.resolveStrictFuncValue(bodyPkg, ret.Results[0], depth+1)
		if !rok || h.body == nil {
			ok = false
			return false
		}
		if found == nil {
			cp := h
			found = &cp
			return true
		}
		if found.body.Pos() != h.body.Pos() {
			ok = false
			return false
		}
		return true
	})
	if !ok || found == nil {
		return resolvedHandler{}, false
	}
	return *found, true
}

func lookupMethod(t types.Type, name string) *types.Func {
	if t == nil {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, name)
	fn, _ := obj.(*types.Func)
	return fn
}

func (p *Program) resolveCallHandler(pkg *packages.Package, call *ast.CallExpr, depth int) []resolvedHandler {
	return p.resolveCallHandlerAt(pkg, call, depth, -1)
}

func (p *Program) resolveCallHandlerAt(pkg *packages.Package, call *ast.CallExpr, depth int, resultIdx int) []resolvedHandler {
	if call == nil || depth > maxHandlerDepth {
		return nil
	}
	sc := p.resolveCall(pkg, call)

	// http.HandlerFunc(fn) conversion or call
	if p.isNetHTTPHandlerFuncConversion(pkg, call) && len(sc.Args) >= 1 {
		return p.resolveHandler(pkg, sc.Args[0], depth+1)
	}
	if sc.Name == "NewServeMux" {
		return nil
	}

	// Type conversion to a named handler type: HandlerAlias(func(...){...})
	if ident, ok := call.Fun.(*ast.Ident); ok && len(call.Args) == 1 {
		if obj := pkg.TypesInfo.ObjectOf(ident); obj != nil {
			if _, isType := obj.(*types.TypeName); isType {
				if hs := p.resolveHandler(pkg, call.Args[0], depth+1); len(hs) > 0 {
					return hs
				}
				return p.resolveTypeHandler(pkg, obj.Type(), depth)
			}
		}
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) == 1 {
		if obj := pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
			if _, isType := obj.(*types.TypeName); isType {
				if hs := p.resolveHandler(pkg, call.Args[0], depth+1); len(hs) > 0 {
					return hs
				}
			}
		}
	}

	var out []resolvedHandler
	seen := map[token.Pos]bool{}
	add := func(hs []resolvedHandler) {
		for _, h := range hs {
			if h.body == nil {
				continue
			}
			if seen[h.body.Pos()] {
				continue
			}
			seen[h.body.Pos()] = true
			out = append(out, h)
		}
	}

	binds := p.callHandlerArgMap(pkg, call)
	attachBinds := func(hs []resolvedHandler) []resolvedHandler {
		if len(binds) == 0 {
			return hs
		}
		for i := range hs {
			hs[i].handlerArgs = mergeHandlerArgBinds(hs[i].handlerArgs, binds)
		}
		return hs
	}

	if strs := p.callFactoryStrMap(pkg, call); len(strs) > 0 {
		p.pushFactoryStrs(strs)
		defer p.popFactoryStrs()
	}

	// Unwrap middleware / stdlib wrappers (TimeoutHandler, StripPrefix, …)
	// by resolving arguments the callee actually invokes.
	for i, a := range sc.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		add(attachBinds(p.resolveHandler(pkg, a, depth+1)))
	}

	// Factory: search() http.HandlerFunc { return func(...) { ... } }
	// Immediately invoked function literals are constructors too.
	if bodyPkg, body, _, fn := p.constructorCallBody(pkg, call); body != nil {
		fromRet := p.factoryReturns(bodyPkg, body, depth+1, resultIdx)
		if len(fromRet) > 0 {
			add(p.attachFactoryBinds(fromRet, binds, bodyPkg, body))
		} else if len(out) == 0 && resultIdx < 0 {
			name := "funcLit"
			if decl, ok := fn.(*ast.FuncDecl); ok && decl.Name != nil {
				name = decl.Name.Name
			}
			add([]resolvedHandler{{
				pkg:         bodyPkg,
				file:        p.fileContaining(bodyPkg, body.Pos()),
				body:        body,
				fn:          fn,
				name:        name,
				handlerArgs: binds,
			}})
		}
	}
	return out
}

func (p *Program) attachFactoryBinds(hs []resolvedHandler, binds map[types.Object]handlerArgBind, pkg *packages.Package, body *ast.BlockStmt) []resolvedHandler {
	if len(binds) == 0 || len(hs) == 0 {
		return hs
	}
	drop := p.factoryAssignedParams(pkg, body, binds)
	filtered := binds
	if len(drop) > 0 {
		filtered = map[types.Object]handlerArgBind{}
		for obj, bind := range binds {
			if drop[obj] {
				continue
			}
			filtered[obj] = bind
		}
		if len(filtered) == 0 {
			return hs
		}
	}
	for i := range hs {
		hs[i].handlerArgs = mergeHandlerArgBinds(hs[i].handlerArgs, filtered)
	}
	return hs
}

func (p *Program) factoryAssignedParams(pkg *packages.Package, body *ast.BlockStmt, binds map[types.Object]handlerArgBind) map[types.Object]bool {
	if body == nil || len(binds) == 0 || pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	assigned := map[types.Object]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range as.Lhs {
			id, ok := unparen(lhs).(*ast.Ident)
			if !ok {
				continue
			}
			obj := pkg.TypesInfo.ObjectOf(id)
			if obj == nil {
				continue
			}
			if _, ok := binds[obj]; ok {
				assigned[obj] = true
			}
		}
		return true
	})
	if len(assigned) == 0 {
		return nil
	}
	return assigned
}

func (p *Program) pushFactoryStrs(m map[types.Object]string) {
	p.factoryStrStack = append(p.factoryStrStack, m)
}

func (p *Program) popFactoryStrs() {
	n := len(p.factoryStrStack)
	if n == 0 {
		return
	}
	p.factoryStrStack = p.factoryStrStack[:n-1]
}

func (p *Program) callFactoryStrMap(pkg *packages.Package, call *ast.CallExpr) map[types.Object]string {
	if pkg == nil || call == nil {
		return nil
	}
	offset := methodExprArgOffset(pkg, call)
	var objs []types.Object
	if fn := p.calleeFunc(pkg, call); fn != nil {
		if sig, ok := fn.Type().(*types.Signature); ok {
			params := sig.Params()
			for i := 0; i < params.Len(); i++ {
				objs = append(objs, params.At(i))
			}
		}
	} else if lit := p.calleeLocalFuncLit(pkg, call); lit != nil {
		objs = astParamObjects(pkg, lit)
	}
	if len(objs) == 0 {
		return nil
	}
	out := map[types.Object]string{}
	for i, obj := range objs {
		argIdx := i + offset
		if argIdx >= len(call.Args) || obj == nil || !isStringType(obj.Type()) {
			continue
		}
		s, ok := p.factoryStringOf(pkg, call.Args[argIdx])
		if !ok {
			continue
		}
		out[obj] = s
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *Program) factoryStringOf(pkg *packages.Package, expr ast.Expr) (string, bool) {
	if pkg == nil || expr == nil {
		return "", false
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok && pkg.TypesInfo != nil {
		obj := pkg.TypesInfo.ObjectOf(id)
		if obj != nil {
			for i := len(p.factoryStrStack) - 1; i >= 0; i-- {
				if s, ok := p.factoryStrStack[i][obj]; ok {
					return s, true
				}
			}
			if _, isConst := obj.(*types.Const); isConst {
				return p.stringValue(pkg, expr)
			}
			if len(p.factoryStrStack) > 0 {
				return "", false
			}
		}
	}
	return p.stringValue(pkg, expr)
}

func (p *Program) factoryCond(pkg *packages.Package, expr ast.Expr) tribool {
	if expr == nil {
		return triUnknown
	}
	expr = unparen(expr)
	be, isBin := expr.(*ast.BinaryExpr)
	if isBin {
		if be.Op == token.LAND {
			return triAnd(p.factoryCond(pkg, be.X), p.factoryCond(pkg, be.Y))
		}
		if be.Op == token.LOR {
			return triOr(p.factoryCond(pkg, be.X), p.factoryCond(pkg, be.Y))
		}
		if be.Op == token.EQL || be.Op == token.NEQ {
			left, lok := p.factoryStringOf(pkg, be.X)
			right, rok := p.factoryStringOf(pkg, be.Y)
			if !lok || !rok {
				return triUnknown
			}
			eq := left == right
			if be.Op == token.EQL {
				if eq {
					return triTrue
				}
				return triFalse
			}
			if eq {
				return triFalse
			}
			return triTrue
		}
		return triUnknown
	}
	un, isUn := expr.(*ast.UnaryExpr)
	if isUn && un.Op == token.NOT {
		return triNot(p.factoryCond(pkg, un.X))
	}
	return triUnknown
}

func (p *Program) factoryReturns(pkg *packages.Package, body *ast.BlockStmt, depth int, resultIdx int) []resolvedHandler {
	if body == nil {
		return nil
	}
	p.dropMutatedFactoryStrs(pkg, body)
	var out []resolvedHandler
	p.walkFactoryStmts(pkg, body.List, depth, resultIdx, &out)
	return out
}

func (p *Program) dropMutatedFactoryStrs(pkg *packages.Package, body ast.Node) {
	if body == nil || pkg == nil || pkg.TypesInfo == nil || len(p.factoryStrStack) == 0 {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch e := n.(type) {
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				p.deleteFactoryStrAll(pkg, e.X)
			}
		case *ast.AssignStmt:
			for _, lhs := range e.Lhs {
				lhs = unparen(lhs)
				if star, ok := lhs.(*ast.StarExpr); ok {
					p.deleteFactoryStrAll(pkg, star.X)
					continue
				}
				p.deleteFactoryStrAll(pkg, lhs)
			}
		case *ast.IncDecStmt:
			p.deleteFactoryStrAll(pkg, e.X)
		}
		return true
	})
}

func (p *Program) deleteFactoryStrAll(pkg *packages.Package, lhs ast.Expr) {
	if pkg == nil || pkg.TypesInfo == nil {
		return
	}
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok {
		return
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return
	}
	for _, frame := range p.factoryStrStack {
		delete(frame, obj)
	}
}

func (p *Program) walkFactoryStmts(pkg *packages.Package, stmts []ast.Stmt, depth int, resultIdx int, out *[]resolvedHandler) bool {
	for _, stmt := range stmts {
		if p.walkFactoryStmt(pkg, stmt, depth, resultIdx, out) {
			return true
		}
	}
	return false
}

func (p *Program) walkFactoryStmt(pkg *packages.Package, stmt ast.Stmt, depth int, resultIdx int, out *[]resolvedHandler) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		*out = append(*out, p.resolveFactoryReturn(pkg, s, depth, resultIdx)...)
		return true
	case *ast.BlockStmt:
		return p.walkFactoryStmts(pkg, s.List, depth, resultIdx, out)
	case *ast.LabeledStmt:
		return p.walkFactoryStmt(pkg, s.Stmt, depth, resultIdx, out)
	case *ast.IfStmt:
		return p.walkFactoryIf(pkg, s, depth, resultIdx, out)
	case *ast.AssignStmt:
		p.applyFactoryStrAssign(pkg, s)
		return false
	}
	p.collectFactoryReturns(pkg, stmt, depth, resultIdx, out)
	return false
}

func (p *Program) applyFactoryStrAssign(pkg *packages.Package, as *ast.AssignStmt) {
	if as == nil || pkg == nil || pkg.TypesInfo == nil || len(p.factoryStrStack) == 0 {
		return
	}
	cur := p.factoryStrStack[len(p.factoryStrStack)-1]
	if len(cur) == 0 {
		return
	}
	if as.Tok != token.ASSIGN && as.Tok != token.DEFINE {
		for _, lhs := range as.Lhs {
			p.deleteFactoryStrAll(pkg, lhs)
		}
		return
	}
	tuple := len(as.Rhs) == 1 && len(as.Lhs) > 1
	type pendingStr struct {
		obj types.Object
		s   string
		ok  bool
	}
	var pending []pendingStr
	for i, lhs := range as.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok {
			continue
		}
		obj := pkg.TypesInfo.ObjectOf(id)
		if obj == nil {
			continue
		}
		if _, tracked := cur[obj]; !tracked {
			continue
		}
		if tuple || i >= len(as.Rhs) {
			pending = append(pending, pendingStr{obj: obj})
			continue
		}
		s, ok := p.factoryStringOf(pkg, as.Rhs[i])
		pending = append(pending, pendingStr{obj: obj, s: s, ok: ok})
	}
	for _, item := range pending {
		if item.ok {
			cur[item.obj] = item.s
		} else {
			for _, frame := range p.factoryStrStack {
				delete(frame, item.obj)
			}
		}
	}
}

func (p *Program) snapshotFactoryStrs() map[types.Object]string {
	if len(p.factoryStrStack) == 0 {
		return nil
	}
	return cloneObjStrMap(p.factoryStrStack[len(p.factoryStrStack)-1])
}

func (p *Program) restoreFactoryStrs(m map[types.Object]string) {
	if len(p.factoryStrStack) == 0 {
		return
	}
	p.factoryStrStack[len(p.factoryStrStack)-1] = cloneObjStrMap(m)
}

func joinFactoryStrMaps(a, b map[types.Object]string) map[types.Object]string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	out := map[types.Object]string{}
	for k, va := range a {
		if vb, ok := b[k]; ok && va == vb {
			out[k] = va
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *Program) walkFactoryIf(pkg *packages.Package, s *ast.IfStmt, depth int, resultIdx int, out *[]resolvedHandler) bool {
	if s == nil {
		return false
	}
	if s.Init != nil {
		p.walkFactoryStmt(pkg, s.Init, depth, resultIdx, out)
	}
	reach := p.factoryCond(pkg, s.Cond)
	if reach == triTrue {
		return p.walkFactoryStmts(pkg, blockStmts(s.Body), depth, resultIdx, out)
	}
	if reach == triFalse {
		return p.walkFactoryStmt(pkg, s.Else, depth, resultIdx, out)
	}
	snap := p.snapshotFactoryStrs()
	thenRet := p.walkFactoryStmts(pkg, blockStmts(s.Body), depth, resultIdx, out)
	thenStrs := p.snapshotFactoryStrs()
	p.restoreFactoryStrs(snap)
	elseRet := p.walkFactoryStmt(pkg, s.Else, depth, resultIdx, out)
	elseStrs := p.snapshotFactoryStrs()
	if thenRet && elseRet {
		p.restoreFactoryStrs(snap)
		return true
	}
	if thenRet {
		p.restoreFactoryStrs(elseStrs)
		return false
	}
	if elseRet {
		p.restoreFactoryStrs(thenStrs)
		return false
	}
	p.restoreFactoryStrs(joinFactoryStrMaps(thenStrs, elseStrs))
	return false
}

func blockStmts(b *ast.BlockStmt) []ast.Stmt {
	if b == nil {
		return nil
	}
	return b.List
}

func (p *Program) collectFactoryReturns(pkg *packages.Package, n ast.Node, depth int, resultIdx int, out *[]resolvedHandler) {
	if n == nil {
		return
	}
	ast.Inspect(n, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if _, isLit := node.(*ast.FuncLit); isLit {
			return false
		}
		ret, ok := node.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		*out = append(*out, p.resolveFactoryReturn(pkg, ret, depth, resultIdx)...)
		return true
	})
}

func (p *Program) resolveFactoryReturn(pkg *packages.Package, ret *ast.ReturnStmt, depth int, resultIdx int) []resolvedHandler {
	if ret == nil || len(ret.Results) == 0 {
		return nil
	}
	if resultIdx >= 0 {
		if len(ret.Results) == 1 {
			expr := unparen(ret.Results[0])
			if call, ok := expr.(*ast.CallExpr); ok {
				return p.resolveCallHandlerAt(pkg, call, depth, resultIdx)
			}
			if resultIdx == 0 {
				return p.resolveHandler(pkg, expr, depth)
			}
			return nil
		}
		if resultIdx < len(ret.Results) {
			return p.resolveHandler(pkg, ret.Results[resultIdx], depth)
		}
		return nil
	}
	var out []resolvedHandler
	for _, r := range ret.Results {
		out = append(out, p.resolveHandler(pkg, r, depth)...)
	}
	return out
}

func (p *Program) resolveObjHandler(pkg *packages.Package, obj types.Object, name string, depth int) []resolvedHandler {
	if obj == nil {
		// Name search in this package.
		if decl := findFuncByName(pkg, name); decl != nil {
			return []resolvedHandler{{
				pkg:  pkg,
				file: p.fileContaining(pkg, decl.Pos()),
				body: decl.Body,
				fn:   decl,
				name: decl.Name.Name,
			}}
		}
		return nil
	}
	switch obj := obj.(type) {
	case *types.Func:
		if pkg2, decl := p.findFuncDecl(obj); decl != nil {
			return []resolvedHandler{{
				pkg:  pkg2,
				file: p.fileContaining(pkg2, decl.Pos()),
				body: decl.Body,
				fn:   decl,
				name: decl.Name.Name,
			}}
		}
	case *types.Var:
		// Package-level var assigned a handler.
		if decl := findVarAssign(pkg, obj); decl != nil {
			return p.resolveHandler(pkg, decl, depth+1)
		}
		if !obj.IsField() {
			if expr := p.uniqueLocalInitExpr(obj); expr != nil {
				if _, ok := unparen(expr).(*ast.SelectorExpr); ok {
					if hs := p.resolveHandler(pkg, expr, depth+1); len(hs) > 0 {
						return hs
					}
				}
			}
		}
		if lit := p.uniqueLocalFuncLit(pkg, obj); lit != nil {
			return p.resolveHandler(pkg, lit, depth+1)
		}
		if hs := p.resolveCollectionIndexInits(pkg, obj, depth); len(hs) > 0 {
			return hs
		}
		return p.resolveTypeHandler(pkg, obj.Type(), depth)
	}
	return nil
}

// uniqueLocalFuncLit returns the function literal that uniquely initializes
// obj when obj is a local variable assigned once. Reassigned variables are
// skipped conservatively. Declaration-only closures are excluded because
// they are never invoked through resolveObjHandler.
func (p *Program) uniqueLocalInitExpr(obj types.Object) ast.Expr {
	if obj == nil || p.varInits == nil {
		return nil
	}
	inits := p.varInits[obj]
	if len(inits) != 1 {
		return nil
	}
	return unparen(inits[0].expr)
}

func (p *Program) uniqueLocalFuncLit(pkg *packages.Package, obj types.Object) *ast.FuncLit {
	expr := p.uniqueLocalInitExpr(obj)
	if expr == nil {
		return nil
	}
	if lit, ok := expr.(*ast.FuncLit); ok {
		return lit
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || pkg == nil {
		return nil
	}
	if p.isNetHTTPHandlerFuncConversion(pkg, call) && len(call.Args) >= 1 {
		if lit, ok := unparen(call.Args[0]).(*ast.FuncLit); ok {
			return lit
		}
	}
	return nil
}

func (p *Program) shouldFollowHandlerArg(pkg *packages.Package, call *ast.CallExpr, argIdx int) bool {
	return p.shouldFollowHandlerArgSeen(pkg, call, argIdx, map[string]bool{})
}

func (p *Program) shouldFollowHandlerArgSeen(pkg *packages.Package, call *ast.CallExpr, argIdx int, seen map[string]bool) bool {
	if call == nil || argIdx < 0 || argIdx >= len(call.Args) {
		return false
	}
	if p.isNetHTTPHandlerFuncConversion(pkg, call) {
		return argIdx == 0
	}
	if idx, ok := p.knownNetHTTPHandlerWrapperArg(pkg, call); ok {
		return argIdx == idx
	}
	if p.isHandlerTypeConversion(pkg, call) {
		return argIdx == 0 && len(call.Args) == 1
	}
	if p.isGoKitNewServer(pkg, call) {
		return true
	}
	if p.calleeUsesHandlerArgSeen(pkg, call, argIdx, seen) {
		return true
	}
	if p.calleeHandlerBodyKnown(pkg, call) {
		return false
	}
	return p.exprIsHTTPHandlerValue(pkg, call.Args[argIdx])
}

func (p *Program) calleeUsesHandlerArg(pkg *packages.Package, call *ast.CallExpr, argIdx int) bool {
	return p.calleeUsesHandlerArgSeen(pkg, call, argIdx, map[string]bool{})
}

// calleeUsesHandlerArgSeen reports whether the callee invokes or returns the
// argument at argIdx, directly or by forwarding it to another function that
// does (for example ntfy's authorizeTopicWrite, which returns
// s.authorizeTopic(next, perm)).
func (p *Program) calleeUsesHandlerArgSeen(pkg *packages.Package, call *ast.CallExpr, argIdx int, seen map[string]bool) bool {
	paramIdx := argIdx - methodExprArgOffset(pkg, call)
	if paramIdx < 0 {
		return false
	}
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if p.funcUsesParamAt(ref.pkg, ref.decl, paramIdx, seen) {
			return true
		}
	}
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil {
		return p.funcUsesParamAt(pkg, lit, paramIdx, seen)
	}
	return false
}

func (p *Program) funcUsesParamAt(pkg *packages.Package, fn ast.Node, argIdx int, seen map[string]bool) bool {
	objs := astParamObjects(pkg, fn)
	paramIdx := astVariadicParamIndex(fn, argIdx, len(objs))
	if paramIdx < 0 || paramIdx >= len(objs) || objs[paramIdx] == nil {
		return false
	}
	if p.funcInvokesParamAt(pkg, fn, paramIdx) || p.funcReturnsParamAt(pkg, fn, paramIdx) {
		return true
	}
	body := funcBodyOf(fn)
	if body == nil {
		return false
	}
	key := strconv.Itoa(int(body.Pos())) + ":" + strconv.Itoa(paramIdx)
	if seen[key] {
		return false
	}
	seen[key] = true
	obj := objs[paramIdx]
	aliases := p.handlerParamAliases(pkg, fn, obj)
	live := p.liveNestedFuncLits(pkg, fn)
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit != fn && !live[lit] {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || p.exprIsHandlerAlias(pkg, unparen(call.Fun), aliases) {
			return true
		}
		for i, a := range call.Args {
			if !p.exprIsHandlerAlias(pkg, unparen(a), aliases) {
				continue
			}
			if p.shouldFollowHandlerArgSeen(pkg, call, i, seen) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func astVariadicParamIndex(fn ast.Node, argIdx, nParams int) int {
	if argIdx < 0 {
		return -1
	}
	if argIdx < nParams {
		return argIdx
	}
	if nParams == 0 || !astFuncIsVariadic(fn) {
		return -1
	}
	return nParams - 1
}

func astFuncIsVariadic(fn ast.Node) bool {
	var ft *ast.FuncType
	switch n := fn.(type) {
	case *ast.FuncDecl:
		ft = n.Type
	case *ast.FuncLit:
		ft = n.Type
	}
	if ft == nil || ft.Params == nil || len(ft.Params.List) == 0 {
		return false
	}
	last := ft.Params.List[len(ft.Params.List)-1]
	_, ok := last.Type.(*ast.Ellipsis)
	return ok
}

func (p *Program) calleeHandlerBodyKnown(pkg *packages.Package, call *ast.CallExpr) bool {
	if len(p.calleeFuncDecls(pkg, call)) > 0 {
		return true
	}
	return p.calleeLocalFuncLit(pkg, call) != nil
}

func (p *Program) calleeLocalFuncLit(pkg *packages.Package, call *ast.CallExpr) *ast.FuncLit {
	if call == nil {
		return nil
	}
	fun := unparen(call.Fun)
	if lit, ok := fun.(*ast.FuncLit); ok {
		return lit
	}
	id, ok := fun.(*ast.Ident)
	if !ok {
		return nil
	}
	return p.uniqueLocalFuncLit(pkg, p.objectOf(pkg, id))
}

func (p *Program) exprIsHTTPHandlerValue(pkg *packages.Package, expr ast.Expr) bool {
	t := p.typeOf(pkg, expr)
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if isHTTPHandlerType(t) || isHTTPHandlerFuncType(t) {
		return true
	}
	return lookupMethod(t, "ServeHTTP") != nil
}

func (p *Program) funcReturnsParamAt(pkg *packages.Package, fn ast.Node, argIdx int) bool {
	objs := astParamObjects(pkg, fn)
	if argIdx < 0 || argIdx >= len(objs) || objs[argIdx] == nil {
		return false
	}
	obj := objs[argIdx]
	body := funcBodyOf(fn)
	if body == nil {
		return false
	}
	aliases := p.handlerParamAliases(pkg, fn, obj)
	live := p.liveNestedFuncLits(pkg, fn)
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit != fn && !live[lit] {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		results := ret.Results
		if len(results) == 0 {
			// Bare return: only the owning function's named results
			// count. A nested FuncLit's return must not be attributed
			// to the outer function, and an unrelated named result
			// (for example (n int)) is not the handler parameter.
			owner := enclosingFunc(pkg, ret.Pos())
			if owner != fn {
				return true
			}
			for _, res := range namedResultVars(pkg, funcTypeOf(fn)) {
				if res != nil && aliases[res] {
					found = true
					return false
				}
			}
			return true
		}
		for _, r := range results {
			if p.exprIsHandlerAlias(pkg, unparen(r), aliases) {
				found = true
				return false
			}
			if p.returnedWrapperUsesParam(pkg, r, aliases) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (p *Program) knownNetHTTPHandlerWrapperArg(pkg *packages.Package, call *ast.CallExpr) (int, bool) {
	sc := p.resolveCall(pkg, call)
	if sc.PkgPath != pkgNetHTTP {
		return 0, false
	}
	switch sc.Name {
	case "TimeoutHandler", "MaxBytesHandler", "AllowQuerySemicolons":
		return 0, len(sc.Args) > 0
	case "StripPrefix":
		return 1, len(sc.Args) > 1
	default:
		return 0, false
	}
}

func (p *Program) isHandlerTypeConversion(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil || pkg.TypesInfo == nil || len(call.Args) != 1 {
		return false
	}
	fun := unwrapGenericInstantiation(pkg, call.Fun)
	tv, ok := pkg.TypesInfo.Types[fun]
	if !ok || !tv.IsType() {
		return false
	}
	return isHTTPHandlerType(tv.Type) || isHTTPHandlerFuncType(tv.Type)
}

func (p *Program) funcInvokesParamAt(pkg *packages.Package, fn ast.Node, argIdx int) bool {
	objs := astParamObjects(pkg, fn)
	if argIdx < 0 || argIdx >= len(objs) || objs[argIdx] == nil {
		return false
	}
	obj := objs[argIdx]
	body := funcBodyOf(fn)
	if body == nil {
		return false
	}
	aliases := p.handlerParamAliases(pkg, fn, obj)
	live := p.liveNestedFuncLits(pkg, fn)
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit != fn && !live[lit] {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if recv, ok := p.serveHTTPRecv(pkg, call); ok {
			if p.exprIsHandlerAlias(pkg, recv, aliases) {
				found = true
				return false
			}
			return true
		}
		if p.exprIsHandlerAlias(pkg, unparen(call.Fun), aliases) {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) handlerParamAliases(pkg *packages.Package, fn ast.Node, param types.Object) map[types.Object]bool {
	aliases := map[types.Object]bool{}
	if param != nil {
		aliases[param] = true
	}
	body := funcBodyOf(fn)
	if body == nil || pkg == nil {
		return aliases
	}
	live := p.liveNestedFuncLits(pkg, fn)
	for {
		changed := false
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn && !live[lit] {
				return false
			}
			switch s := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range s.Rhs {
					if !p.exprIsHandlerAlias(pkg, unparen(rhs), aliases) {
						continue
					}
					var lhs ast.Expr
					if len(s.Lhs) == 1 {
						lhs = s.Lhs[0]
					} else if i < len(s.Lhs) {
						lhs = s.Lhs[i]
					} else {
						continue
					}
					obj := p.objectOf(pkg, unparen(lhs))
					if obj == nil || aliases[obj] {
						continue
					}
					aliases[obj] = true
					changed = true
				}
			case *ast.DeclStmt:
				gd, ok := s.Decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.VAR {
					return true
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if i >= len(vs.Values) {
							continue
						}
						if !p.exprIsHandlerAlias(pkg, unparen(vs.Values[i]), aliases) {
							continue
						}
						obj := p.objectOf(pkg, name)
						if obj == nil || aliases[obj] {
							continue
						}
						aliases[obj] = true
						changed = true
					}
				}
			case *ast.RangeStmt:
				if !p.exprIsHandlerAlias(pkg, s.X, aliases) {
					return true
				}
				if s.Value != nil {
					obj := p.objectOf(pkg, unparen(s.Value))
					if obj != nil && !aliases[obj] {
						aliases[obj] = true
						changed = true
					}
				}
			}
			return true
		})
		if !changed {
			break
		}
	}
	return aliases
}

func (p *Program) exprIsHandlerAlias(pkg *packages.Package, expr ast.Expr, aliases map[types.Object]bool) bool {
	return p.exprIsHandlerAliasSeen(pkg, expr, aliases, nil)
}

func (p *Program) exprIsHandlerAliasSeen(pkg *packages.Package, expr ast.Expr, aliases map[types.Object]bool, seen map[ast.Expr]bool) bool {
	if expr == nil || len(aliases) == 0 {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = unparen(star.X)
	}
	if seen[expr] {
		return false
	}
	if seen == nil {
		seen = map[ast.Expr]bool{}
	}
	seen[expr] = true
	switch e := expr.(type) {
	case *ast.Ident:
		return aliases[p.objectOf(pkg, e)]
	case *ast.IndexExpr:
		if lit := p.collectionLitOf(pkg, e.X, 0); lit != nil {
			if elt, ok := p.collectionIndexValue(pkg, lit, e.Index); ok {
				return p.exprIsHandlerAliasSeen(pkg, elt, aliases, seen)
			}
			if p.collectionIndexProvenMissing(pkg, lit, e.Index) {
				// Known index or key is absent from this literal.
				// selected[1] of {h, fallback} must not count as using h.
				return false
			}
		} else if p.ambiguousCollectionIdent(pkg, e.X) {
			// Multiple reaching collection assignments. Do not treat the
			// collection variable as using the wrapper argument.
			return false
		}
		return p.exprIsHandlerAliasSeen(pkg, e.X, aliases, seen)
	case *ast.IndexListExpr:
		return p.exprIsHandlerAliasSeen(pkg, e.X, aliases, seen)
	case *ast.SelectorExpr:
		return p.selectorIsHandlerServeHTTP(pkg, e, aliases)
	case *ast.CompositeLit:
		// selected := []http.HandlerFunc{h} / map[string]http.HandlerFunc{"v1": h}
		// Nested composites may omit the inner type: [][]T{{h}}.
		if e.Type != nil && !p.isSliceArrayOrMapLit(pkg, e) {
			return false
		}
		for _, elt := range e.Elts {
			val := elt
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				val = kv.Value
			}
			if p.exprIsHandlerAliasSeen(pkg, val, aliases, seen) {
				return true
			}
		}
	}
	return false
}

// selectorIsHandlerServeHTTP reports whether expr is a method value
// next.ServeHTTP whose receiver is an alias of a tracked handler param.
func (p *Program) selectorIsHandlerServeHTTP(pkg *packages.Package, sel *ast.SelectorExpr, aliases map[types.Object]bool) bool {
	if sel == nil || sel.Sel == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	seln, ok := pkg.TypesInfo.Selections[sel]
	if !ok || seln == nil || seln.Kind() != types.MethodVal {
		return false
	}
	if seln.Obj() == nil || seln.Obj().Name() != "ServeHTTP" {
		return false
	}
	return p.exprIsHandlerAlias(pkg, sel.X, aliases)
}

func (p *Program) liveNestedFuncLits(pkg *packages.Package, fn ast.Node) map[*ast.FuncLit]bool {
	live := map[*ast.FuncLit]bool{}
	body := funcBodyOf(fn)
	if body == nil {
		return live
	}
	p.collectLiveFuncLits(pkg, fn, body, live)
	// Continue liveness discovery inside live literals so an immediately
	// invoked nested literal is found. Uncalled nested literals stay excluded.
	pending := make([]*ast.FuncLit, 0, len(live))
	seen := map[*ast.FuncLit]bool{}
	for lit := range live {
		pending = append(pending, lit)
	}
	for len(pending) > 0 {
		lit := pending[0]
		pending = pending[1:]
		if lit == nil || lit.Body == nil || seen[lit] {
			continue
		}
		seen[lit] = true
		before := len(live)
		p.collectLiveFuncLits(pkg, lit, lit.Body, live)
		if len(live) == before {
			continue
		}
		for nested := range live {
			if !seen[nested] {
				pending = append(pending, nested)
			}
		}
	}
	return live
}

func (p *Program) collectLiveFuncLits(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt, live map[*ast.FuncLit]bool) {
	if body == nil {
		return
	}
	assigned := map[types.Object][]*ast.FuncLit{}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
			return false
		}
		switch s := n.(type) {
		case *ast.ReturnStmt:
			for _, r := range s.Results {
				p.markLiveFuncLits(pkg, r, live)
			}
		case *ast.ExprStmt:
			p.markInvokedOrForwardedFuncLits(pkg, s.X, live)
		case *ast.AssignStmt:
			p.recordAssignedFuncLits(pkg, s, assigned, live)
			for _, rhs := range s.Rhs {
				p.markInvokedOrForwardedFuncLits(pkg, rhs, live)
			}
		case *ast.CallExpr:
			p.markInvokedOrForwardedFuncLits(pkg, s, live)
		}
		return true
	})
	used := map[types.Object]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
			return false
		}
		switch s := n.(type) {
		case *ast.ReturnStmt:
			for _, r := range s.Results {
				p.markUsedHandlerObj(pkg, r, used)
			}
		case *ast.CallExpr:
			p.markUsedHandlerObj(pkg, unparen(s.Fun), used)
			if recv, ok := p.serveHTTPRecv(pkg, s); ok {
				p.markUsedHandlerObj(pkg, recv, used)
			}
			for _, a := range s.Args {
				p.markUsedHandlerObj(pkg, a, used)
			}
		}
		return true
	})
	for obj, lits := range assigned {
		if !used[obj] {
			continue
		}
		for _, lit := range lits {
			live[lit] = true
		}
	}
}

func (p *Program) markLiveFuncLits(pkg *packages.Package, expr ast.Expr, live map[*ast.FuncLit]bool) {
	for _, lit := range p.funcLitsInHandlerExpr(pkg, expr) {
		live[lit] = true
	}
}

func (p *Program) markInvokedOrForwardedFuncLits(pkg *packages.Package, expr ast.Expr, live map[*ast.FuncLit]bool) {
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		live[lit] = true
	}
	// HandlerFunc / typed conversions construct a handler. The nested
	// literal is live only when that value is returned, invoked, or
	// forwarded — not when it is assigned and discarded.
	if p.isNetHTTPHandlerFuncConversion(pkg, call) || p.isHandlerTypeConversion(pkg, call) {
		return
	}
	if recv, ok := p.serveHTTPRecv(pkg, call); ok {
		p.markLiveFuncLits(pkg, recv, live)
	}
	p.markLiveFuncLits(pkg, unparen(call.Fun), live)
	for _, a := range call.Args {
		p.markLiveFuncLits(pkg, a, live)
	}
}

func (p *Program) recordAssignedFuncLits(pkg *packages.Package, s *ast.AssignStmt, assigned map[types.Object][]*ast.FuncLit, live map[*ast.FuncLit]bool) {
	if s == nil {
		return
	}
	for i, rhs := range s.Rhs {
		lits := p.funcLitsInHandlerExpr(pkg, rhs)
		if len(lits) == 0 {
			continue
		}
		var lhs ast.Expr
		if len(s.Lhs) == 1 {
			lhs = s.Lhs[0]
		} else if i < len(s.Lhs) {
			lhs = s.Lhs[i]
		} else {
			continue
		}
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		obj := p.objectOf(pkg, id)
		if obj == nil {
			continue
		}
		assigned[obj] = append(assigned[obj], lits...)
	}
}

func (p *Program) markUsedHandlerObj(pkg *packages.Package, expr ast.Expr, used map[types.Object]bool) {
	obj := p.objectOf(pkg, unparen(expr))
	if obj != nil {
		used[obj] = true
	}
}

func (p *Program) funcLitsInHandlerExpr(pkg *packages.Package, expr ast.Expr) []*ast.FuncLit {
	expr = unparen(expr)
	if expr == nil {
		return nil
	}
	if lit, ok := expr.(*ast.FuncLit); ok {
		return []*ast.FuncLit{lit}
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		if (p.isNetHTTPHandlerFuncConversion(pkg, call) || p.isHandlerTypeConversion(pkg, call)) && len(call.Args) > 0 {
			return p.funcLitsInHandlerExpr(pkg, call.Args[0])
		}
	}
	if lit := compositeLitOf(expr); lit != nil {
		var out []*ast.FuncLit
		for _, elt := range lit.Elts {
			val := elt
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				val = kv.Value
			}
			out = append(out, p.funcLitsInHandlerExpr(pkg, val)...)
		}
		return out
	}
	return nil
}

func (p *Program) returnedWrapperUsesParam(pkg *packages.Package, expr ast.Expr, aliases map[types.Object]bool) bool {
	lit := compositeLitOf(expr)
	if lit == nil {
		return false
	}
	fields := p.compositeHandlerFieldsBoundToParam(pkg, lit, aliases)
	if len(fields) == 0 {
		return false
	}
	return p.serveHTTPInvokesFields(pkg, p.typeOf(pkg, expr), fields)
}

func (p *Program) compositeHandlerFieldsBoundToParam(pkg *packages.Package, lit *ast.CompositeLit, aliases map[types.Object]bool) map[string]bool {
	fields := map[string]bool{}
	if lit == nil {
		return fields
	}
	st := structOf(p.typeOf(pkg, lit))
	for i, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			id, ok := kv.Key.(*ast.Ident)
			if !ok || !p.exprIsHandlerAlias(pkg, kv.Value, aliases) {
				continue
			}
			fields[id.Name] = true
			continue
		}
		if !p.exprIsHandlerAlias(pkg, elt, aliases) {
			continue
		}
		if st != nil && i < st.NumFields() {
			fields[st.Field(i).Name()] = true
		}
	}
	return fields
}

func (p *Program) serveHTTPInvokesFields(pkg *packages.Package, t types.Type, fields map[string]bool) bool {
	if len(fields) == 0 {
		return false
	}
	fn := lookupMethod(t, "ServeHTTP")
	if fn == nil {
		return false
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return false
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	recv := methodRecvObj(pkg2, decl)
	found := false
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		recvExpr, ok := p.serveHTTPRecv(pkg2, call)
		if !ok {
			return true
		}
		sel, ok := unparen(recvExpr).(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || !fields[sel.Sel.Name] {
			return true
		}
		if recv != nil && p.objectOf(pkg2, unparen(sel.X)) != recv {
			id, isID := unparen(sel.X).(*ast.Ident)
			if !isID || (recv.Name() != "" && id.Name != recv.Name()) {
				return true
			}
		}
		found = true
		return false
	})
	return found
}

func methodRecvObj(pkg *packages.Package, decl *ast.FuncDecl) types.Object {
	if decl == nil || decl.Recv == nil || len(decl.Recv.List) == 0 {
		return nil
	}
	names := decl.Recv.List[0].Names
	if len(names) == 0 {
		return nil
	}
	if pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	return pkg.TypesInfo.Defs[names[0]]
}

func (p *Program) resolveTypeHandler(pkg *packages.Package, t types.Type, depth int) []resolvedHandler {
	if t == nil {
		return nil
	}
	fn := lookupMethod(t, "ServeHTTP")
	if fn == nil {
		return nil
	}
	if pkg2, decl := p.findFuncDecl(fn); decl != nil {
		return []resolvedHandler{{
			pkg:  pkg2,
			file: p.fileContaining(pkg2, decl.Pos()),
			body: decl.Body,
			fn:   decl,
			name: "ServeHTTP",
		}}
	}
	return nil
}

func (p *Program) findFuncDecl(fn *types.Func) (*packages.Package, *ast.FuncDecl) {
	if p == nil || fn == nil {
		return nil, nil
	}
	p.ensureFuncDeclIndex()
	if hit, ok := p.funcDeclByObj[fn]; ok && funcDeclPkgOK(hit.pkg, fn) {
		return hit.pkg, hit.decl
	}
	if origin := fn.Origin(); origin != nil && origin != fn {
		if hit, ok := p.funcDeclByObj[origin]; ok && funcDeclPkgOK(hit.pkg, fn) {
			return hit.pkg, hit.decl
		}
	}
	if pos := fn.Pos(); pos.IsValid() {
		if hit, ok := p.funcDeclByPos[pos]; ok && funcDeclPkgOK(hit.pkg, fn) {
			return hit.pkg, hit.decl
		}
	}
	return nil, nil
}

func findFuncByName(pkg *packages.Package, name string) *ast.FuncDecl {
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Name.Name == name && fd.Recv == nil {
				return fd
			}
		}
	}
	return nil
}

func findVarAssign(pkg *packages.Package, obj types.Object) ast.Expr {
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, n := range vs.Names {
					if pkg.TypesInfo.Defs[n] == obj && i < len(vs.Values) {
						return vs.Values[i]
					}
				}
			}
		}
	}
	return nil
}
