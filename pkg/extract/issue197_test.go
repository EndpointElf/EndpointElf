package extract_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue197GinFieldConcatGroupPrefix(t *testing.T) {
	start := time.Now()
	spec := mustExtract(t, "gin/issue197", extract.Options{Engine: "gin"})
	require.Less(t, time.Since(start), 10*time.Second, "field-concat group prefix must stay linear")
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /healthz")
	require.Contains(t, got, "GET /api/v1/direct")
	require.Contains(t, got, "POST /api/v1/nested")
	require.Contains(t, got, "GET /pass/direct")
	require.Contains(t, got, "POST /pass/nested")
	require.Contains(t, got, "GET /inline/ping")
	require.Contains(t, got, "GET /api/v3/n")
	require.Contains(t, got, "GET /pre/suf/x")
	require.Contains(t, got, "GET /fnbase/fn")
	require.Contains(t, got, "GET /known/fn")
	require.Contains(t, got, "GET /const/v2/kept")
	require.Contains(t, got, "GET /stored/z")
	require.Contains(t, got, "GET /raw")
	require.Contains(t, got, "GET /raw2")
	require.Contains(t, got, "GET /ext/ext-direct")
	require.Contains(t, got, "POST /ext/ext-nested")
	require.Contains(t, got, "GET /redir")

	require.True(t, hasStatus(got["GET /api/v1/direct"], http.StatusOK))
	require.True(t, hasStatus(got["POST /api/v1/nested"], http.StatusOK))

	require.Equal(t, 1, countRoutes(spec, "GET", "/api/v1/direct"))
	require.Equal(t, 1, countRoutes(spec, "POST", "/api/v1/nested"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/fnbase/fn"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/known/fn"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/const/v2/kept"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/ext/ext-direct"))
	require.Equal(t, 1, countRoutes(spec, "POST", "/ext/ext-nested"))

	require.NotContains(t, got, "GET /direct")
	require.NotContains(t, got, "POST /nested")
	require.NotContains(t, got, "GET /fn")
	require.NotContains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /n")
	require.NotContains(t, got, "GET /x")
	require.NotContains(t, got, "GET /kept")
	require.NotContains(t, got, "GET /z")
	require.NotContains(t, got, "GET /raw2/raw2")
	require.NotContains(t, got, "GET /ext-direct")
	require.NotContains(t, got, "POST /ext-nested")
	require.NotContains(t, got, "GET /field-only")
	require.NotContains(t, got, "GET /dynamic")
	require.NotContains(t, got, "GET /dyn/dynamic")

	redir := responseByStatus(got["GET /redir"], http.StatusFound)
	require.NotNil(t, redir)
	require.NotEqual(t, "/account", respHeaderDesc(redir, "Location"), "non-route field concat must not be approximated")
	require.NotEqual(t, "?", respHeaderDesc(redir, "Location"))

	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "cfg.Base + \"/api/v1\"")
	require.NotRegexp(t, `(?m): r$`, joined)
	require.Contains(t, joined, "cfg.Base")
	require.Contains(t, joined, `os.Getenv("EE_BASE") + "/dyn"`)

	require.NotContains(t, got, "GET /users//info")
	require.NotContains(t, got, "GET /users/")
	require.Contains(t, got, "GET /api/{id}")
	require.NotContains(t, got, "GET /files/")
	require.Contains(t, got, "GET /files/{filepath}")
	require.NotContains(t, got, "GET /last")
	require.Contains(t, got, "GET /first/last")
	require.Contains(t, got, "GET /firstonly")
	require.Contains(t, got, "GET /kfirst/klast")
	require.Contains(t, got, "GET /ginonly")
	require.Contains(t, joined, "cfg.Name")
}

func TestExtract_Issue197GinApproxRegressions(t *testing.T) {
	spec := mustExtract(t, "gin/issue197", extract.Options{})
	got := indexRoutes(spec)

	require.NotContains(t, got, "GET /users//info", "unknown field must not empty a gin wildcard name")
	require.Contains(t, got, "GET /api/{id}", "complete literal :id after a configurable prefix is kept")
	require.NotContains(t, got, "GET /last", "+= must not drop the preceding assignment")
	require.Contains(t, got, "GET /first/last")
	require.Contains(t, got, "GET /firstonly")
	require.Contains(t, got, "GET /kfirst/klast", "known += must preserve the preceding literal")
	require.Contains(t, got, "GET /ginonly")
	require.Contains(t, got, "GET /mixed")
	require.Equal(t, 1, countRoutes(spec, "GET", "/mixed"), "stdlib registration must not reuse the gin-approximated path")
	require.Equal(t, extract.FrameworkGin, got["GET /mixed"].Framework)
	require.Equal(t, extract.FrameworkGin, got["GET /ginonly"].Framework)
}
