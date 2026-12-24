package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// httpStatusByName maps net/http status constant names to codes.
var httpStatusByName = map[string]int{
	"StatusContinue":                      100,
	"StatusSwitchingProtocols":            101,
	"StatusProcessing":                    102,
	"StatusEarlyHints":                    103,
	"StatusOK":                            200,
	"StatusCreated":                       201,
	"StatusAccepted":                      202,
	"StatusNonAuthoritativeInfo":          203,
	"StatusNoContent":                     204,
	"StatusResetContent":                  205,
	"StatusPartialContent":                206,
	"StatusMultiStatus":                   207,
	"StatusAlreadyReported":               208,
	"StatusIMUsed":                        226,
	"StatusMultipleChoices":               300,
	"StatusMovedPermanently":              301,
	"StatusFound":                         302,
	"StatusSeeOther":                      303,
	"StatusNotModified":                   304,
	"StatusUseProxy":                      305,
	"StatusTemporaryRedirect":             307,
	"StatusPermanentRedirect":             308,
	"StatusBadRequest":                    400,
	"StatusUnauthorized":                  401,
	"StatusPaymentRequired":               402,
	"StatusForbidden":                     403,
	"StatusNotFound":                      404,
	"StatusMethodNotAllowed":              405,
	"StatusNotAcceptable":                 406,
	"StatusProxyAuthRequired":             407,
	"StatusRequestTimeout":                408,
	"StatusConflict":                      409,
	"StatusGone":                          410,
	"StatusLengthRequired":                411,
	"StatusPreconditionFailed":            412,
	"StatusRequestEntityTooLarge":         413,
	"StatusRequestURITooLong":             414,
	"StatusUnsupportedMediaType":          415,
	"StatusRequestedRangeNotSatisfiable":  416,
	"StatusExpectationFailed":             417,
	"StatusTeapot":                        418,
	"StatusMisdirectedRequest":            421,
	"StatusUnprocessableEntity":           422,
	"StatusLocked":                        423,
	"StatusFailedDependency":              424,
	"StatusTooEarly":                      425,
	"StatusUpgradeRequired":               426,
	"StatusPreconditionRequired":          428,
	"StatusTooManyRequests":               429,
	"StatusRequestHeaderFieldsTooLarge":   431,
	"StatusUnavailableForLegalReasons":    451,
	"StatusInternalServerError":           500,
	"StatusNotImplemented":                501,
	"StatusBadGateway":                    502,
	"StatusServiceUnavailable":            503,
	"StatusGatewayTimeout":                504,
	"StatusHTTPVersionNotSupported":       505,
	"StatusVariantAlsoNegotiates":         506,
	"StatusInsufficientStorage":           507,
	"StatusLoopDetected":                  508,
	"StatusNotExtended":                   510,
	"StatusNetworkAuthenticationRequired": 511,
}

// httpMethodByName maps net/http method constants to their values.
var httpMethodByName = map[string]string{
	"MethodGet":     "GET",
	"MethodHead":    "HEAD",
	"MethodPost":    "POST",
	"MethodPut":     "PUT",
	"MethodPatch":   "PATCH",
	"MethodDelete":  "DELETE",
	"MethodConnect": "CONNECT",
	"MethodOptions": "OPTIONS",
	"MethodTrace":   "TRACE",
}

func (p *Program) intValue(pkg *packages.Package, expr ast.Expr) (int, bool) {
	return p.evalInt(pkg, expr, nil, nil, 0)
}

func (p *Program) evalInt(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[types.Object]bool, depth int) (int, bool) {
	if expr == nil || pkg == nil || depth > maxStringDepth {
		return 0, false
	}
	expr = unparen(expr)
	if pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			if n, ok := constantToInt(tv.Value); ok {
				return n, true
			}
		}
	}
	expr = unparen(expr)
	if n, ok := p.boundIntValue(pkg, expr); ok {
		return n, true
	}
	if isUnsignedIntExpr(pkg, expr) {
		u, ok := p.evalUint64(pkg, expr, env, visiting, depth)
		if !ok {
			return 0, false
		}
		return intFromUint64(u), true
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT {
			n, err := strconv.Atoi(e.Value)
			return n, err == nil
		}
	case *ast.UnaryExpr:
		if e.Op == token.SUB {
			n, ok := p.evalInt(pkg, e.X, env, visiting, depth+1)
			if !ok {
				return 0, false
			}
			return applyExprIntType(pkg, e, -n), true
		}
	case *ast.BinaryExpr:
		l, ok1 := p.evalInt(pkg, e.X, env, visiting, depth+1)
		r, ok2 := p.evalInt(pkg, e.Y, env, visiting, depth+1)
		if !ok1 || !ok2 {
			return 0, false
		}
		var n int
		switch {
		case e.Op == token.ADD:
			n = l + r
		case e.Op == token.SUB:
			n = l - r
		case e.Op == token.MUL:
			n = l * r
		case e.Op == token.QUO:
			if r == 0 {
				return 0, false
			}
			n = l / r
		case e.Op == token.REM:
			if r == 0 {
				return 0, false
			}
			n = l % r
		default:
			return 0, false
		}
		return applyExprIntType(pkg, e, n), true
	case *ast.Ident:
		if pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
				if c, ok := obj.(*types.Const); ok {
					if n, ok := constantToInt(c.Val()); ok {
						return n, true
					}
				}
			}
		}
		if n, ok := httpStatusByName[e.Name]; ok {
			return n, true
		}
	case *ast.SelectorExpr:
		if n, ok := httpStatusByName[e.Sel.Name]; ok {
			if p.isPkgName(pkg, e.X, "net/http") {
				return n, true
			}
			// Fall back to the constant name even when types are incomplete.
			if ident, ok := e.X.(*ast.Ident); ok && (ident.Name == "http" || strings.HasSuffix(ident.Name, "http")) {
				return n, true
			}
		}
		if pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e.Sel); obj != nil {
				if c, ok := obj.(*types.Const); ok {
					if n, ok := constantToInt(c.Val()); ok {
						return n, true
					}
				}
			}
		}
	case *ast.CallExpr:
		if ident, ok := unparen(e.Fun).(*ast.Ident); ok && len(e.Args) == 1 && isPredeclaredLen(pkg, ident) {
			s, ok := p.evalString(pkg, e.Args[0], env, visiting, depth+1)
			if !ok {
				return 0, false
			}
			return len(s), true
		}
		// int(http.StatusOK) and similar conversions (with integer
		// narrowing). Ordinary function calls are left to status
		// resolution so their returned codes win.
		return p.evalConvertedInt(pkg, e, env, visiting, depth)
	}
	return 0, false
}

func isPredeclaredLen(pkg *packages.Package, ident *ast.Ident) bool {
	if pkg == nil || pkg.TypesInfo == nil || ident == nil {
		return false
	}
	return pkg.TypesInfo.ObjectOf(ident) == types.Universe.Lookup("len")
}

func applyExprIntType(pkg *packages.Package, e ast.Expr, n int) int {
	if pkg == nil || pkg.TypesInfo == nil || e == nil {
		return n
	}
	if tv, ok := pkg.TypesInfo.Types[e]; ok && tv.Type != nil {
		if conv, ok := convertToIntegerType(n, tv.Type); ok {
			return conv
		}
	}
	switch x := unparen(e).(type) {
	case *ast.UnaryExpr:
		if tv, ok := pkg.TypesInfo.Types[unparen(x.X)]; ok && tv.Type != nil {
			if conv, ok := convertToIntegerType(n, tv.Type); ok {
				return conv
			}
		}
	case *ast.BinaryExpr:
		if tv, ok := pkg.TypesInfo.Types[unparen(x.X)]; ok && tv.Type != nil {
			if conv, ok := convertToIntegerType(n, tv.Type); ok {
				return conv
			}
		}
		if tv, ok := pkg.TypesInfo.Types[unparen(x.Y)]; ok && tv.Type != nil {
			if conv, ok := convertToIntegerType(n, tv.Type); ok {
				return conv
			}
		}
	}
	return n
}

func (p *Program) methodValue(pkg *packages.Package, expr ast.Expr) (string, bool) {
	if s, ok := p.stringValue(pkg, expr); ok {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" {
			return s, true
		}
	}
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if m, ok := httpMethodByName[e.Sel.Name]; ok {
			return m, true
		}
	case *ast.Ident:
		if m, ok := httpMethodByName[e.Name]; ok {
			return m, true
		}
	}
	return "", false
}

// assignedMethodString is the exact string a handler assigns to r.Method.
// Registration processing still uses methodValue, which uppercases and trims.
func (p *Program) assignedMethodString(pkg *packages.Package, expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	if s, ok := p.stringValue(pkg, expr); ok && s != "" {
		return s, true
	}
	switch e := unparen(expr).(type) {
	case *ast.SelectorExpr:
		if m, ok := httpMethodByName[e.Sel.Name]; ok {
			return m, true
		}
	case *ast.Ident:
		if m, ok := httpMethodByName[e.Name]; ok {
			return m, true
		}
	}
	return "", false
}

func (p *Program) convertedIntValue(pkg *packages.Package, call *ast.CallExpr) (int, bool) {
	return p.evalConvertedInt(pkg, call, nil, nil, 0)
}

func (p *Program) evalConvertedInt(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[types.Object]bool, depth int) (int, bool) {
	if !isTypeConversion(pkg, call) {
		return 0, false
	}
	n, ok := p.evalInt(pkg, call.Args[0], env, visiting, depth+1)
	if !ok {
		return 0, false
	}
	return applyIntegerConversion(pkg, call, n)
}

func isTypeConversion(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || len(call.Args) != 1 {
		return false
	}
	fun := unparen(call.Fun)
	if pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	if tv, ok := pkg.TypesInfo.Types[fun]; ok && tv.IsType() {
		return true
	}
	var obj types.Object
	switch f := fun.(type) {
	case *ast.Ident:
		obj = pkg.TypesInfo.ObjectOf(f)
	case *ast.SelectorExpr:
		obj = pkg.TypesInfo.ObjectOf(f.Sel)
	}
	_, ok := obj.(*types.TypeName)
	return ok
}

func applyIntegerConversion(pkg *packages.Package, call *ast.CallExpr, n int) (int, bool) {
	var dest types.Type
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[call]; ok && tv.Type != nil {
			dest = tv.Type
		} else if tv, ok := pkg.TypesInfo.Types[unparen(call.Fun)]; ok && tv.Type != nil {
			dest = tv.Type
		}
	}
	if dest == nil {
		return 0, false
	}
	return convertToIntegerType(n, dest)
}

func convertToIntegerType(n int, dest types.Type) (int, bool) {
	if dest == nil {
		return 0, false
	}
	b, ok := types.Unalias(dest).Underlying().(*types.Basic)
	if !ok || b.Info()&types.IsInteger == 0 {
		return 0, false
	}
	bits := integerBitSize(b.Kind())
	if bits == 0 {
		return n, true
	}
	return truncateInt(n, bits, b.Info()&types.IsUnsigned == 0), true
}

func integerBitSize(kind types.BasicKind) uint {
	switch kind { //nolint:exhaustive // only fixed-width integers truncate
	case types.Int8, types.Uint8:
		return 8
	case types.Int16, types.Uint16:
		return 16
	case types.Int32, types.Uint32:
		return 32
	case types.Int64, types.Uint64:
		return 64
	default:
		return 0
	}
}

func truncateInt(n int, bits uint, signed bool) int {
	if bits == 0 || bits >= uint(strconv.IntSize) {
		return n
	}
	shift := strconv.IntSize - int(bits)
	if signed {
		return n << shift >> shift
	}
	mask := int(^uint(0) >> shift)
	return n & mask
}

func isUnsignedIntExpr(pkg *packages.Package, e ast.Expr) bool {
	if pkg == nil || pkg.TypesInfo == nil || e == nil {
		return false
	}
	tv, ok := pkg.TypesInfo.Types[e]
	if !ok || tv.Type == nil {
		return false
	}
	b, ok := types.Unalias(tv.Type).Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0 && b.Info()&types.IsUnsigned != 0
}

func exprIntBits(pkg *packages.Package, e ast.Expr) uint {
	if pkg == nil || pkg.TypesInfo == nil || e == nil {
		return 0
	}
	tv, ok := pkg.TypesInfo.Types[e]
	if !ok || tv.Type == nil {
		return 0
	}
	b, ok := types.Unalias(tv.Type).Underlying().(*types.Basic)
	if !ok {
		return 0
	}
	return integerBitSize(b.Kind())
}

func truncateUint(n uint64, bits uint) uint64 {
	if bits == 0 || bits >= 64 {
		return n
	}
	return n & ((uint64(1) << bits) - 1)
}

func constantToUint64(v constant.Value) (uint64, bool) {
	if v == nil || v.Kind() != constant.Int {
		return 0, false
	}
	return constant.Uint64Val(v)
}

func uint64Const(pkg *packages.Package, expr ast.Expr) (uint64, bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return 0, false
	}
	tv, ok := pkg.TypesInfo.Types[expr]
	if !ok || tv.Value == nil {
		return 0, false
	}
	return constantToUint64(tv.Value)
}

func intFromUint64(u uint64) int {
	return int(u) //nolint:gosec // G115: matches Go's int(uint64) conversion
}

func uint64FromInt(n int) uint64 {
	return uint64(n) //nolint:gosec // G115: two's-complement wrap matches Go conversion
}

func uint64BinOp(l, r uint64, op token.Token) (uint64, bool) {
	switch {
	case op == token.ADD:
		return l + r, true
	case op == token.SUB:
		return l - r, true
	case op == token.MUL:
		return l * r, true
	case op == token.QUO:
		if r == 0 {
			return 0, false
		}
		return l / r, true
	case op == token.REM:
		if r == 0 {
			return 0, false
		}
		return l % r, true
	case op == token.AND:
		return l & r, true
	case op == token.OR:
		return l | r, true
	case op == token.XOR:
		return l ^ r, true
	case op == token.AND_NOT:
		return l &^ r, true
	case op == token.SHL:
		if r >= 64 {
			return 0, true
		}
		return l << r, true
	case op == token.SHR:
		if r >= 64 {
			return 0, true
		}
		return l >> r, true
	default:
		return 0, false
	}
}

func (p *Program) evalUint64(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[types.Object]bool, depth int) (uint64, bool) {
	if expr == nil || pkg == nil || depth > maxStringDepth {
		return 0, false
	}
	expr = unparen(expr)
	if u, ok := uint64Const(pkg, expr); ok {
		return truncateUint(u, exprIntBits(pkg, expr)), true
	}
	if n, ok := p.boundIntValue(pkg, expr); ok {
		return truncateUint(uint64FromInt(n), exprIntBits(pkg, expr)), true
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return 0, false
		}
		u, err := strconv.ParseUint(e.Value, 0, 64)
		if err != nil {
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	case *ast.UnaryExpr:
		u, ok := p.evalUnsignedOperand(pkg, e.X, env, visiting, depth+1)
		if !ok {
			return 0, false
		}
		switch {
		case e.Op == token.SUB:
			u = 0 - u
		case e.Op == token.XOR:
			u = ^u
		default:
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	case *ast.BinaryExpr:
		l, ok1 := p.evalUnsignedOperand(pkg, e.X, env, visiting, depth+1)
		r, ok2 := p.evalUnsignedOperand(pkg, e.Y, env, visiting, depth+1)
		if !ok1 || !ok2 {
			return 0, false
		}
		n, ok := uint64BinOp(l, r, e.Op)
		if !ok {
			return 0, false
		}
		return truncateUint(n, exprIntBits(pkg, e)), true
	case *ast.CallExpr:
		if !isTypeConversion(pkg, e) || len(e.Args) != 1 {
			return 0, false
		}
		u, ok := p.evalUnsignedOperand(pkg, e.Args[0], env, visiting, depth+1)
		if !ok {
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	}
	return 0, false
}

func (p *Program) evalUnsignedOperand(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[types.Object]bool, depth int) (uint64, bool) {
	if isUnsignedIntExpr(pkg, expr) {
		return p.evalUint64(pkg, expr, env, visiting, depth)
	}
	if u, ok := uint64Const(pkg, expr); ok {
		return u, true
	}
	n, ok := p.evalInt(pkg, expr, env, visiting, depth)
	if !ok {
		return 0, false
	}
	return uint64FromInt(n), true
}

func constantToInt(v constant.Value) (int, bool) {
	if v == nil {
		return 0, false
	}
	switch v.Kind() {
	case constant.Int:
		n, ok := constant.Int64Val(v)
		return int(n), ok
	case constant.Unknown, constant.Bool, constant.String, constant.Float, constant.Complex:
		if s := v.ExactString(); s != "" {
			n, err := strconv.Atoi(s)
			return n, err == nil
		}
	}
	return 0, false
}

func statusText(code int) string {
	if s, ok := statusTextByCode[code]; ok {
		return s
	}
	return "Response"
}

var statusTextByCode = map[int]string{
	100: "Continue",
	101: "Switching Protocols",
	200: "OK",
	201: "Created",
	202: "Accepted",
	204: "No Content",
	206: "Partial Content",
	301: "Moved Permanently",
	302: "Found",
	303: "See Other",
	304: "Not Modified",
	307: "Temporary Redirect",
	308: "Permanent Redirect",
	400: "Bad Request",
	401: "Unauthorized",
	403: "Forbidden",
	404: "Not Found",
	405: "Method Not Allowed",
	409: "Conflict",
	410: "Gone",
	412: "Precondition Failed",
	413: "Request Entity Too Large",
	415: "Unsupported Media Type",
	422: "Unprocessable Entity",
	429: "Too Many Requests",
	500: "Internal Server Error",
	501: "Not Implemented",
	502: "Bad Gateway",
	503: "Service Unavailable",
	504: "Gateway Timeout",
}
