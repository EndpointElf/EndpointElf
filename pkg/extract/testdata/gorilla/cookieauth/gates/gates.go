package gates

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gorilla/sessions"
)

type Auth interface {
	CookieRequired(http.Handler) http.Handler
	KeyRequired(http.Handler) http.Handler
	OptionalCookie(http.Handler) http.Handler
	SessionRequired(http.Handler) http.Handler
	OptionalSession(http.Handler) http.Handler
	Required(http.Handler) http.Handler
}

type identity struct {
	ID string
}

type identityRepo interface {
	Find(ctx context.Context, id interface{}) (*identity, error)
}

type auth struct {
	sessionStore sessions.Store
	userRepo     identityRepo
}

func New() Auth {
	return &auth{sessionStore: store, userRepo: repo}
}

type ctxKey int

const accountKey ctxKey = 1

const sessionCookie = "session"

func (a *auth) CookieRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), accountKey, c.Value))
		next.ServeHTTP(w, r)
	})
}

func (a *auth) KeyRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *auth) OptionalCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil {
			r = r.WithContext(context.WithValue(r.Context(), accountKey, c.Value))
		}
		next.ServeHTTP(w, r)
	})
}

var store sessions.Store

var repo identityRepo

func (a *auth) SessionRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := store.Get(r, sessionCookie)
		if err != nil || session == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		user, _ := session.Values["account"].(string)
		if user == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *auth) OptionalSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := store.Get(r, sessionCookie)
		if err == nil && session != nil {
			_, _ = session.Values["theme"].(string)
		}
		next.ServeHTTP(w, r)
	})
}

type bag interface {
	Get(r *http.Request, name string) (*sessions.Session, error)
}

var holder bag

func HolderRequired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := holder.Get(r, sessionCookie)
		if err != nil || session == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		user, ok := session.Values["account"].(string)
		if !ok || user == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (c *auth) Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := c.sessionStore.Get(r, sessionCookie)
		if err != nil || session == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		userID, _ := session.Values["user_id"].(string)
		userID = strings.TrimSpace(userID)
		if userID == "" {
			profile, ok := session.Values["profile"].(map[string]interface{})
			if !ok {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			user, err := c.userRepo.Find(r.Context(), profile["sub"])
			if user == nil || err != nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			userID = user.ID
		}
		next.ServeHTTP(w, r)
	})
}

func SessionFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := store.Get(r, sessionCookie)
		if err != nil || session == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		user, _ := session.Values["account"].(string)
		if user == "" {
			user, _ = session.Values["email"].(string)
		}
		if user == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Start(w http.ResponseWriter, r *http.Request) {
	session, err := store.Get(r, "device-session")
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	session.Values["state"] = "abc"
	if v := session.Values["theme"]; v != nil {
		_ = v
	}
	if err := store.Save(r, w, session); err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
}

func Guest(w http.ResponseWriter, r *http.Request) {
	session, err := store.Get(r, sessionCookie)
	if err != nil || session == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	loggedIn, _ := session.Values["authenticated"].(bool)
	if loggedIn {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func Callback(w http.ResponseWriter, r *http.Request) {
	session, err := store.Get(r, "device-session")
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	expected, _ := session.Values["state"].(string)
	got := r.URL.Query().Get("state")
	if expected == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(got)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}
