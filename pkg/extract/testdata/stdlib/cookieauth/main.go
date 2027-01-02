package main

import (
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /items", requireCookie(http.HandlerFunc(ok)))
	mux.Handle("GET /pair", requirePair(http.HandlerFunc(ok)))
	mux.Handle("GET /keys", requireKey(http.HandlerFunc(ok)))
	mux.Handle("GET /prefs", optionalCookie(http.HandlerFunc(ok)))
	mux.Handle("GET /anon", cookieFallback(http.HandlerFunc(ok)))
	mux.Handle("GET /emptyval", emptyPresentCookie(http.HandlerFunc(ok)))
	mux.Handle("GET /altcookies", altCookies(http.HandlerFunc(ok)))
	mux.Handle("GET /eithercookie", eitherCookie(http.HandlerFunc(ok)))
	mux.Handle("GET /cookieorkey", cookieOrKey(http.HandlerFunc(ok)))
	mux.HandleFunc("GET /public", ok)
	http.ListenAndServe(":8080", mux)
}

const sessionCookie = "session"

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func requireCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requirePair(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, err := r.Cookie(sessionCookie)
		if err != nil || sess.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		token, err := r.Cookie("token")
		if err != nil || token.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func optionalCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil && c.Value != "" {
			_ = c.Value
		}
		next.ServeHTTP(w, r)
	})
}

func cookieFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		_ = c.Value
		next.ServeHTTP(w, r)
	})
}

func emptyPresentCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil && c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func altCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			c, err = r.Cookie("token")
		}
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func eitherCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, e1 := r.Cookie(sessionCookie)
		_, e2 := r.Cookie("token")
		if e1 != nil && e2 != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func cookieOrKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if (err != nil || c.Value == "") && r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
