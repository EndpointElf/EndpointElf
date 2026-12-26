package main

import (
	"encoding/json"
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/pathcheckmw/auth"
	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/pathcheckmw/notify"
	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/pathcheckmw/webui"
)

type pong struct {
	OK bool `json:"ok"`
}

func main() {
	_ = auth.Required
	_ = webui.Guides
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = notify.Slack("ping")
		w.Header().Set("Content-Type", "application/json")
		out := w
		json.NewEncoder(out).Encode(pong{OK: true})
	})
	_ = &http.Server{Addr: ":8080", Handler: handler}
}
