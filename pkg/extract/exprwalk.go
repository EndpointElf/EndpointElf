package extract

import "go/ast"

// walkNestedExpr descends into expression nodes that walkExpr does not handle
// directly, so helper calls inside composite literals and similar positions
// are followed the same way as calls in statements.
func (in *inspector) walkNestedExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			in.walkExpr(elt)
		}
	case *ast.KeyValueExpr:
		in.walkExpr(e.Key)
		in.walkExpr(e.Value)
	case *ast.StarExpr:
		in.walkExpr(e.X)
	case *ast.SliceExpr:
		in.walkExpr(e.X)
		in.walkExpr(e.Low)
		in.walkExpr(e.High)
		in.walkExpr(e.Max)
	case *ast.TypeAssertExpr:
		in.walkExpr(e.X)
	case *ast.IndexListExpr:
		in.walkExpr(e.X)
		for _, idx := range e.Indices {
			in.walkExpr(idx)
		}
	}
}

// walkCallArgs walks every argument as a general expression so helper calls
// nested in composite-literal arguments (and similar) are not missed.
// The selector receiver is walked by handleCall before this call, so it is
// not walked again here (a second walk would re-apply receiver mutations).
// CallExpr arguments are walked here once; handleCall must not walk them again.
func (in *inspector) walkCallArgs(call *ast.CallExpr) {
	if call == nil {
		return
	}
	for _, a := range call.Args {
		if lit, ok := unparen(a).(*ast.FuncLit); ok {
			// A function-literal argument need not execute (e.g.
			// _ = http.HandlerFunc(func...)). Keep documented
			// params/responses; merge auth only when inspectCallee
			// follows an invoked callback (ServeHTTP, middleware
			// factory inner, IIFE) or the literal is the registered
			// request handler.
			in.mergeNestedFuncLit(lit, false)
			continue
		}
		in.walkExpr(a)
	}
}

func (in *inspector) walkSendStmt(s *ast.SendStmt) {
	if s == nil {
		return
	}
	in.walkExpr(s.Chan)
	in.walkExpr(s.Value)
}
