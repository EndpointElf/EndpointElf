package main

import (
	"net/http"
	"os"
	"regexp"
	"strconv"
)

const (
	idPrefix = "d_"
	idLength = 26
)

var (
	IDPattern = idPrefix + "[A-Za-z0-9]{" + strconv.Itoa(idLength-len(idPrefix)) + "}"

	topicPathRegex                       = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}$`)
	ssePathRegex                         = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}(,[-_A-Za-z0-9]{1,64})*/sse$`)
	jsonPathRegex                        = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}(,[-_A-Za-z0-9]{1,64})*/json$`)
	publishPathRegex                     = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}/(publish|send|trigger)$`)
	updatePathRegex                      = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}$`)
	clearPathRegex                       = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}/(read|clear)$`)
	deletePathRegex                      = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}/delete$`)
	fileRegex                            = regexp.MustCompile(`^/file/([-_A-Za-z0-9]{1,64})(?:\.[A-Za-z0-9]{1,16})?$`)
	apiDevicesSingleRegex                = regexp.MustCompile(`^/v1/devices/(` + IDPattern + `)$`)
	apiAccountReservationSingleRegex     = regexp.MustCompile(`/v1/account/reservation/([-_A-Za-z0-9]{1,64})$`)
	apiAccountBillingSubscriptionSuccess = regexp.MustCompile(`/v1/account/billing/subscription/success/(.+)$`)
	externalTopicPathRegex               = regexp.MustCompile(`^/[^/]+\.[^/]+/[-_A-Za-z0-9]{1,64}$`)
	webAppEmailVerifyRegex               = regexp.MustCompile(`^/account/email/verify/[-_A-Za-z0-9]+$`)
	webAppPasswordResetRegex             = regexp.MustCompile(`^/account/password/reset/[-_A-Za-z0-9]+$`)
	staticRegex                          = regexp.MustCompile(`^/(static/.+|app.html|sw.js|sw.js.map)$`)
	docsRegex                            = regexp.MustCompile(`^/docs(|/.*)$`)
	unresolvedRegex                      = regexp.MustCompile(os.Getenv("EED_DISPATCH_REGEX"))
)

type Server struct {
	attachment bool
}

func main() {
	s := &Server{attachment: true}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	http.ListenAndServe(":8080", mux)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/health" {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && unresolvedRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusTeapot)
		return
	} else if r.Method == http.MethodDelete && apiAccountReservationSingleRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if r.Method == http.MethodGet && apiAccountBillingSubscriptionSuccess.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusFound)
		return
	} else if r.Method == http.MethodDelete && apiDevicesSingleRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if r.Method == http.MethodGet && staticRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && docsRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else if (r.Method == http.MethodGet || r.Method == http.MethodHead) && fileRegex.MatchString(r.URL.Path) && s.attachment {
		w.WriteHeader(http.StatusOK)
		return
	} else if (r.Method == http.MethodPut || r.Method == http.MethodPost) && r.URL.Path == "/" {
		w.WriteHeader(http.StatusCreated)
		return
	} else if (r.Method == http.MethodPut || r.Method == http.MethodPost) && (topicPathRegex.MatchString(r.URL.Path) || updatePathRegex.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusCreated)
		return
	} else if (r.Method == http.MethodDelete && updatePathRegex.MatchString(r.URL.Path)) || (r.Method == http.MethodGet && deletePathRegex.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusAccepted)
		return
	} else if (r.Method == http.MethodGet || r.Method == http.MethodPut) && clearPathRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && publishPathRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusCreated)
		return
	} else if r.Method == http.MethodGet && jsonPathRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && ssePathRegex.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && (webAppEmailVerifyRegex.MatchString(r.URL.Path) || webAppPasswordResetRegex.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && (topicPathRegex.MatchString(r.URL.Path) || externalTopicPathRegex.MatchString(r.URL.Path)) {
		w.WriteHeader(http.StatusOK)
		return
	} else if r.Method == http.MethodGet && regexp.MustCompile(`^/inline/[a-z]+$`).MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	} else {
		localRe := regexp.MustCompile(`^/local/[0-9]+$`)
		if localRe.MatchString(r.URL.Path) {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}
}
