package extract

import (
	"go/ast"
	"go/token"
	"net/http"
)

type queryRejectArm struct {
	unreach   bool
	saw       bool
	status    int
	choices   []int
	nonClient bool
}

func committedNonClientState(saw bool, status int, choices []int) bool {
	if !saw {
		return false
	}
	return !clientErrorStatusState(status, choices)
}

func (in *inspector) queryReqSrcOK(src queryReqSrc) bool {
	switch src {
	case queryReqSrcQuery:
		return true
	case queryReqSrcForm:
		return in.filterMethod == "" || in.filterMethod == http.MethodGet || in.filterMethod == http.MethodHead
	case queryReqSrcOther:
		return false
	default:
		return false
	}
}

func (in *inspector) mergeHelperParams(params []Param) {
	in.params = mergeParams(in.params, clearInferredQueryRequired(params))
}

func (in *inspector) noteNonClientReturn() {
	if in.returnIsClientError() {
		return
	}
	in.nonClientReturns++
	in.queryReqLive = false
}

func (in *inspector) returnIsClientError() bool {
	return clientErrorStatusState(in.activeStatus, in.statusChoices)
}

func clientErrorStatusState(status int, choices []int) bool {
	if isClientErrorStatus(status) {
		return true
	}
	if status != 0 || len(choices) == 0 {
		return false
	}
	for _, c := range choices {
		if !isClientErrorStatus(c) {
			return false
		}
	}
	return true
}

// noteRequiredQueryReject marks a query parameter required when the
// pre-arm classification is a single empty/missing check and the matching
// arm writes a 4xx status on every exit. Compound conditions (AND/OR),
// nested branches, defaults, and non-terminating writes stay optional.
func (in *inspector) noteRequiredQueryReject(name string, missingWhenTrue, ok, liveBefore, form bool, thenArm queryRejectArm, sawBefore bool, statusBefore int, choicesBefore []int) {
	if in.branchDepth > 0 || in.queryReqCond > 0 || !liveBefore || in.deferDepth > 0 || in.queryHasGoto {
		return
	}
	if committedNonClientState(sawBefore, statusBefore, choicesBefore) {
		return
	}
	if !ok || name == "" || !missingWhenTrue {
		return
	}
	arm := thenArm
	if arm.nonClient {
		return
	}
	if !branchWroteClientError(arm, sawBefore, statusBefore, choicesBefore) {
		return
	}
	in.addParams([]Param{{
		Name:          name,
		In:            InQuery,
		Required:      true,
		queryInferred: true,
		formInferred:  form,
		Schema:        &Schema{Type: "string"},
	}})
}

func branchWroteClientError(arm queryRejectArm, sawBefore bool, statusBefore int, choicesBefore []int) bool {
	if !arm.unreach || !arm.saw {
		return false
	}
	sameStatus := arm.status == statusBefore && intListsEqual(arm.choices, choicesBefore)
	if arm.saw == sawBefore && sameStatus {
		return false
	}
	if isClientErrorStatus(arm.status) {
		return true
	}
	if arm.status != 0 || len(arm.choices) == 0 {
		return false
	}
	for _, c := range arm.choices {
		if !isClientErrorStatus(c) {
			return false
		}
	}
	return true
}

func isClientErrorStatus(code int) bool {
	return code >= 400 && code <= 499
}

func childHasNonClientResponse(child handlerInfo) bool {
	if child.finalStatus > 0 && !isClientErrorStatus(child.finalStatus) {
		return true
	}
	for _, c := range child.finalStatuses {
		if c > 0 && !isClientErrorStatus(c) {
			return true
		}
	}
	for _, r := range child.responses {
		if r.Status > 0 && !isClientErrorStatus(r.Status) {
			return true
		}
	}
	return false
}

func intListsEqual(a, b []int) bool {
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

func clearInferredQueryRequired(params []Param) []Param {
	if len(params) == 0 {
		return params
	}
	out := make([]Param, len(params))
	copy(out, params)
	changed := false
	for i := range out {
		if out[i].In != InQuery || !out[i].queryInferred {
			continue
		}
		out[i].Required = false
		out[i].queryInferred = false
		out[i].formInferred = false
		changed = true
	}
	if !changed {
		return params
	}
	return out
}

func mergeRequiredFlags(dst, src Param) (required, inferred, form bool) {
	required = dst.Required || src.Required
	if !required {
		return false, false, false
	}
	dstOther := dst.Required && !dst.queryInferred
	srcOther := src.Required && !src.queryInferred
	if dstOther || srcOther {
		return true, false, false
	}
	inferred = dst.queryInferred || src.queryInferred
	dstQuery := dst.queryInferred && !dst.formInferred
	srcQuery := src.queryInferred && !src.formInferred
	if dstQuery || srcQuery {
		return required, inferred, false
	}
	form = dst.formInferred || src.formInferred
	return required, inferred, form
}

func applyFormQueryRequired(params []Param, method string) []Param {
	if len(params) == 0 {
		return params
	}
	keep := method == http.MethodGet || method == http.MethodHead
	out := make([]Param, len(params))
	copy(out, params)
	changed := false
	for i := range out {
		if !out[i].formInferred || out[i].In != InQuery {
			continue
		}
		if keep {
			out[i].Required = true
		} else {
			out[i].Required = false
			out[i].queryInferred = false
			out[i].formInferred = false
		}
		changed = true
	}
	if !changed {
		return params
	}
	return out
}

// queryMissingCheck reports whether cond is a pure empty/missing test of
// one query parameter. missingWhenTrue is set when the condition being
// true means the parameter is absent or empty.
func (in *inspector) queryMissingCheck(expr ast.Expr) (name string, missingWhenTrue bool, form bool, ok bool) {
	if expr == nil {
		return "", false, false, false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			return "", false, false, false
		}
		if name, ok := in.queryHasName(e.X); ok {
			return name, true, false, true
		}
		name, missing, form, ok := in.queryMissingCheck(e.X)
		if !ok {
			return "", false, false, false
		}
		return name, !missing, form, true
	case *ast.CallExpr:
		name, ok := in.queryHasName(e)
		if !ok {
			return "", false, false, false
		}
		return name, false, false, true
	case *ast.BinaryExpr:
		return in.queryMissingBinary(e)
	default:
		return "", false, false, false
	}
}

func (in *inspector) queryMissingBinary(e *ast.BinaryExpr) (name string, missingWhenTrue bool, form bool, ok bool) {
	if e == nil || (e.Op != token.EQL && e.Op != token.NEQ) {
		return "", false, false, false
	}
	eq := e.Op == token.EQL
	if b, ok := in.queryReqValueBind(e.X); ok && in.isEmptyString(e.Y) {
		return b.name, eq, b.src == queryReqSrcForm, true
	}
	if b, ok := in.queryReqValueBind(e.Y); ok && in.isEmptyString(e.X) {
		return b.name, eq, b.src == queryReqSrcForm, true
	}
	if b, ok := in.lenOfQueryValue(e.X); ok && in.isZeroInt(e.Y) {
		return b.name, eq, b.src == queryReqSrcForm, true
	}
	if b, ok := in.lenOfQueryValue(e.Y); ok && in.isZeroInt(e.X) {
		return b.name, eq, b.src == queryReqSrcForm, true
	}
	return "", false, false, false
}

func (in *inspector) queryReqValueBind(expr ast.Expr) (queryValueBind, bool) {
	b, ok := in.queryValueBindOf(expr)
	if !ok || b.name == "" || !in.queryReqSrcOK(b.src) {
		return queryValueBind{}, false
	}
	return b, true
}

func (in *inspector) queryHasName(expr ast.Expr) (string, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if sc.Name != "Has" || !in.isQueryValues(sc.RecvExpr) || !in.isNetURLValuesMethod(call, sc) || len(sc.Args) < 1 {
		return "", false
	}
	if in.queryValuesMutated(sc.RecvExpr) {
		return "", false
	}
	name, ok := in.queryArgString(sc.Args[0])
	if !ok || name == "" {
		return "", false
	}
	return name, true
}

func (in *inspector) lenOfQueryValue(expr ast.Expr) (queryValueBind, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return queryValueBind{}, false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || !isPredeclaredLen(in.pkg, id) {
		return queryValueBind{}, false
	}
	return in.queryReqValueBind(call.Args[0])
}

func (in *inspector) isEmptyString(expr ast.Expr) bool {
	s, ok := in.stringValue(expr)
	return ok && s == ""
}

func (in *inspector) isZeroInt(expr ast.Expr) bool {
	n, ok := in.intValue(expr)
	return ok && n == 0
}

// simpleQueryRejectBody reports a straight-line missing-value arm that
// directly writes a 4xx status and returns. User helpers, nested
// control flow, and other statements keep the parameter optional.
func (in *inspector) simpleQueryRejectBody(body *ast.BlockStmt) bool {
	if body == nil || len(body.List) == 0 {
		return false
	}
	wrote := false
	ret := false
	for _, stmt := range body.List {
		switch s := stmt.(type) {
		case *ast.ExprStmt:
			if !in.directClientErrorExpr(s.X) {
				return false
			}
			wrote = true
		case *ast.ReturnStmt:
			if len(s.Results) > 0 {
				return false
			}
			ret = true
		default:
			return false
		}
	}
	return wrote && ret
}

func (in *inspector) directClientErrorExpr(expr ast.Expr) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sc := in.p.resolveCall(in.pkg, call)
	switch sc.Name {
	case "Error":
		if (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 3 {
			return in.exprIsClientErrorStatus(sc.Args[2])
		}
	case "WriteHeader":
		if in.isWriterRecv(sc.RecvExpr) && len(sc.Args) >= 1 {
			return in.exprIsClientErrorStatus(sc.Args[0])
		}
	case "AbortWithStatus", "AbortWithStatusJSON", "AbortWithStatusPureJSON", "AbortWithError":
		if in.isGinContext(sc.RecvExpr) && len(sc.Args) >= 1 {
			return in.exprIsClientErrorStatus(sc.Args[0])
		}
	}
	return false
}

func (in *inspector) exprIsClientErrorStatus(expr ast.Expr) bool {
	codes := in.intValues(expr)
	if len(codes) == 0 {
		return false
	}
	for _, c := range codes {
		if !isClientErrorStatus(c) {
			return false
		}
	}
	return true
}
