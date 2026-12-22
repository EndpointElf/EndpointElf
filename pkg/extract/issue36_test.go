package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue36HelperStatusArgs(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue36", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	refresh := got["POST /refresh"]
	require.True(t, hasStatus(refresh, http.StatusAccepted), "expected 202 from writeStatus(..., StatusAccepted)")
	require.True(t, hasStatus(refresh, http.StatusConflict), "expected 409 from writeStatus(..., StatusConflict)")
	require.False(t, hasStatus(refresh, http.StatusOK), "every path writes 202 or 409; 200 must not be emitted")
	accepted := responseByStatus(refresh, http.StatusAccepted)
	require.NotNil(t, accepted)
	require.NotNil(t, accepted.Body)
	require.Equal(t, "application/json", accepted.Body.ContentType)
	require.NotNil(t, accepted.Body.Schema)
	require.Equal(t, "Status", accepted.Body.Schema.Ref)
	conflict := responseByStatus(refresh, http.StatusConflict)
	require.NotNil(t, conflict)
	require.NotNil(t, conflict.Body)
	require.Equal(t, "Status", conflict.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "Status")

	chain := got["GET /chain"]
	require.True(t, hasStatus(chain, http.StatusCreated))
	require.False(t, hasStatus(chain, http.StatusOK))

	method := got["GET /method"]
	require.True(t, hasStatus(method, http.StatusNoContent))

	multi := got["GET /multi"]
	require.True(t, hasStatus(multi, http.StatusTeapot), "multi-name param list should bind the status arg")
	require.False(t, hasStatus(multi, 3), "limit/count sibling must not become a status")

	errRoute := got["GET /httperror"]
	require.True(t, hasStatus(errRoute, http.StatusForbidden))

	reassign := got["GET /reassign"]
	require.False(t, hasStatus(reassign, http.StatusCreated), "reassigned param must not keep the call-site constant")

	shadow := got["GET /shadow"]
	require.False(t, hasStatus(shadow, http.StatusAccepted), "shadowed param must not keep the call-site constant")

	cycle := got["GET /cycle"]
	require.True(t, hasStatus(cycle, http.StatusOK), "recursive helper must terminate and keep the bound status")

	variable := got["GET /variable"]
	require.False(t, hasStatus(variable, http.StatusNoContent), "non-constant variable argument stays unknown")
	require.True(t, hasStatus(variable, http.StatusOK))
	varOK := responseByStatus(variable, http.StatusOK)
	require.NotNil(t, varOK)
	require.NotNil(t, varOK.Body)
	require.NotNil(t, varOK.Body.Schema)
	require.Equal(t, "Status", varOK.Body.Schema.Ref)

	named := got["GET /named"]
	require.True(t, hasStatus(named, http.StatusBadRequest), "named integer type param should bind")

	limit := got["GET /limit"]
	require.True(t, hasStatus(limit, http.StatusCreated))
	require.False(t, hasStatus(limit, 10), "limit param must not be emitted as a status")

	addr := got["GET /addr"]
	require.False(t, hasStatus(addr, http.StatusCreated), "address-taken param must not keep the call-site constant")
}

func TestExtract_GinIssue36HelperStatusArgs(t *testing.T) {
	spec := mustExtract(t, "gin/issue36helper", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	fail := got["POST /fail"]
	require.True(t, hasStatus(fail, http.StatusInternalServerError), "c.JSON(code, ...) helper should emit 500")
	require.False(t, hasStatus(fail, http.StatusOK))
	failBody := responseByStatus(fail, http.StatusInternalServerError)
	require.NotNil(t, failBody)
	require.NotNil(t, failBody.Body)
	require.Equal(t, "application/json", failBody.Body.ContentType)
	require.NotNil(t, failBody.Body.Schema)
	require.Equal(t, "ErrorBody", failBody.Body.Schema.Ref)

	abort := got["GET /abort"]
	require.True(t, hasStatus(abort, http.StatusInternalServerError), "c.AbortWithStatusJSON(code, ...) helper should emit 500")
	require.False(t, hasStatus(abort, http.StatusOK))

	chain := got["GET /chain"]
	require.True(t, hasStatus(chain, http.StatusCreated))

	method := got["GET /method"]
	require.True(t, hasStatus(method, http.StatusNoContent))
}
