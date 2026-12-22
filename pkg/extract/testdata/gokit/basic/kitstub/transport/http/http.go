package http

import (
	"context"
	"net/http"

	"github.com/go-kit/kit/endpoint"
)

type DecodeRequestFunc func(context.Context, *http.Request) (request interface{}, err error)

type EncodeResponseFunc func(context.Context, http.ResponseWriter, interface{}) error

type ServerOption func(*Server)

type ErrorEncoder func(context.Context, error, http.ResponseWriter)

type Server struct {
	e   endpoint.Endpoint
	dec DecodeRequestFunc
	enc EncodeResponseFunc
}

func NewServer(e endpoint.Endpoint, dec DecodeRequestFunc, enc EncodeResponseFunc, options ...ServerOption) *Server {
	return &Server{e: e, dec: dec, enc: enc}
}

func ServerErrorEncoder(ee ErrorEncoder) ServerOption {
	return func(*Server) {}
}

func (s *Server) ServeHTTP(http.ResponseWriter, *http.Request) {}
