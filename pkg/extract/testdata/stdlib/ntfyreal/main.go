package main

import (
	"encoding/json"
	"net/http"
	"regexp"
)

const (
	apiHealthPath  = "/v1/health"
	apiUsersPath   = "/v1/users"
	apiAccountPath = "/v1/account"
)

var topicPathRegex = regexp.MustCompile(`^/[-_A-Za-z0-9]{1,64}$`)

type visitor struct{}

type handleFunc func(http.ResponseWriter, *http.Request, *visitor) error

type Health struct {
	OK bool `json:"ok"`
}

type User struct {
	Name string `json:"name"`
}

type Account struct {
	ID string `json:"id"`
}

type Server struct{}

type event struct{}

func main() {
	s := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	http.ListenAndServe(":8080", mux)
}

func logvr(v *visitor, r *http.Request) *event {
	return &event{}
}

func (e *event) Timing(fn func()) *event {
	fn()
	return e
}

func (e *event) Debug(msg string) {}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	v := &visitor{}
	logvr(v, r).
		Timing(func() {
			if err := s.handleInternal(w, r, v); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}).
		Debug("HTTP request finished")
}

func (s *Server) handleInternal(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		return s.handleHome(w, r, v)
	} else if r.Method == http.MethodGet && r.URL.Path == apiHealthPath {
		return s.handleHealth(w, r, v)
	} else if r.Method == http.MethodGet && r.URL.Path == apiUsersPath {
		return s.ensureAdmin(s.handleUsersGet)(w, r, v)
	} else if r.Method == http.MethodPost && r.URL.Path == apiUsersPath {
		return s.ensureAdmin(s.handleUsersAdd)(w, r, v)
	} else if r.Method == http.MethodDelete && r.URL.Path == apiAccountPath {
		return s.ensureUser(s.withAccountSync(s.handleAccountDelete))(w, r, v)
	} else if r.Method == http.MethodGet && topicPathRegex.MatchString(r.URL.Path) {
		return s.handleTopic(w, r, v)
	}
	http.NotFound(w, r)
	return nil
}

func (s *Server) handleHome(w http.ResponseWriter, _ *http.Request, _ *visitor) error {
	w.WriteHeader(http.StatusOK)
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request, _ *visitor) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	return json.NewEncoder(w).Encode(Health{OK: true})
}

func (s *Server) handleUsersGet(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	_ = r.URL.Query().Get("username")
	w.WriteHeader(http.StatusOK)
	return json.NewEncoder(w).Encode([]User{})
}

func (s *Server) handleUsersAdd(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	var u User
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return err
	}
	w.WriteHeader(http.StatusCreated)
	return nil
}

func (s *Server) handleAccountDelete(w http.ResponseWriter, _ *http.Request, _ *visitor) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleTopic(w http.ResponseWriter, _ *http.Request, _ *visitor) error {
	w.WriteHeader(http.StatusOK)
	return nil
}

func (s *Server) ensureAdmin(next handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if r.Header.Get("X-Admin") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return nil
		}
		return next(w, r, v)
	}
}

func (s *Server) ensureUser(next handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if r.Header.Get("X-User") == "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return nil
		}
		return next(w, r, v)
	}
}

func (s *Server) withAccountSync(next handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		return next(w, r, v)
	}
}
