package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-kit/kit/endpoint"
	httptransport "github.com/go-kit/kit/transport/http"
	gorillamux "github.com/gorilla/mux"
)

type Item struct {
	Name string `json:"name"`
}

type itemResponse struct {
	Item Item  `json:"item"`
	Err  error `json:"error"`
}

type ptrResponse struct {
	ID string `json:"id"`
}

type errOnlyResponse struct {
	Err error `json:"error"`
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /item", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /ptr", httptransport.NewServer(ptrEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /anon", httptransport.NewServer(anonEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /factory", httptransport.NewServer(factoryEndpoint(), decodeNop, encodeJSON))
	mux.Handle("GET /errpath", httptransport.NewServer(errPathEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /nil", httptransport.NewServer(nilEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /text", httptransport.NewServer(readerEndpoint, decodeNop, encodeText))
	mux.Handle("GET /mapped", httptransport.NewServer(itemEndpoint, decodeNop, encodeMap))
	mux.Handle("GET /returned", kitHandler())
	mux.Handle("GET /wrapped", wrap(http.HandlerFunc(noopHandler)))
	mux.Handle("GET /dual", httptransport.NewServer(dualEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /bang", httptransport.NewServer(bangEndpoint, decodeNop, encodeJSON))
	mux.HandleFunc("GET /plain", plainHandler)

	r := gorillamux.NewRouter()
	r.Methods("GET").Path("/gorilla-item").Handler(httptransport.NewServer(factoryWithSvc(svc{}), decodeNop, encodeJSON))
	r.Methods("GET").Path("/gorilla-wrap").Handler(wrap(http.HandlerFunc(noopHandler)))
}

func itemEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return itemResponse{Item: Item{Name: "x"}}, nil
}

func ptrEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return &ptrResponse{ID: "1"}, nil
}

func anonEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return struct {
		OK bool `json:"ok"`
	}{OK: true}, nil
}

func factoryEndpoint() endpoint.Endpoint {
	return func(_ context.Context, _ interface{}) (interface{}, error) {
		return itemResponse{Item: Item{Name: "f"}}, nil
	}
}

type svc struct{}

func factoryWithSvc(_ svc) endpoint.Endpoint {
	return factoryEndpoint()
}

func kitHandler() http.Handler {
	return httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON)
}

type leakedResponse struct {
	Secret string `json:"secret"`
}

type wrapPayload struct {
	OK bool `json:"ok"`
}

func leakedEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return leakedResponse{Secret: "nope"}, nil
}

func wrap(h http.Handler) http.Handler {
	_ = h
	_ = httptransport.NewServer(leakedEndpoint, decodeNop, encodeJSON)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wrapPayload{OK: true})
	})
}

func noopHandler(http.ResponseWriter, *http.Request) {}

type alphaResponse struct {
	A int `json:"a"`
}

type betaResponse struct {
	B bool `json:"b"`
}

func dualEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	flag, _ := request.(bool)
	if flag {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

type okResponse struct {
	OK bool `json:"ok"`
}

func bangEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	s, _ := request.(string)
	if !strings.Contains(s, "ok") {
		return okResponse{OK: true}, nil
	}
	return nil, errors.New("nope")
}

func errPathEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	_, ok := request.(string)
	if !ok {
		return itemResponse{Err: errors.New("bad request")}, errors.New("bad request")
	}
	return itemResponse{Item: Item{Name: "ok"}}, nil
}

func nilEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return nil, errors.New("empty")
}

func readerEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	_, ok := request.(string)
	if !ok {
		return errOnlyResponse{Err: errors.New("bad request")}, errors.New("bad request")
	}
	r := strings.NewReader("hello")
	return r, nil
}

func decodeNop(_ context.Context, _ *http.Request) (interface{}, error) {
	return nil, nil
}

func encodeJSON(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func encodeMap(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	out := make(map[string]interface{})
	out["wrapped"] = response
	return json.NewEncoder(w).Encode(out)
}

func encodeText(_ context.Context, w http.ResponseWriter, response interface{}) error {
	if r, ok := response.(io.Reader); ok {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, err := io.Copy(w, r)
		return err
	}
	return nil
}

func plainHandler(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]interface{}{"k": "v"})
}
