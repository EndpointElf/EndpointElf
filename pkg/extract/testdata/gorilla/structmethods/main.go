package main

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/gorilla/mux"
)

type controller struct{}

func (c *controller) AppendRoutes(router *mux.Router) *mux.Router {
	router.
		Name("instantverify.initiate").
		Methods("POST").
		Path("/accounts/{accountID}/bank-accounts/{bankAccountID}/verify").
		HandlerFunc(c.initiate)

	return router
}

type Object struct {
	ID string `json:"id"`
}

func (c *controller) initiate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)

	response := Object{ID: "foo"}
	json.NewEncoder(w).Encode(response)
}

func main() {
	r := mux.NewRouter()
	c := &controller{}
	r = c.AppendRoutes(r)

	log.Fatal(http.ListenAndServe(":8080", r))
}
