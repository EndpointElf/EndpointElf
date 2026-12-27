package main

import (
	"example.com/fakeservemux/pkg/jobs"
	"example.com/fakeservemux/pkg/shared"
)

type ServeMux struct{}

func (m *ServeMux) HandleFunc(pattern string, h func()) {}

func main() {
	_ = shared.Name
	m := &ServeMux{}
	m.HandleFunc("/jobs", jobs.Run)
}
