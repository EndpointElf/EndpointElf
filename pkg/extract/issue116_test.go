package extract_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_MultiMainHTTPServerKeptWhenCoveredByWorker(t *testing.T) {
	spec := mustExtract(t, "multimain/serverworker", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/vin/{vin}")
	require.Contains(t, got, "GET /api/ping")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, spec.Schemas, "slackPayload")

	vin := got["GET /api/vin/{vin}"]
	require.Equal(t, extract.FrameworkGorilla, vin.Framework)
	require.True(t, hasParam(vin, extract.InPath, "vin"))
	require.True(t, hasStatus(vin, http.StatusOK))

	ping := got["GET /api/ping"]
	require.True(t, hasStatus(ping, http.StatusNoContent))
}

func TestExtract_MultiMainWatchmanLikeSecondaryHTTPSkipped(t *testing.T) {
	spec := mustExtract(t, "multimain/watchman", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /search")
	require.NotContains(t, got, "GET /parse")
	require.True(t, hasStatus(got["GET /search"], http.StatusOK))
}

func TestExtract_MultiMainWatchmanLikeExplicitPostalServer(t *testing.T) {
	spec := mustExtract(t, "multimain/watchman/cmd/postal-server", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /parse")
	require.NotContains(t, got, "GET /search")
}

func TestExtract_PathCheckMiddlewareNotRoot(t *testing.T) {
	spec := mustExtract(t, "stdlib/pathcheckmw", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, got, "OPTIONS /api/sources")
	require.NotContains(t, spec.Schemas, "slackPayload")

	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusOK))
	require.True(t, hasStatus(ping, http.StatusBadRequest))
	ok := responseByStatus(ping, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "pong", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "pong")
}

func TestExtract_PathCheckMiddlewareWebuiAloneHasNoRoot(t *testing.T) {
	dir := testdata(t, "stdlib/pathcheckmw/webui")
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, got, "GET /guides/")
}

func TestExtract_MultiMainExplicitServerSubpackage(t *testing.T) {
	spec := mustExtract(t, "multimain/serverworker/cmd/server", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
	require.Contains(t, got, "GET /api/ping")
}

func TestExtract_MultiMainIncludePathsKeepsWorker(t *testing.T) {
	root := testdata(t, "multimain/serverworker")
	spec, err := extract.Extract([]string{root}, extract.Options{IncludePaths: []string{"cmd/worker"}})
	require.NoError(t, err)
	_ = spec
	// Worker is not HTTP-serving; IncludePaths must not drop cmd/server either.
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
}

func TestExtract_BufferEncodeNotResponseBody(t *testing.T) {
	spec := mustExtract(t, "stdlib/pathcheckmw", extract.Options{Engine: "stdlib"})
	for _, r := range spec.Routes {
		for _, resp := range r.Responses {
			if resp.Body == nil || resp.Body.Schema == nil {
				continue
			}
			require.NotEqual(t, "slackPayload", resp.Body.Schema.Ref, r.Method+" "+r.Path)
			require.NotEqual(t, "slackPayload", resp.Body.Schema.Name, r.Method+" "+r.Path)
		}
	}
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_MultiMainServerworkerAbs(t *testing.T) {
	dir, err := filepath.Abs(testdata(t, "multimain/serverworker"))
	require.NoError(t, err)
	spec, err := extract.Extract([]string{dir}, extract.Options{})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
	require.NotContains(t, got, "GET /")
}

func TestExtract_DelegatedHelperCallCoversSecondaryHTTP(t *testing.T) {
	spec := mustExtract(t, "multimain/delegated", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /search")
	require.NotContains(t, got, "GET /parse")
	require.True(t, hasStatus(got["GET /search"], http.StatusOK))
}

func TestExtract_CustomServeMuxNotHTTPServing(t *testing.T) {
	spec := mustExtract(t, "multimain/fakeservemux", extract.Options{})
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /jobs")
	require.Empty(t, got)
}

func TestExtract_RPCServerServeNotHTTPServing(t *testing.T) {
	spec := mustExtract(t, "multimain/rpcserve", extract.Options{})
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /rpcping")
	require.Empty(t, got)
}

func TestExtract_EncoderShadowKeepsResponseSchema(t *testing.T) {
	assertPongPing(t, mustExtract(t, "stdlib/encshadow", extract.Options{Engine: "stdlib"}))
}

func TestExtract_EncoderReassignClearsBufferFlag(t *testing.T) {
	spec := mustExtract(t, "stdlib/encreassign", extract.Options{Engine: "stdlib"})
	assertPongPing(t, spec)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping-copy")
	assertPongBody(t, spec, got["GET /ping-copy"])
}

func TestExtract_BufferEncodeWrittenToResponse(t *testing.T) {
	spec := mustExtract(t, "stdlib/bufwrite", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	for _, path := range []string{"/ping", "/ping-string", "/ping-copy", "/ping-writeto"} {
		require.Contains(t, got, "GET "+path, path)
		assertPongBody(t, spec, got["GET "+path])
	}
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_RootHandlerHelperParam(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/roothelper", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerHelperParamOtherPackage(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/roothelperpkg", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerStructField(t *testing.T) {
	spec := mustExtract(t, "stdlib/rootfield", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /assigned")
	require.NotContains(t, got, "GET /ignored")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
	require.True(t, hasStatus(got["GET /assigned"], http.StatusOK))
}

func TestExtract_RootHandlerWrapperIdent(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/rootwrap", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerConstructorNotMiddleware(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/rootctor", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootDispatcherServeHTTPNotMiddleware(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/rootfallback", extract.Options{Engine: "stdlib"}))
}

func TestExtract_DelegatedCoveringSuppressesDirectJobs(t *testing.T) {
	spec := mustExtract(t, "multimain/archdirect", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /jobs")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
}

func TestExtract_DelegatedCoveringKeepsAppPingSchema(t *testing.T) {
	spec := mustExtract(t, "multimain/archdedup", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	ok := responseByStatus(ping, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "appPong", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "appPong")
	require.NotContains(t, spec.Schemas, "apiPong")
	for _, h := range ping.Params {
		require.NotEqual(t, "X-Api", h.Name)
	}
	if ok.Headers != nil {
		for _, h := range ok.Headers {
			require.NotEqual(t, "X-Api", h.Name)
		}
	}
}

func TestExtract_PkgQualRootHandler(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/pkgqual", extract.Options{Engine: "stdlib"}))
}

func TestExtract_EmbeddedServeMuxHandleFunc(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/embedmux", extract.Options{Engine: "stdlib"}))
}

func TestExtract_EmbeddedServerHandlerAssign(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/embedsrvroot2", extract.Options{Engine: "stdlib"}))
}

func TestExtract_BranchBufferEncodeKeepsPerStatusBody(t *testing.T) {
	spec := mustExtract(t, "stdlib/branchbuf", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusCreated))
	require.True(t, hasStatus(ping, http.StatusBadRequest))
	created := responseByStatus(ping, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.NotNil(t, created.Body.Schema)
	require.Equal(t, "pong", created.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "pong")
	bad := responseByStatus(ping, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "problem", bad.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "problem")
}

func TestExtract_CoveringWorkerDepthDeepFirst(t *testing.T) {
	spec := mustExtract(t, "multimain/st8deepfirst", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /jobs")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
}

func TestExtract_CoveringWorkerDepthShallowFirst(t *testing.T) {
	spec := mustExtract(t, "multimain/st8shallowfirst", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /jobs")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
}

func TestExtract_RootHandlerAliasDeepFirst(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/aliasdeep", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerAliasShallowFirst(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/aliasshallow", extract.Options{Engine: "stdlib"}))
}

func TestExtract_CustomNewEncoderNotBufferDest(t *testing.T) {
	assertPongPing(t, mustExtract(t, "stdlib/customenc", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerHelperVariadic(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/helpervariadic", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerHelperFuncLit(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/helperlit", extract.Options{Engine: "stdlib"}))
}

func TestExtract_ReturnedBranchBufferEncodeNotJoined(t *testing.T) {
	assertReturnedBufferJoin(t, mustExtract(t, "stdlib/retjoin", extract.Options{Engine: "stdlib"}))
}

func TestExtract_ReturnedSwitchBranchBufferEncodeNotJoined(t *testing.T) {
	assertReturnedBufferJoin(t, mustExtract(t, "stdlib/retjoinswitch", extract.Options{Engine: "stdlib"}))
}

func TestExtract_BufferResetDiscardsPriorEncode(t *testing.T) {
	spec := mustExtract(t, "stdlib/bufreset", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	for _, path := range []string{"/ping", "/ping-string"} {
		require.Contains(t, got, "GET "+path, path)
		assertPongBody(t, spec, got["GET "+path])
	}
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_BufferTruncateZeroDiscardsPriorEncode(t *testing.T) {
	spec := mustExtract(t, "stdlib/buftruncate", extract.Options{Engine: "stdlib"})
	assertPongPing(t, spec)
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_BufferReassignDiscardsPriorEncode(t *testing.T) {
	spec := mustExtract(t, "stdlib/bufreassign", extract.Options{Engine: "stdlib"})
	assertPongPing(t, spec)
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_BufferResetInOneBranchKeepsOtherPayload(t *testing.T) {
	spec := mustExtract(t, "stdlib/bufresetbranch", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusCreated))
	require.True(t, hasStatus(ping, http.StatusBadRequest))
	created := responseByStatus(ping, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.NotNil(t, created.Body.Schema)
	require.Equal(t, "pong", created.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "pong")
	bad := responseByStatus(ping, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "problem", bad.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "problem")
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_RootHandlerVariadicExpand(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/variadicexpand", extract.Options{Engine: "stdlib"}))
}

func TestExtract_RootHandlerVariadicExpandVar(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/variadicexpandvar", extract.Options{Engine: "stdlib"}))
}

func TestExtract_HTTPServerTypeAlias(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/typealias", extract.Options{Engine: "stdlib"}))
}

func TestExtract_HTTPServerPointerTypeAlias(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/typealiasptr", extract.Options{Engine: "stdlib"}))
}

func TestExtract_HTTPServerTypeAliasLit(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/typealiaslit", extract.Options{Engine: "stdlib"}))
}

func TestExtract_ParallelBufferAssignCopiesPreAssignState(t *testing.T) {
	spec := mustExtract(t, "stdlib/parassign", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	for _, path := range []string{"/ping", "/ping-swap", "/ping-self", "/ping-triple"} {
		require.Contains(t, got, "GET "+path, path)
		assertPongBody(t, spec, got["GET "+path])
	}
	require.NotContains(t, spec.Schemas, "problem")
}

func TestExtract_RootHandlerConstructorLocalInit(t *testing.T) {
	spec := mustExtract(t, "stdlib/rootctorlocal", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
	require.NotContains(t, got, "GET /logged")
	require.Contains(t, got, "GET /actual")
	require.True(t, hasStatus(got["GET /actual"], http.StatusOK))
	require.NotContains(t, got, "GET /unused")

	require.Contains(t, got, "GET /select")
	require.True(t, hasStatus(got["GET /select"], http.StatusOK))

	require.Contains(t, got, "GET /loop-a")
	require.Contains(t, got, "GET /loop-other")
	require.NotContains(t, got, "GET /loop-x")

	require.Contains(t, got, "GET /loop-cont-x")
	require.Contains(t, got, "GET /loop-cont-a")

	require.Contains(t, got, "GET /alias-b")
	require.NotContains(t, got, "GET /alias-a")
	require.Contains(t, got, "GET /alias-keep-a")
	require.NotContains(t, got, "GET /alias-keep-b")

	require.Contains(t, got, "GET /nested-b")
	require.True(t, hasStatus(got["GET /nested-b"], http.StatusOK))
	require.NotContains(t, got, "GET /nested-a")

	require.Contains(t, got, "GET /named")
	require.True(t, hasStatus(got["GET /named"], http.StatusOK))

	require.Contains(t, got, "GET /sel-break-a")
	require.Contains(t, got, "GET /sel-break-b")
	require.True(t, hasStatus(got["GET /sel-break-a"], http.StatusOK))
	require.True(t, hasStatus(got["GET /sel-break-b"], http.StatusOK))

	require.Contains(t, got, "GET /nsw-a")
	require.Contains(t, got, "GET /nsw-other")
	require.NotContains(t, got, "GET /nsw-x")

	require.Contains(t, got, "GET /used")
	require.True(t, hasStatus(got["GET /used"], http.StatusOK))
	require.NotContains(t, got, "GET /discarded")

	require.Contains(t, got, "GET /iife")
	require.True(t, hasStatus(got["GET /iife"], http.StatusOK))

	require.Contains(t, got, "GET /cont-a")
	require.Contains(t, got, "GET /cont-x")
	require.Contains(t, got, "GET /cont-other")
	require.NotContains(t, got, "GET /cont-y")

	require.Contains(t, got, "GET /fwd-used")
	require.True(t, hasStatus(got["GET /fwd-used"], http.StatusOK))
	require.NotContains(t, got, "GET /fwd-discarded")
	require.Contains(t, got, "GET /fwd-second")
	require.True(t, hasStatus(got["GET /fwd-second"], http.StatusOK))
	require.NotContains(t, got, "GET /fwd-first")

	require.Contains(t, got, "GET /rec-ok")
	require.True(t, hasStatus(got["GET /rec-ok"], http.StatusOK))

	require.Contains(t, got, "GET /iife-actual")
	require.True(t, hasStatus(got["GET /iife-actual"], http.StatusOK))
	require.NotContains(t, got, "GET /iife-unused")
	require.Contains(t, got, "GET /iife-asg-actual")
	require.True(t, hasStatus(got["GET /iife-asg-actual"], http.StatusOK))
	require.NotContains(t, got, "GET /iife-asg-unused")
	require.Contains(t, got, "GET /iife-nest-actual")
	require.True(t, hasStatus(got["GET /iife-nest-actual"], http.StatusOK))
	require.NotContains(t, got, "GET /iife-nest-unused")

	require.Contains(t, got, "GET /lbl-brk-x")
	require.True(t, hasStatus(got["GET /lbl-brk-x"], http.StatusOK))
	require.Contains(t, got, "GET /lbl-brk-loop-x")
	require.True(t, hasStatus(got["GET /lbl-brk-loop-x"], http.StatusOK))
	require.Contains(t, got, "GET /lbl-brk-sw-x")
	require.True(t, hasStatus(got["GET /lbl-brk-sw-x"], http.StatusOK))
	require.Contains(t, got, "GET /lbl-cont-x")
	require.True(t, hasStatus(got["GET /lbl-cont-x"], http.StatusOK))

	require.Contains(t, got, "GET /ft-a")
	require.Contains(t, got, "GET /ft-x")
	require.True(t, hasStatus(got["GET /ft-a"], http.StatusOK))
	require.True(t, hasStatus(got["GET /ft-x"], http.StatusOK))

	require.Contains(t, got, "GET /inf-x")
	require.True(t, hasStatus(got["GET /inf-x"], http.StatusOK))
	require.NotContains(t, got, "GET /inf-a")
	require.Contains(t, got, "GET /inf-cont-x")
	require.True(t, hasStatus(got["GET /inf-cont-x"], http.StatusOK))

	require.Contains(t, got, "GET /for-post-b")
	require.True(t, hasStatus(got["GET /for-post-b"], http.StatusOK))
	require.Contains(t, got, "GET /for-post-a")

	require.Contains(t, got, "GET /lbl-exit-x")
	require.True(t, hasStatus(got["GET /lbl-exit-x"], http.StatusOK))
	require.NotContains(t, got, "GET /lbl-exit-a")

	require.Contains(t, got, "GET /goto-a")
	require.True(t, hasStatus(got["GET /goto-a"], http.StatusOK))
	require.NotContains(t, got, "GET /goto-b")

	require.Contains(t, got, "GET /ft-ret-h")
	require.True(t, hasStatus(got["GET /ft-ret-h"], http.StatusOK))
	require.NotContains(t, got, "GET /ft-ret-other")

	require.Contains(t, got, "GET /iife-snap-a")
	require.True(t, hasStatus(got["GET /iife-snap-a"], http.StatusOK))
	require.NotContains(t, got, "GET /iife-snap-x")

	require.Contains(t, got, "GET /back-goto-a")
	require.True(t, hasStatus(got["GET /back-goto-a"], http.StatusOK))
	require.Contains(t, got, "GET /back-goto-b")
	require.True(t, hasStatus(got["GET /back-goto-b"], http.StatusOK))

	require.Contains(t, got, "GET /lbl-cont-post-b")
	require.True(t, hasStatus(got["GET /lbl-cont-post-b"], http.StatusOK))

	require.Contains(t, got, "GET /lbl-cont-exit-b")
	require.True(t, hasStatus(got["GET /lbl-cont-exit-b"], http.StatusOK))

	require.Contains(t, got, "GET /post-exit-a")
	require.Contains(t, got, "GET /post-exit-b")
	require.Contains(t, got, "GET /post-exit-c")
	require.True(t, hasStatus(got["GET /post-exit-b"], http.StatusOK))

	require.Contains(t, got, "GET /post-exit-inf-c")
	require.True(t, hasStatus(got["GET /post-exit-inf-c"], http.StatusOK))
	require.NotContains(t, got, "GET /post-exit-inf-a")
	require.NotContains(t, got, "GET /post-exit-inf-b")

	require.Contains(t, got, "GET /iife-loop-a")
	require.True(t, hasStatus(got["GET /iife-loop-a"], http.StatusOK))
	require.Contains(t, got, "GET /iife-loop-b")
	require.True(t, hasStatus(got["GET /iife-loop-b"], http.StatusOK))

	require.Contains(t, got, "GET /back-goto-iife-a")
	require.True(t, hasStatus(got["GET /back-goto-iife-a"], http.StatusOK))
	require.Contains(t, got, "GET /back-goto-iife-b")
	require.True(t, hasStatus(got["GET /back-goto-iife-b"], http.StatusOK))

	require.Contains(t, got, "GET /starved-repass-b")
	require.True(t, hasStatus(got["GET /starved-repass-b"], http.StatusOK))

	require.Contains(t, got, "GET /pkg-snap-a")
	require.True(t, hasStatus(got["GET /pkg-snap-a"], http.StatusOK))
	require.NotContains(t, got, "GET /pkg-snap-b")

	require.Contains(t, got, "GET /many-goto-a")
	require.Contains(t, got, "GET /many-goto-b")
	require.True(t, hasStatus(got["GET /many-goto-b"], http.StatusOK))

	require.Contains(t, got, "GET /nested-repass-a")
	require.Contains(t, got, "GET /nested-repass-b")
	require.Contains(t, got, "GET /nested-repass-c")
	require.True(t, hasStatus(got["GET /nested-repass-b"], http.StatusOK))
}

func TestExtract_ServeTLSSelectsHandlerArg(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/servetls", extract.Options{Engine: "stdlib"}))
}

func TestExtract_EncoderBranchKeepsWriterDest(t *testing.T) {
	spec := mustExtract(t, "stdlib/encbranch", extract.Options{Engine: "stdlib"})
	assertPongPing(t, spec)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping-buf-ret")
	for _, resp := range got["GET /ping-buf-ret"].Responses {
		if resp.Body == nil || resp.Body.Schema == nil {
			continue
		}
		require.NotEqual(t, "secret", resp.Body.Schema.Ref)
		require.NotEqual(t, "secret", resp.Body.Schema.Name)
	}
	require.NotContains(t, spec.Schemas, "secret")
	require.Contains(t, got, "GET /ping-both-buf")
	assertPongBody(t, spec, got["GET /ping-both-buf"])
	require.Contains(t, got, "GET /ping-mixed-write")
	mixed := got["GET /ping-mixed-write"]
	assertPongBody(t, spec, mixed)
	require.True(t, hasStatus(mixed, http.StatusCreated))
	created := responseByStatus(mixed, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.NotNil(t, created.Body.Schema)
	require.Equal(t, "pong", created.Body.Schema.Ref)

	require.Contains(t, got, "GET /ping-loop-break")
	assertPongBody(t, spec, got["GET /ping-loop-break"])

	require.Contains(t, got, "GET /ping-mixed-201")
	mixed201 := got["GET /ping-mixed-201"]
	require.True(t, hasStatus(mixed201, http.StatusCreated))
	require.False(t, hasStatus(mixed201, http.StatusOK))
	created201 := responseByStatus(mixed201, http.StatusCreated)
	require.NotNil(t, created201)
	require.NotNil(t, created201.Body)
	require.NotNil(t, created201.Body.Schema)
	require.Equal(t, "pong", created201.Body.Schema.Ref)

	require.Contains(t, got, "GET /ping-mixed-alias")
	mixedAlias := got["GET /ping-mixed-alias"]
	assertPongBody(t, spec, mixedAlias)
	require.True(t, hasStatus(mixedAlias, http.StatusCreated))
	createdAlias := responseByStatus(mixedAlias, http.StatusCreated)
	require.NotNil(t, createdAlias)
	require.NotNil(t, createdAlias.Body)
	require.NotNil(t, createdAlias.Body.Schema)
	require.Equal(t, "pong", createdAlias.Body.Schema.Ref)
}

func TestExtract_BufferResetNoElseKeepsUncommittedPayload(t *testing.T) {
	spec := mustExtract(t, "stdlib/bufresetnoelse", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusAccepted))
	require.True(t, hasStatus(ping, http.StatusOK))
	accepted := responseByStatus(ping, http.StatusAccepted)
	require.NotNil(t, accepted)
	require.Nil(t, accepted.Body)
	assertPongBody(t, spec, ping)

	require.Contains(t, got, "GET /ping-later")
	later := got["GET /ping-later"]
	require.True(t, hasStatus(later, http.StatusCreated))
	created := responseByStatus(later, http.StatusCreated)
	require.NotNil(t, created)
	require.NotNil(t, created.Body)
	require.NotNil(t, created.Body.Schema)
	require.Equal(t, "pong", created.Body.Schema.Ref)
	require.False(t, hasStatus(later, http.StatusOK))

	require.Contains(t, got, "GET /ping-inherit")
	inherit := got["GET /ping-inherit"]
	for _, resp := range inherit.Responses {
		if resp.Body == nil || resp.Body.Schema == nil {
			continue
		}
		require.NotEqual(t, "problem", resp.Body.Schema.Ref)
		require.NotEqual(t, "problem", resp.Body.Schema.Name)
	}

	require.Contains(t, got, "GET /ping-commit")
	commit := got["GET /ping-commit"]
	assertPongBody(t, spec, commit)
	createdCommit := responseByStatus(commit, http.StatusCreated)
	if createdCommit != nil && createdCommit.Body != nil && createdCommit.Body.Schema != nil {
		require.NotEqual(t, "problem", createdCommit.Body.Schema.Ref)
		require.NotEqual(t, "problem", createdCommit.Body.Schema.Name)
		require.NotEqual(t, "pong", createdCommit.Body.Schema.Ref)
	}
}

func TestExtract_FieldBackedBufferKeepsSchema(t *testing.T) {
	spec := mustExtract(t, "stdlib/buffield", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	for _, path := range []string{"/ping", "/ping-two", "/ping-chain", "/ping-replace", "/ping-replace-inner", "/ping-promoted", "/ping-self", "/ping-self-inner", "/ping-par-replace"} {
		require.Contains(t, got, "GET "+path, path)
		assertPongBody(t, spec, got["GET "+path])
	}
	require.Contains(t, got, "GET /ping-par-clear")
	clear := got["GET /ping-par-clear"]
	for _, resp := range clear.Responses {
		if resp.Body == nil || resp.Body.Schema == nil {
			continue
		}
		require.NotEqual(t, "pong", resp.Body.Schema.Ref)
		require.NotEqual(t, "pong", resp.Body.Schema.Name)
	}
	require.NotContains(t, spec.Schemas, "problem")
}

func TestExtract_RootHandlerVariadicIndex(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/varidx", extract.Options{Engine: "stdlib"}))
}

func TestExtract_NamedHandlerTypeIsNotMiddleware(t *testing.T) {
	assertPathPing(t, mustExtract(t, "stdlib/namedhandler", extract.Options{Engine: "stdlib"}))
}

func assertPathPing(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.True(t, hasStatus(got["GET /ping"], http.StatusOK))
}

func assertPongPing(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	assertPongBody(t, spec, got["GET /ping"])
}

func assertPongBody(t *testing.T, spec *extract.Spec, r extract.Route) {
	t.Helper()
	require.True(t, hasStatus(r, http.StatusOK))
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "pong", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "pong")
}

func assertReturnedBufferJoin(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	assertPongBody(t, spec, ping)
	require.True(t, hasStatus(ping, http.StatusBadRequest))
	bad := responseByStatus(ping, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.Nil(t, bad.Body)
	require.NotContains(t, spec.Schemas, "problem")
}
