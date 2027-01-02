package mcp

import "net/http"

type Server struct{}

type Implementation struct {
	Name    string
	Version string
}

type StreamableHTTPOptions struct {
	Stateless bool
}

func NewServer(impl *Implementation, opts any) *Server {
	return &Server{}
}

func NewStreamableHTTPHandler(getServer func(*http.Request) *Server, opts *StreamableHTTPOptions) http.Handler {
	return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
}
