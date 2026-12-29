package main

import (
	"net/http"
	"strings"
)

type headerLogger struct{}

func (headerLogger) WriteHeader(int) {}

const StatusUnauthorized = 200

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /method-filter", methodFilter)
	mux.HandleFunc("POST /method-filter", methodFilter)
	mux.HandleFunc("/", dispatchAuth)
	mux.HandleFunc("GET /helper-and", helperAnd)
	mux.HandleFunc("GET /basic-init", basicInitAnd)
	mux.HandleFunc("GET /http-error", httpErrorBearer)
	mux.HandleFunc("GET /prefix-basic", prefixBasic)
	mux.HandleFunc("GET /logger-writeheader", loggerWriteHeader)
	mux.HandleFunc("GET /local-status", localStatusConst)
	mux.HandleFunc("GET /query-apikey", queryAPIKey)
	mux.HandleFunc("GET /exclusive-mode", exclusiveMode)
	http.ListenAndServe(":8080", mux)
}

func methodFilter(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func dispatchAuth(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/public":
		w.WriteHeader(http.StatusOK)
		return
	case "/private":
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func helperAnd(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	requireToken(w, r)
	w.WriteHeader(http.StatusOK)
}

func requireToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Auth-Token") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func basicInitAnd(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := r.BasicAuth(); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func httpErrorBearer(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func prefixBasic(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func loggerWriteHeader(w http.ResponseWriter, r *http.Request) {
	var log headerLogger
	if r.Header.Get("X-API-Key") == "" {
		log.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func localStatusConst(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func queryAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func exclusiveMode(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Mode") == "key" && r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-Mode") != "key" && r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}
