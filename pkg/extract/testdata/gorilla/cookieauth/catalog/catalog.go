package catalog

import (
	"net/http"

	"github.com/gorilla/mux"
)

func MountItems(r *mux.Router) {
	r.HandleFunc("/items", ok).Methods("GET")
}

func MountAccounts(r *mux.Router) {
	r.HandleFunc("/accounts", ok).Methods("GET")
}

func MountHeld(r *mux.Router) {
	r.HandleFunc("/held", ok).Methods("GET")
}

func MountPrefs(r *mux.Router) {
	r.HandleFunc("/prefs", ok).Methods("GET")
}

func MountTheme(r *mux.Router) {
	r.HandleFunc("/theme", ok).Methods("GET")
}

func MountKeys(r *mux.Router) {
	r.HandleFunc("/keys", ok).Methods("GET")
}

func MountRoster(r *mux.Router) {
	r.HandleFunc("/roster", ok).Methods("GET")
}

func MountMembers(r *mux.Router) {
	r.HandleFunc("/members", ok).Methods("GET")
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
