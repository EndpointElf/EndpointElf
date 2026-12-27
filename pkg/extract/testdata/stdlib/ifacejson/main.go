package main

import (
	"encoding/json"
	"net/http"
)

type Msg struct {
	Text string `json:"text"`
}

type apiMessage struct {
	Sender  string `json:"sender,omitempty"`
	Message *Msg   `json:"message"`
}

type Cluster interface {
	ForwardMessage(m *Msg) error
	ServeHTTP(m *Msg) error
}

type meshCluster struct{}

func (meshCluster) ForwardMessage(m *Msg) error {
	_, err := json.Marshal(&apiMessage{Message: m})
	return err
}

func (meshCluster) ServeHTTP(m *Msg) error {
	_, err := json.Marshal(&apiMessage{Message: m})
	return err
}

func main() {
	var c Cluster = meshCluster{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /pub", func(w http.ResponseWriter, r *http.Request) {
		_ = c.ForwardMessage(&Msg{Text: "hi"})
		_ = c.ServeHTTP(&Msg{Text: "hi"})
		w.WriteHeader(http.StatusOK)
	})
	http.ListenAndServe(":8080", mux)
}
