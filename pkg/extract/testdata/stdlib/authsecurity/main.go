package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

type OK struct {
	OK bool `json:"ok"`
}

type PayErr struct {
	Error string `json:"error"`
}

var limited bool

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /apikey", apiKeyMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /bearer", bearerMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /basic", basicAuthMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /decoy", decoyPrefixMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /ratelimit", rateLimitMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /payment", paymentMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /passthrough", passthroughMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /headerpair", headerPairMiddleware(http.HandlerFunc(ok)))
	mux.Handle("GET /orskip", orSkipThenBearer(http.HandlerFunc(ok)))
	mux.HandleFunc("GET /public", ok)
	http.ListenAndServe(":8080", mux)
}

func apiKeyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(PayErr{Error: "missing key"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func basicAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := r.BasicAuth(); !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func decoyPrefixMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Query().Get("q"), "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limited {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func paymentMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Payment") == "" && r.Header.Get("PAYMENT-SIGNATURE") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPaymentRequired)
			json.NewEncoder(w).Encode(PayErr{Error: "payment required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func passthroughMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func headerPairMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-API-Key")
		if token == "" {
			token = r.Header.Get("X-Auth-Token")
		}
		if token == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func orSkipThenBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" || r.Header.Get("X-Auth-Token") == "" {
			_ = r.Header.Get("X-Debug")
		}
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(OK{OK: true})
}
