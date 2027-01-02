package main

import (
	"errors"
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
	mux.Handle("GET /reassignboth", reassignBoth(http.HandlerFunc(ok)))
	mux.Handle("GET /errfallback", errFallback(http.HandlerFunc(ok)))
	mux.Handle("GET /nestedalt", nestedAlt(http.HandlerFunc(ok)))
	mux.Handle("GET /overlap", overlapCookie(http.HandlerFunc(ok)))
	mux.Handle("GET /longor", longPathOR(http.HandlerFunc(ok)))
	mux.Handle("GET /orboth", orBothCookies(http.HandlerFunc(ok)))
	mux.Handle("GET /orerr", orErrCookies(http.HandlerFunc(ok)))
	mux.Handle("GET /initreassign", initReassign(http.HandlerFunc(ok)))
	mux.Handle("GET /branchreassign", branchReassign(http.HandlerFunc(ok)))
	mux.Handle("GET /nocookie", noCookieErr(http.HandlerFunc(ok)))
	mux.Handle("GET /nocookieis", noCookieIs(http.HandlerFunc(ok)))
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

func reassignBoth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		c, err = r.Cookie("token")
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func errFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			c, err = r.Cookie("token")
		}
		if err != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func nestedAlt(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			t, e := r.Cookie("token")
			if e != nil || t.Value == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func overlapCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, e1 := r.Cookie(sessionCookie)
		_, e2 := r.Cookie("token")
		if (e1 != nil && e2 != nil) || e1 != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func orBothCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c1, e1 := r.Cookie(sessionCookie)
		c2, e2 := r.Cookie("token")
		if e1 != nil || c1.Value == "" || e2 != nil || c2.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func orErrCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, e1 := r.Cookie(sessionCookie)
		_, e2 := r.Cookie("token")
		if e1 != nil || e2 != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func initReassign(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if c, err = r.Cookie("token"); err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func branchReassign(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			c, err := r.Cookie(sessionCookie)
			if err != nil || c.Value == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			c, err = r.Cookie("token")
			if err != nil || c.Value == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func noCookieErr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == http.ErrNoCookie || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func noCookieIs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if errors.Is(err, http.ErrNoCookie) || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func longPathOR(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/p0" || r.URL.Path == "/p1" || r.URL.Path == "/p2" || r.URL.Path == "/p3" ||
			r.URL.Path == "/p4" || r.URL.Path == "/p5" || r.URL.Path == "/p6" || r.URL.Path == "/p7" ||
			r.URL.Path == "/p8" || r.URL.Path == "/p9" || r.URL.Path == "/p10" || r.URL.Path == "/p11" ||
			r.URL.Path == "/p12" || r.URL.Path == "/p13" || r.URL.Path == "/p14" || r.URL.Path == "/p15" ||
			r.URL.Path == "/p16" || r.URL.Path == "/p17" || r.URL.Path == "/p18" || r.URL.Path == "/p19" ||
			r.URL.Path == "/p20" || r.URL.Path == "/p21" || r.URL.Path == "/p22" || r.URL.Path == "/p23" ||
			r.URL.Path == "/p24" || r.URL.Path == "/p25" || r.URL.Path == "/p26" || r.URL.Path == "/p27" ||
			r.URL.Path == "/p28" || r.URL.Path == "/p29" || r.URL.Path == "/p30" || r.URL.Path == "/p31" ||
			r.URL.Path == "/p32" || r.URL.Path == "/p33" || r.URL.Path == "/p34" || r.URL.Path == "/p35" ||
			r.URL.Path == "/p36" || r.URL.Path == "/p37" || r.URL.Path == "/p38" || r.URL.Path == "/p39" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
