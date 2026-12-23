package userappend

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-kit/kit/endpoint"
	httptransport "github.com/go-kit/kit/transport/http"
)

func append(dst []httptransport.ServerOption, extra httptransport.ServerOption) []httptransport.ServerOption {
	return dst
}

func Handler(e endpoint.Endpoint, dec httptransport.DecodeRequestFunc, enc httptransport.EncodeResponseFunc) http.Handler {
	opts := append([]httptransport.ServerOption{}, httptransport.ServerErrorEncoder(encodeLocked))
	return httptransport.NewServer(e, dec, enc, opts...)
}

func encodeLocked(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}
