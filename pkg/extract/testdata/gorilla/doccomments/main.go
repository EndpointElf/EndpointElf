package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()

	r.HandleFunc("/prev", ok).Methods("GET") // trailing inline must not document /next
	r.HandleFunc("/next", ok).Methods("GET")

	// Standalone doc for /docs
	r.HandleFunc("/docs", ok).Methods("GET")

	// First line of a multi-line group
	// second line is ignored by firstSentence
	r.HandleFunc("/multiline", ok).Methods("GET")

	r.HandleFunc("/block-prev", ok).Methods("GET") /* trailing block */
	r.HandleFunc("/block-next", ok).Methods("GET")

	/*
		Standalone block documents /block-docs
	*/
	r.HandleFunc("/block-docs", ok).Methods("GET")

	r.HandleFunc("/mixed-prev", ok).Methods("GET") // trailing grouped with next line
	// own-line part may document /mixed
	r.HandleFunc("/mixed", ok).Methods("GET")

	// Allowed one blank line above the route

	r.HandleFunc("/blank", ok).Methods("GET")
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
