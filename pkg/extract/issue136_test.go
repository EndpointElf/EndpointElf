package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue136ReturnedStatus(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue136", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	create := got["POST /create"]
	require.True(t, hasStatus(create, http.StatusCreated), "expected 201 from returned StatusCreated")
	require.True(t, hasStatus(create, http.StatusBadRequest), "expected 400 from returned StatusBadRequest")
	require.False(t, hasStatus(create, http.StatusOK), "every path writes 201 or 400; 200 must not be emitted")
	require.True(t, hasParam(create, extract.InQuery, "name"))
	require.False(t, hasStatus(create, http.StatusAccepted), "create must not pick up accept's 202")

	accept := got["POST /accept"]
	require.True(t, hasStatus(accept, http.StatusAccepted), "expected 202 from accept")
	require.False(t, hasStatus(accept, http.StatusCreated), "accept must not pick up create's 201")
	require.False(t, hasStatus(accept, http.StatusOK), "every path writes 202; 200 must not be emitted")

	typed := got["POST /typed"]
	require.True(t, hasStatus(typed, http.StatusCreated), "named integer constant 201 should bind")
	require.True(t, hasStatus(typed, http.StatusBadRequest), "named integer constant 400 should bind")
	require.False(t, hasStatus(typed, http.StatusOK))

	ignored := got["GET /ignored"]
	require.True(t, hasStatus(ignored, http.StatusOK), "ignored return leaves the implicit 200")
	require.False(t, hasStatus(ignored, http.StatusCreated), "ignored return must not infer 201")
	require.False(t, hasStatus(ignored, http.StatusBadRequest), "ignored return must not infer 400")

	ignoredWrite := got["GET /ignored-write"]
	require.True(t, hasStatus(ignoredWrite, http.StatusNoContent), "wrapper writes 204")
	require.False(t, hasStatus(ignoredWrite, http.StatusCreated), "ignored return must not infer 201")
	require.False(t, hasStatus(ignoredWrite, http.StatusBadRequest), "ignored return must not infer 400")
	require.False(t, hasStatus(ignoredWrite, http.StatusOK), "wrapper writes 204 on every path")

	dynamic := got["GET /dynamic"]
	require.True(t, hasStatus(dynamic, http.StatusOK), "ambiguous dynamic return stays generic")
	require.False(t, hasStatus(dynamic, http.StatusTeapot), "len(path) must not become a status")
	require.False(t, hasStatus(dynamic, http.StatusAccepted), "helper returns must not be inferred as statuses")

	secure := got["GET /secure"]
	require.True(t, hasStatus(secure, http.StatusUnauthorized), "withUser returns 401")
	require.True(t, hasStatus(secure, http.StatusCreated), "inner create 201 is forwarded")
	require.True(t, hasStatus(secure, http.StatusBadRequest), "inner create 400 is forwarded")
	require.False(t, hasStatus(secure, http.StatusOK), "every path writes a known non-200")

	fail := got["GET /fail"]
	require.True(t, hasStatus(fail, http.StatusBadRequest), "http.Error writes the returned 400")
	require.True(t, hasStatus(fail, http.StatusNoContent), "success writes the returned 204")
	require.False(t, hasStatus(fail, http.StatusOK), "every path writes 400 or 204")

	forward := got["POST /forward"]
	require.True(t, hasStatus(forward, http.StatusCreated), "forwarding closure should keep 201")
	require.True(t, hasStatus(forward, http.StatusBadRequest), "forwarding closure should keep 400")
	require.False(t, hasStatus(forward, http.StatusOK), "every path writes 201 or 400")
	require.False(t, hasStatus(forward, http.StatusMovedPermanently), "empty prefix returns the inner handler unchanged")

	prefixed := got["POST /prefixed"]
	require.True(t, hasStatus(prefixed, http.StatusMovedPermanently), "non-empty prefix wrapper still writes 301")
	require.True(t, hasStatus(prefixed, http.StatusCreated), "inner handler 201 is still forwarded")
	require.True(t, hasStatus(prefixed, http.StatusBadRequest), "inner handler 400 is still forwarded")

	nested := got["POST /nested"]
	require.True(t, hasStatus(nested, http.StatusUnauthorized), "withUser returns 401")
	require.True(t, hasStatus(nested, http.StatusForbidden), "withAdmin returns 403")
	require.True(t, hasStatus(nested, http.StatusCreated), "inner create 201 is forwarded")
	require.True(t, hasStatus(nested, http.StatusBadRequest), "inner create 400 is forwarded")
	require.False(t, hasStatus(nested, http.StatusOK), "every path writes a known non-200")

	zero := got["GET /zero"]
	require.True(t, hasStatus(zero, http.StatusBadRequest), "returned 400 is written")
	require.True(t, hasStatus(zero, http.StatusOK), "wrapper skips writing 0 so 200 remains")
	require.False(t, hasStatus(zero, http.StatusCreated), "zeroOK must not pick up create's 201")

	errconst := got["GET /errconst"]
	require.True(t, hasStatus(errconst, http.StatusBadGateway), "wrapper writes constant 502 on error")

	errnone := got["GET /errnone"]
	require.True(t, hasStatus(errnone, http.StatusOK), "handler never returns an error")
	require.False(t, hasStatus(errnone, http.StatusBadGateway), "do not invent 502 when the handler cannot fail")

	reassign := got["GET /reassign"]
	require.True(t, hasStatus(reassign, http.StatusOK), "reassigned handler param stays generic")
	require.False(t, hasStatus(reassign, http.StatusCreated), "must not attribute create's 201 after reassignment")
	require.False(t, hasStatus(reassign, http.StatusBadRequest), "must not attribute create's 400 after reassignment")

	submit := got["POST /submit"]
	require.True(t, hasStatus(submit, http.StatusOK), "decode returning 0 leaves implicit 200")
	require.True(t, hasStatus(submit, http.StatusBadRequest), "decode 400 is written")
	require.True(t, hasStatus(submit, http.StatusRequestEntityTooLarge), "decode 413 is written")
	require.Equal(t, "too large", responseExample(submit, http.StatusRequestEntityTooLarge), "413 keeps the matching error body")
	require.Equal(t, "invalid json", responseExample(submit, http.StatusBadRequest), "400 must not reuse the 413 example")
	okEx := responseExample(submit, http.StatusOK)
	require.NotEqual(t, "too large", okEx, "0 sentinel must not attach an error body to 200")
	require.NotEqual(t, "invalid json", okEx, "0 sentinel must not attach an error body to 200")

	mixed := got["GET /mixed"]
	require.True(t, hasStatus(mixed, http.StatusBadRequest), "known 400 is still written")
	require.True(t, hasStatus(mixed, http.StatusOK), "mixed known+unknown must keep the unmatched fallback branch")

	namedErr := got["GET /named-err"]
	require.True(t, hasStatus(namedErr, http.StatusCreated), "named success return still writes 201")
	require.True(t, hasStatus(namedErr, http.StatusBadGateway), "bare return of assigned err is not treated as always-nil")

	zeroElse := got["GET /zero-else"]
	require.True(t, hasStatus(zeroElse, http.StatusBadRequest), "non-zero status is written")
	require.True(t, hasStatus(zeroElse, http.StatusNoContent), "else writes 204 for status 0")
	require.False(t, hasStatus(zeroElse, http.StatusOK), "explicit else write must not invent 200")

	zeroLater := got["GET /zero-later"]
	require.True(t, hasStatus(zeroLater, http.StatusBadRequest), "non-zero status is written")
	require.True(t, hasStatus(zeroLater, http.StatusNoContent), "later write covers the zero-status path")
	require.False(t, hasStatus(zeroLater, http.StatusOK), "later write on the zero path must not invent 200")

	cont := got["POST /continue"]
	require.True(t, hasStatus(cont, http.StatusCreated), "continuing path writes 201")
	require.True(t, hasStatus(cont, http.StatusBadRequest), "returning 400 branch is written")
	require.Equal(t, "bad", responseExample(cont, http.StatusBadRequest), "400 keeps the error body")
	require.False(t, responseHasJSON(cont, http.StatusBadRequest), "returning 400 branch must not keep the success JSON")

	factoryReassign, ok := got["GET /factory-reassign"]
	require.True(t, ok, "GET /factory-reassign must be extracted")
	require.NotEmpty(t, factoryReassign.Responses)
	require.False(t, hasStatus(factoryReassign, http.StatusCreated), "factory reassignment must not keep the original 201")

	assignErr := got["GET /assign-err"]
	require.True(t, hasStatus(assignErr, http.StatusNoContent), "success path still writes 204")
	require.True(t, hasStatus(assignErr, http.StatusBadGateway), "conditional err assign must not keep always-nil")

	envPrefix := got["GET /env-prefix"]
	require.True(t, hasStatus(envPrefix, http.StatusNoContent), "unresolved prefix reassignment keeps the empty-prefix arm")
	require.True(t, hasStatus(envPrefix, http.StatusAccepted), "unresolved prefix reassignment keeps the non-empty arm")

	namedDefer := got["GET /named-defer"]
	require.True(t, hasStatus(namedDefer, http.StatusNoContent), "success path still writes 204")
	require.True(t, hasStatus(namedDefer, http.StatusBadGateway), "deferred write to named err is not treated as always-nil")

	addrErr := got["GET /addr-err"]
	require.True(t, hasStatus(addrErr, http.StatusNoContent), "success path still writes 204")
	require.True(t, hasStatus(addrErr, http.StatusBadGateway), "address-taken err must not skip the error branch")

	branchPrefix := got["GET /branch-prefix"]
	require.True(t, hasStatus(branchPrefix, http.StatusNoContent), "unknown returning branch still writes 204")
	require.True(t, hasStatus(branchPrefix, http.StatusAccepted), "returning branch must not change continuation prefix")

	swapPrefix := got["GET /swap-prefix"]
	require.True(t, hasStatus(swapPrefix, http.StatusAccepted), "swap must keep the unequal arm")

	appendPrefix := got["GET /append-prefix"]
	require.True(t, hasStatus(appendPrefix, http.StatusAccepted), "compound assign keeps the non-empty arm")
	require.True(t, hasStatus(appendPrefix, http.StatusNoContent), "compound assign invalidates rather than storing the RHS")

	fwdErr := got["GET /fwd-err"]
	require.True(t, hasStatus(fwdErr, http.StatusCreated), "known nil return still writes 201")
	require.True(t, hasStatus(fwdErr, http.StatusBadGateway), "unresolved forwarded tuple is possibly non-nil")

	zeroMaybe := got["GET /zero-maybe"]
	require.True(t, hasStatus(zeroMaybe, http.StatusBadRequest), "non-zero status is written")
	require.True(t, hasStatus(zeroMaybe, http.StatusNoContent), "conditional later write still records 204")
	require.True(t, hasStatus(zeroMaybe, http.StatusOK), "zero path that skips the later write stays implicit 200")

	capturePrefix := got["GET /capture-prefix"]
	require.True(t, hasStatus(capturePrefix, http.StatusNoContent), "inner closure assign must not prune the empty-prefix arm")
	require.True(t, hasStatus(capturePrefix, http.StatusAccepted), "inner closure assign must not prune the non-empty arm")

	resetPrefix := got["GET /reset-prefix"]
	require.True(t, hasStatus(resetPrefix, http.StatusNoContent), "address-taken initializer must not prune the empty-prefix arm")
	require.True(t, hasStatus(resetPrefix, http.StatusAccepted), "address-taken initializer must not prune the non-empty arm")
}

func responseHasJSON(r extract.Route, code int) bool {
	resp := responseByStatus(r, code)
	if resp == nil || resp.Body == nil {
		return false
	}
	if containsJSONType(resp.Body.ContentType) {
		return true
	}
	for _, alt := range resp.Body.Alternates {
		if alt != nil && containsJSONType(alt.ContentType) {
			return true
		}
	}
	return false
}

func containsJSONType(ct string) bool {
	return strings.Contains(ct, "json")
}

func responseExample(r extract.Route, code int) any {
	resp := responseByStatus(r, code)
	if resp == nil || resp.Body == nil {
		return nil
	}
	return resp.Body.Example
}
