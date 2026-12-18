package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	router := mux.NewRouter()
	router.Methods("GET").Path("/search").HandlerFunc(search())
}

type SearchResponse struct {
	Products []Product `json:"product"`
}

type Product struct {
	Name  string `json:"name"`
	Price int    `json:"price"`
	UPC   string `json:"upc"`
}

func search() http.HandlerFunc {
	var repo Repository

	return func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		name := vars["name"]

		products, err := repo.Search(r.Context(), name)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-type", "application/json")
		w.WriteHeader(http.StatusOK)

		json.NewEncoder(w).Encode(SearchResponse{
			Products: products,
		})
	}
}

type Repository interface {
	Search(ctx context.Context, name string) ([]Product, error)
}
