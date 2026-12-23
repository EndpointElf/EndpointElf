package extract_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestExtract_DispatchRegexNtfy(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchregex", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /v1/health")
	require.True(t, hasStatus(got["GET /v1/health"], http.StatusOK))

	require.Contains(t, got, "PUT /")
	require.Contains(t, got, "POST /")
	require.True(t, hasStatus(got["PUT /"], http.StatusCreated))
	require.NotContains(t, got, "DELETE /")

	require.Contains(t, got, "PUT /{topic}")
	require.Contains(t, got, "POST /{topic}")
	require.Contains(t, got, "GET /{topic}")
	require.Equal(t, `[-0-9A-Z_a-z]{1,64}`, paramPattern(got["PUT /{topic}"], extract.InPath, "topic"))
	require.True(t, hasStatus(got["PUT /{topic}"], http.StatusCreated))
	require.True(t, hasStatus(got["GET /{topic}"], http.StatusOK))

	require.Contains(t, got, "PUT /{topic}/{id}")
	require.Contains(t, got, "POST /{topic}/{id}")
	require.Contains(t, got, "DELETE /{topic}/{id}")
	require.True(t, hasStatus(got["DELETE /{topic}/{id}"], http.StatusAccepted))
	require.True(t, hasParam(got["PUT /{topic}/{id}"], extract.InPath, "topic"))
	require.True(t, hasParam(got["PUT /{topic}/{id}"], extract.InPath, "id"))
	require.Contains(t, got, "GET /{topic}/{id}")
	require.NotContains(t, got, "GET /{host}/{topic}")
	require.NotContains(t, got, "GET /{host}/{id}")

	require.Contains(t, got, "GET /{topic}/sse")
	require.Contains(t, got, "GET /{topic}/json")
	require.Contains(t, got, "GET /{topic}/publish")
	require.Contains(t, got, "GET /{topic}/send")
	require.Contains(t, got, "GET /{topic}/trigger")
	require.True(t, hasStatus(got["GET /{topic}/publish"], http.StatusCreated))

	require.Contains(t, got, "GET /{topic}/{id}/read")
	require.Contains(t, got, "PUT /{topic}/{id}/read")
	require.Contains(t, got, "GET /{topic}/{id}/clear")
	require.Contains(t, got, "PUT /{topic}/{id}/clear")
	require.Contains(t, got, "GET /{topic}/{id}/delete")
	require.True(t, hasStatus(got["GET /{topic}/{id}/delete"], http.StatusAccepted))

	require.Contains(t, got, "GET /file/{id}")
	require.Contains(t, got, "HEAD /file/{id}")
	filePat := paramPattern(got["GET /file/{id}"], extract.InPath, "id")
	require.NotEmpty(t, filePat)
	fileRE, err := regexp.Compile("^(?:" + filePat + ")$")
	require.NoError(t, err)
	require.True(t, fileRE.MatchString("abc"), "extension-free id must still match")
	require.True(t, fileRE.MatchString("abc.json"), "optional extension must still match")

	require.Contains(t, got, "DELETE /v1/devices/{id}")
	require.Equal(t, `d_[0-9A-Za-z]{24}`, paramPattern(got["DELETE /v1/devices/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["DELETE /v1/devices/{id}"], http.StatusNoContent))

	require.Contains(t, got, "DELETE /v1/account/reservation/{topic}")
	require.Contains(t, got, "GET /v1/account/billing/subscription/success/{id}")
	require.True(t, hasStatus(got["GET /v1/account/billing/subscription/success/{id}"], http.StatusFound))

	require.Contains(t, got, "GET /account/email/verify/{token}")
	require.Contains(t, got, "GET /account/password/reset/{token}")

	require.Contains(t, got, "GET /static/{path}")
	require.Contains(t, got, "GET /docs")
	require.Contains(t, got, "GET /docs/{path}")

	require.Contains(t, got, "GET /inline/{id}")
	require.Contains(t, got, "GET /local/{id}")
	require.Equal(t, `[a-z]+`, paramPattern(got["GET /inline/{id}"], extract.InPath, "id"))
	require.Equal(t, `[0-9]+`, paramPattern(got["GET /local/{id}"], extract.InPath, "id"))

	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
	require.Contains(t, joined, "unresolvedRegex.MatchString")

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchRegexOpenAPIValidate(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchregex", extract.Options{Engine: "stdlib"})
	doc := openapi.FromSpec(spec)
	keys := doc.Paths.Map()
	require.Contains(t, keys, "/{topic}")
	require.Contains(t, keys, "/{topic}/{id}")
	require.NotContains(t, keys, "/{host}/{topic}")
	require.NotNil(t, keys["/{topic}"])
	require.NotNil(t, keys["/{topic}/{id}"])

	topic := keys["/{topic}"].Put
	require.NotNil(t, topic)
	require.NotEmpty(t, topic.Parameters)
	var topicParam *openapi3.Parameter
	for _, p := range topic.Parameters {
		if p.Value != nil && p.Value.Name == "topic" && p.Value.In == "path" {
			topicParam = p.Value
			break
		}
	}
	require.NotNil(t, topicParam)
	require.NotNil(t, topicParam.Schema)
	require.NotNil(t, topicParam.Schema.Value)
	require.Equal(t, `^(?:[-0-9A-Z_a-z]{1,64})$`, topicParam.Schema.Value.Pattern)

	device := keys["/v1/devices/{id}"]
	require.NotNil(t, device)
	require.NotNil(t, device.Delete)
	var idParam *openapi3.Parameter
	for _, p := range device.Delete.Parameters {
		if p.Value != nil && p.Value.Name == "id" {
			idParam = p.Value
			break
		}
	}
	require.NotNil(t, idParam)
	require.Equal(t, `^(?:d_[0-9A-Za-z]{24})$`, idParam.Schema.Value.Pattern)

	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}

func TestExtract_DispatchRegexDeviceIDPattern(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"go.mod": "module example.com/ntfy\n\ngo 1.22\n",
		"device/store.go": `package device

import "strconv"

const (
	idPrefix = "d_"
	idLength = 26
)

var IDPattern = idPrefix + "[A-Za-z0-9]{" + strconv.Itoa(idLength-len(idPrefix)) + "}"
`,
		"main.go": `package main

import (
	"net/http"
	"regexp"

	"example.com/ntfy/device"
)

var apiDevicesSingleRegex = regexp.MustCompile("^/v1/devices/(" + device.IDPattern + ")$")

func main() {
	http.HandleFunc("/", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete && apiDevicesSingleRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "DELETE /v1/devices/{id}")
	require.Equal(t, `d_[0-9A-Za-z]{24}`, paramPattern(got["DELETE /v1/devices/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["DELETE /v1/devices/{id}"], http.StatusNoContent))
}

func TestExtract_DispatchRegexAsymmetricOR(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var updatePathRegex = regexp.MustCompile(`+"`"+`^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}$`+"`"+`)
var deletePathRegex = regexp.MustCompile(`+"`"+`^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}/delete$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodDelete && updatePathRegex.MatchString(r.URL.Path)) || (r.Method == http.MethodGet && deletePathRegex.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "DELETE /{topic}/{id}")
	require.Contains(t, got, "GET /{topic}/{id}/delete")
	require.NotContains(t, got, "GET /{topic}/{id}")
	require.NotContains(t, got, "DELETE /{topic}/{id}/delete")
	require.True(t, hasStatus(got["DELETE /{topic}/{id}"], http.StatusAccepted))
	require.True(t, hasStatus(got["GET /{topic}/{id}/delete"], http.StatusAccepted))
}

func TestExtract_DispatchRegexUnresolvedWarning(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644))
	src := `package main
import (
	"net/http"
	"os"
	"regexp"
)
var re = regexp.MustCompile(os.Getenv("PAT"))
func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
	require.Contains(t, joined, "re.MatchString")
	got := indexRoutes(spec)
	for key := range got {
		require.NotContains(t, key, "/runtime")
	}
}
