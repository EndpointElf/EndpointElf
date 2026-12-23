package api

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type errorResponse struct {
	Error string `json:"error"`
}

func encodeError(w http.ResponseWriter, err error) error {
	return json.NewEncoder(w).Encode(errorResponse{Error: err.Error()})
}

func JsonResponse[T any](w http.ResponseWriter, object T) error {
	w.Header().Set("Content-Type", "application/json")
	data, err := json.Marshal(object)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return encodeError(w, fmt.Errorf("problem rendering json: %w", err))
	}
	_, err = w.Write(data)
	return err
}
