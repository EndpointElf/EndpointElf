package main

import (
	"encoding/json"
	"net/http"
)

type SignupParams struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type SignupResponse struct {
	UserID string `json:"userID"`
}

func registerSignup() {
	routeHandler.Path("/signup").Methods("POST").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params SignupParams
		err := json.NewDecoder(r.Body).Decode(&params)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		json.NewEncoder(w).Encode(SignupResponse{
			UserID: "generated",
		})
	})
}
