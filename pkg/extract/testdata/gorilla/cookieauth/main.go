package main

import (
	"net/http"

	"example.com/cookieauth/catalog"
	"example.com/cookieauth/gates"
	"github.com/gorilla/mux"
)

func main() {
	m := mux.NewRouter()
	a := gates.New()

	cookies := m.NewRoute().Subrouter()
	cookies.Use(a.CookieRequired)
	catalog.MountItems(cookies)

	keys := m.NewRoute().Subrouter()
	keys.Use(a.KeyRequired)
	catalog.MountKeys(keys)

	prefs := m.NewRoute().Subrouter()
	prefs.Use(a.OptionalCookie)
	catalog.MountPrefs(prefs)

	sessions := m.NewRoute().Subrouter()
	sessions.Use(a.SessionRequired)
	catalog.MountAccounts(sessions)

	held := m.NewRoute().Subrouter()
	held.Use(gates.HolderRequired)
	catalog.MountHeld(held)

	roster := m.NewRoute().Subrouter()
	roster.Use(gates.SessionFallback)
	catalog.MountRoster(roster)

	members := m.NewRoute().Subrouter()
	members.Use(a.Required)
	catalog.MountMembers(members)

	theme := m.NewRoute().Subrouter()
	theme.Use(a.OptionalSession)
	catalog.MountTheme(theme)

	m.HandleFunc("/start", gates.Start).Methods("GET")
	m.HandleFunc("/guest", gates.Guest).Methods("GET")
	m.HandleFunc("/callback", gates.Callback).Methods("GET")
	m.HandleFunc("/decoy", decoy).Methods("GET")
	m.HandleFunc("/public", public).Methods("GET")
	http.ListenAndServe(":8080", m)
}

func public(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

type bag struct {
	Values map[interface{}]interface{}
}

type stash interface {
	Get(r *http.Request, name string) (*bag, error)
}

var locker stash

func decoy(w http.ResponseWriter, r *http.Request) {
	rec, err := locker.Get(r, "session")
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	user, _ := rec.Values["account"].(string)
	if user == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}
