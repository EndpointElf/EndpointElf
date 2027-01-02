package extract

import (
	"go/ast"
	"go/token"
)

type queryRejectArm struct {
	unreach bool
	saw     bool
	status  int
	choices []int
}

// noteRequiredQueryReject marks a query parameter required when the
// condition is a single empty/missing check and the matching arm writes
// a 4xx status and returns. Compound conditions (AND/OR), nested
// branches, defaults, and non-terminating writes stay optional.
func (in *inspector) noteRequiredQueryReject(cond ast.Expr, thenArm, elseArm queryRejectArm, sawBefore bool, statusBefore int, choicesBefore []int, hasElse bool) {
	if in.branchDepth > 0 || !in.queryReqLive {
		return
	}
	name, missingWhenTrue, ok := in.queryMissingCheck(cond)
	if !ok || name == "" {
		return
	}
	arm := thenArm
	if !missingWhenTrue {
		if !hasElse {
			return
		}
		arm = elseArm
	}
	if !branchWroteClientError(arm, sawBefore, statusBefore, choicesBefore) {
		return
	}
	in.addParams([]Param{{
		Name:     name,
		In:       InQuery,
		Required: true,
		Schema:   &Schema{Type: "string"},
	}})
}

// noteQueryReqLive clears the top-level required-query window after a
// returning if whose condition is not a pure empty/missing query check.
func (in *inspector) noteQueryReqLive(cond ast.Expr, bodyUnreach, elseUnreach, hasElse bool) {
	if in.branchDepth > 0 || !in.queryReqLive {
		return
	}
	if !bodyUnreach && (!hasElse || !elseUnreach) {
		return
	}
	if _, _, ok := in.queryMissingCheck(cond); ok {
		return
	}
	in.queryReqLive = false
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

func clearQueryRequired(params []Param) []Param {
	if len(params) == 0 {
		return params
	}
	out := make([]Param, len(params))
	copy(out, params)
	for i := range out {
		if out[i].In == InQuery {
			out[i].Required = false
		}
	}
	return out
}

// queryMissingCheck reports whether cond is a pure empty/missing test of
// one query parameter. missingWhenTrue is set when the condition being
// true means the parameter is absent or empty.
func (in *inspector) queryMissingCheck(expr ast.Expr) (name string, missingWhenTrue bool, ok bool) {
	if expr == nil {
		return "", false, false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			return "", false, false
		}
		if name, ok := in.queryHasName(e.X); ok {
			return name, true, true
		}
		name, missing, ok := in.queryMissingCheck(e.X)
		if !ok {
			return "", false, false
		}
		return name, !missing, true
	case *ast.CallExpr:
		name, ok := in.queryHasName(e)
		if !ok {
			return "", false, false
		}
		return name, false, true
	case *ast.BinaryExpr:
		return in.queryMissingBinary(e)
	default:
		return "", false, false
	}
}

func (in *inspector) queryMissingBinary(e *ast.BinaryExpr) (name string, missingWhenTrue bool, ok bool) {
	if e == nil || (e.Op != token.EQL && e.Op != token.NEQ) {
		return "", false, false
	}
	eq := e.Op == token.EQL
	if name, ok := in.queryValueName(e.X); ok && in.isEmptyString(e.Y) {
		return name, eq, true
	}
	if name, ok := in.queryValueName(e.Y); ok && in.isEmptyString(e.X) {
		return name, eq, true
	}
	if name, ok := in.lenOfQueryValue(e.X); ok && in.isZeroInt(e.Y) {
		return name, eq, true
	}
	if name, ok := in.lenOfQueryValue(e.Y); ok && in.isZeroInt(e.X) {
		return name, eq, true
	}
	return "", false, false
}

func (in *inspector) queryHasName(expr ast.Expr) (string, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if sc.Name != "Has" || !in.isQueryValues(sc.RecvExpr) || len(sc.Args) < 1 {
		return "", false
	}
	name, ok := in.queryArgString(sc.Args[0])
	if !ok || name == "" {
		return "", false
	}
	return name, true
}

func (in *inspector) lenOfQueryValue(expr ast.Expr) (string, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || !isPredeclaredLen(in.pkg, id) {
		return "", false
	}
	return in.queryValueName(call.Args[0])
}

func (in *inspector) isEmptyString(expr ast.Expr) bool {
	s, ok := in.stringValue(expr)
	return ok && s == ""
}

func (in *inspector) isZeroInt(expr ast.Expr) bool {
	n, ok := in.intValue(expr)
	return ok && n == 0
}
