package main

import (
	"encoding/json"
	"net/http"
)

type MyH map[string]any

type Point struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Method string `json:"method"`
	Code   int    `json:"code"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /any-map", anyMapLit)
	mux.HandleFunc("GET /iface-map", ifaceMapLit)
	mux.HandleFunc("GET /named", namedH)
	mux.HandleFunc("GET /strings", stringMap)
	mux.HandleFunc("GET /ints", intMap)
	mux.HandleFunc("GET /var", varAnyMap)
	mux.HandleFunc("GET /point", point)
	mux.HandleFunc("GET /drop-var", dropVar)
	http.ListenAndServe(":8080", mux)
}

func anyMapLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"error": "x", "code": http.StatusTeapot, "n": -1})
}

func ifaceMapLit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"error": "x", "code": 42})
}

func namedH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(MyH{"error": "x", "code": 1})
}

func stringMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"error": "x"})
}

func intMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{"n": 1})
}

func varAnyMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var m map[string]any
	json.NewEncoder(w).Encode(m)
}

func point(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Point{X: -1, Y: 2, Method: http.MethodGet, Code: http.StatusTooManyRequests})
}

func dropVar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	code := http.StatusOK
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "code": code})
}
