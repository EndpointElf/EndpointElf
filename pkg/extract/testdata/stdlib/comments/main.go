package main

import "net/http"

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("/prev", h) // trailing inline must not document /next
	mux.HandleFunc("/next", h)

	// Welcome page
	mux.HandleFunc("/home", h)
}

func h(http.ResponseWriter, *http.Request) {}
