package main

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gorilla/mux"
)

func setup() {
	r := mux.NewRouter()

	r.HandleFunc("/", basicHandler)

	r.Handle("/struct", &structHandler{})

	r.Methods("GET").Path("/json").HandlerFunc(jsonHandler)

	r.Methods("GET").Path("/query").HandlerFunc(queryHandler)

	r.Methods("GET").Path("/user").Headers("X-USER-ID", "").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})

	r.Methods("POST").Path("/submit").Headers("Content-Type", "application/json").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})

	r.Methods("GET").Path("/path/{id}").HandlerFunc(pathVariableHandler)

	r.Methods("GET").Path("/closure").HandlerFunc(closureHandler("Hello from Closure"))

	s := r.PathPrefix("/sub").Subrouter()
	s.Methods("GET").Path("/resource").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Subrouter Resource"))
	})

	s.Methods("GET").Path("/other-subresource").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	r.
		PathPrefix("/sub2").
		Subrouter().
		Methods("GET").
		Path("/resource").
		HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("Subrouter Resource"))
		})

	r.Methods("GET").Host("localhost").Schemes("http").Path("/match").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "Matched Route")
	})

	r.Methods("GET").Path("/multiple-responses").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if false {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func basicHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "Basic Handler")
}

type structHandler struct{}

func (h *structHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "Struct Handler")
}

func jsonHandler(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]string{"message": "JSON Handler"})
}

func queryHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("param")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Query Parameter: %s\n", query)
}

func pathVariableHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Path Variable ID: %s\n", id)
}

func closureHandler(msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "Closure Handler: %s\n", msg)
	}
}
