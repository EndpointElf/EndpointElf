package main

import (
	"encoding/json"
	"net/http"
)

type Widget struct {
	Name string
}

type Gadget struct {
	Kind string
}

func wrap(h func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := h(r)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		switch v := res.(type) {
		case []byte:
			w.Write(v)
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
	}
}

func wrap2(h func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, _ := h(r)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	}
}

func get(r *http.Request) (any, error) {
	return Widget{Name: r.URL.Query().Get("name")}, nil
}

func getGadget(r *http.Request) (any, error) {
	return Gadget{Kind: r.URL.Query().Get("kind")}, nil
}

func raw(r *http.Request) (any, error) {
	return []byte(`ok`), nil
}

func unknown(r *http.Request) (any, error) {
	return r.Context().Value("x"), nil
}

func mixed(r *http.Request) (any, error) {
	if r.URL.Query().Get("alt") != "" {
		return Gadget{Kind: "alt"}, nil
	}
	return Widget{Name: "n"}, nil
}

type api struct{}

func (a api) Get(r *http.Request) (any, error) {
	return Widget{Name: "method"}, nil
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /widgets", wrap(get))
	m.HandleFunc("GET /other", wrap2(get))
	m.HandleFunc("GET /gadgets", wrap(getGadget))
	m.HandleFunc("GET /raw", wrap(raw))
	m.HandleFunc("GET /raw-json", wrap2(raw))
	m.HandleFunc("GET /unknown", wrap(unknown))
	m.HandleFunc("GET /mixed", wrap(mixed))
	m.HandleFunc("GET /method", wrap(api{}.Get))
	m.HandleFunc("GET /lit", wrap(func(r *http.Request) (any, error) {
		return Widget{Name: "lit"}, nil
	}))
	http.ListenAndServe(":8080", m)
}
