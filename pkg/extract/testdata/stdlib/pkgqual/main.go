package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/pkgqual/handlers"
)

func main() {
	http.ListenAndServe(":8080", handlers.Root)
}
