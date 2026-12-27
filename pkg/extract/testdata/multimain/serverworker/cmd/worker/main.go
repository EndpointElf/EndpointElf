package main

import (
	"net/http"

	"example.com/serverworker/internal/auth"
	"example.com/serverworker/internal/notify"
	"example.com/serverworker/internal/shared"
	"example.com/serverworker/internal/worker"
	"example.com/serverworker/webui"
	"github.com/gorilla/mux"
)

func main() {
	_ = shared.Name
	_ = worker.Run
	_ = auth.Required
	_ = notify.Slack
	_ = webui.Guides
	_ = mux.NewRouter
	_, _ = http.Get("https://example.com")
}
