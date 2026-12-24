package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestPR77_DispatchMergedRegexPatterns(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var numRe = regexp.MustCompile(`+"`"+`^/users/([0-9]+)$`+"`"+`)
var wordRe = regexp.MustCompile(`+"`"+`^/users/([a-z]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && numRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodGet && wordRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /users/{id}")
	pat := paramPattern(got["GET /users/{id}"], extract.InPath, "id")
	require.True(t, strings.Contains(pat, "[0-9]+") && strings.Contains(pat, "[a-z]+"), "merged pattern %q must keep both constraints", pat)
	require.Contains(t, pat, "|")
}

func TestPR77_DispatchNestedRoutesUnderUnconvertedRegex(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"os"
	"regexp"
)

var bad = regexp.MustCompile(os.Getenv("EED_BAD_RE"))

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if bad.MatchString(r.URL.Path) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /health")
	require.True(t, hasStatus(got["GET /health"], http.StatusOK))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
}

func TestPR77_DispatchNegatedMultiPathRegexWarns(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/(alpha|beta)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if !re.MatchString(r.URL.Path) {
		if r.URL.Path == "/other" {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /other")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "negated regex expands to several paths")
}

func TestPR77_DispatchPlainNegatedOrUnchanged(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if !(r.URL.Path == "/a" || r.URL.Path == "/b") {
		if r.URL.Path == "/other" {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /other")
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "negated regex expands to several paths")
}

func TestPR77_DispatchLiteralAndRegexConjunction(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var userRe = regexp.MustCompile(`+"`"+`^/users/[a-z]+$`+"`"+`)
var numRe = regexp.MustCompile(`+"`"+`^/users/[0-9]+$`+"`"+`)
var aRe = regexp.MustCompile(`+"`"+`^/a/[a-z]+$`+"`"+`)
var bRe = regexp.MustCompile(`+"`"+`^/a/.+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/users/me" && userRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/users/me" && numRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusCreated)
		return
	}
	if aRe.MatchString(r.URL.Path) && bRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /users/me")
	require.True(t, hasStatus(got["GET /users/me"], http.StatusOK))
	require.False(t, hasStatus(got["GET /users/me"], http.StatusCreated))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "unsatisfiable path and regex conjunction")
	require.Contains(t, joined, "could not represent regex conjunction")
}

func TestPR77_DispatchMethodOnlyOrRegex(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost || re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /items/{id}")
	require.True(t, hasStatus(got["POST /items/{id}"], http.StatusAccepted))
	require.Contains(t, got, "GET /items/{id}")
	require.True(t, hasStatus(got["GET /items/{id}"], http.StatusAccepted))
}

func TestPR77_DispatchUnresolvedRegexOperandWarns(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"os"
	"regexp"
)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	re := regexp.MustCompile("^/items/" + os.Getenv("KIND") + "$")
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "unresolved regex operand replaced with .+")
}

func TestPR77_DispatchSkippedRegexAlternativeWarns(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/(health|jobs:run)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /health")
	require.NotContains(t, got, "GET /jobs:run")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "skipped regex alternative")
}

func TestPR77_DispatchUnconvertedRegexKeepsBodyFallback(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"os"
	"regexp"
)

var bad = regexp.MustCompile(os.Getenv("EED_BAD_RE"))

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if bad.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	} else if r.URL.Path == "/x" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x")
	require.True(t, hasStatus(got["GET /x"], http.StatusOK))
	require.Contains(t, got, "GET /")
	require.True(t, hasStatus(got["GET /"], http.StatusAccepted))
}

func TestPR77_DispatchUnconvertedRegexBodyOnlyFallback(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"os"
	"regexp"
)

var bad = regexp.MustCompile(os.Getenv("EED_BAD_RE"))

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if bad.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	require.True(t, hasStatus(got["GET /"], http.StatusAccepted))
}

func TestPR77_DispatchInheritedMethodsAfterCombiningAlts(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if (r.Method == http.MethodGet && r.URL.Path == "/health") || r.Method == http.MethodPost {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /health")
	require.NotContains(t, got, "POST /health")
}

func TestPR77_DispatchMethodOrRegexNeqDoesNotDropRoute(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost || (r.Method != http.MethodPost && re.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /items/{id}")
	require.Contains(t, got, "GET /items/{id}")
	require.True(t, hasStatus(got["GET /items/{id}"], http.StatusAccepted))
	require.True(t, hasStatus(got["POST /items/{id}"], http.StatusAccepted))
}

func TestPR77_DispatchCompoundRegexNegationWarns(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/other" {
		w.WriteHeader(http.StatusOK)
		return
	} else if !(r.Method == http.MethodGet && re.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /other")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not negate compound regex condition")
}

func TestPR77_DispatchSimpleRegexNegationStillConverts(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/hidden$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if !re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	} else {
		w.WriteHeader(http.StatusOK)
		return
	}
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /hidden")
	require.True(t, hasStatus(got["GET /hidden"], http.StatusOK))
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "could not negate compound regex condition")
}

func TestPR77_DispatchImpossibleMethodOnlyAltDiscarded(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodPost && r.Method != http.MethodPost) || (r.Method == http.MethodGet && r.URL.Path == "/health") {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /health")
	require.NotContains(t, got, "POST /health")
}

func TestPR77_DispatchMethodOrRegexKeepsRegistrationMethods(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.Handle("PUT /", http.HandlerFunc(handle)) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost || re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "PUT /items/{id}")
	require.True(t, hasStatus(got["PUT /items/{id}"], http.StatusAccepted))
	require.NotContains(t, got, "GET /items/{id}")
	require.NotContains(t, got, "POST /items/{id}")
}

func TestPR77_DispatchInheritedNeqExcludesNestedRegex(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		if r.Method == http.MethodPost && re.MatchString(r.URL.Path) {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "POST /items/{id}")
}

func TestPR77_DispatchInheritedNeqExcludesNestedLiteral(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import "net/http"

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		if r.Method == http.MethodPost && r.URL.Path == "/lit" {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "POST /lit")
}

func TestPR77_DispatchInheritedMethodsAfterCombiningAltsRegex(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if r.Method == http.MethodGet || (r.Method == http.MethodPost && re.MatchString(r.URL.Path)) {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /items/{id}")
	require.True(t, hasStatus(got["GET /items/{id}"], http.StatusOK))
	require.NotContains(t, got, "POST /items/{id}")
}

func TestPR77_DispatchUnsatisfiableAndDoesNotRevivePath(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var numRe = regexp.MustCompile(`+"`"+`^/users/[0-9]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if (r.URL.Path == "/users/me" && numRe.MatchString(r.URL.Path)) && r.URL.Path == "/ghost" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /ghost")
	require.False(t, hasStatus(got["GET /ghost"], http.StatusAccepted))
}

func TestPR77_DispatchUnrecognizedConjunctStillEmits(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var fileRegex = regexp.MustCompile(`+"`"+`^/file/([0-9]+)$`+"`"+`)

type Server struct{ attachment bool }

func main() {
	s := &Server{attachment: true}
	http.HandleFunc("/", s.handle)
}
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if fileRegex.MatchString(r.URL.Path) && s.attachment {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /file/{id}")
	require.True(t, hasStatus(got["GET /file/{id}"], http.StatusOK))
}

func TestPR77_DispatchUnanchoredRegexWarnsButEmits(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`/v1/account/reservation/([-_A-Za-z0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1/account/reservation/{topic}")
	require.True(t, hasStatus(got["GET /v1/account/reservation/{topic}"], http.StatusNoContent))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "regex not anchored at start")
}

func TestPR77_DispatchWordBoundaryRejected(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/foo\b`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /foo")
	require.NotContains(t, got, "GET /foo/{path}")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
}

func TestPR77_DispatchFoldCaseQuantifiedRejected(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/x/(?i:abc)+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	for key := range got {
		require.NotContains(t, key, "/x/{")
		require.NotEqual(t, "GET /x/ABC", key)
		require.NotEqual(t, "GET /x/abc", key)
	}
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
}

func TestPR77_DispatchUnicodeClassLiteralConjunction(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"net/http"
	"regexp"
)

var accentRe = regexp.MustCompile(`+"`"+`^/x/[éê]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/x/é" && accentRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /x/é")
	require.True(t, hasStatus(got["GET /x/é"], http.StatusOK))
}

func TestPR77_DispatchSprintfUnsignedShift(t *testing.T) {
	spec := extractStdlibSrc(t, `package main
import (
	"fmt"
	"net/http"
)

func main() {
	s := "x"
	http.HandleFunc(fmt.Sprintf("/%d", uint64(len(s))<<63), h)
	http.HandleFunc(fmt.Sprintf("/hi/%d", int(uint64(len(s))<<63)), h)
}

func h(http.ResponseWriter, *http.Request) {}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /9223372036854775808")
	require.Contains(t, got, "GET /hi/-9223372036854775808")
}
