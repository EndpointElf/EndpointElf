package rpc

type Server struct{}

func New() *Server { return &Server{} }

func (s *Server) Serve() error { return nil }
