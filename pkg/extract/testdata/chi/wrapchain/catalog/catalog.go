package catalog

import (
	"encoding/json"
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/wrapchain/board"
)

type Record struct {
	Name string `json:"name"`
}

func listRecords(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode([]Record{})
}

func createRecord(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func Routes() *board.Board {
	b := board.New()
	b.Get("/records", listRecords)
	b.Post("/records", createRecord)
	return b
}
