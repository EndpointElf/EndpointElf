package main

import (
	"encoding/json"
	"net/http"
)

type MyH map[string]any

type Ratio float32

type Point struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Method string `json:"method"`
	Code   int    `json:"code"`
}

type NullBox struct {
	Data *string `json:"data"`
	Name string  `json:"name"`
}

const big = uint64(1) << 63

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
	mux.HandleFunc("GET /null-any", nullAny)
	mux.HandleFunc("GET /null-slice", nullSlice)
	mux.HandleFunc("GET /null-ptr", nullPtr)
	mux.HandleFunc("GET /big-uint", bigUint)
	mux.HandleFunc("GET /big-uint-map", bigUintMap)
	mux.HandleFunc("GET /float32", float32s)
	mux.HandleFunc("GET /float32-map", float32Map)
	mux.HandleFunc("GET /neg-uint8", negUint8)
	mux.HandleFunc("GET /neg-int8", negInt8)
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

func nullAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"error": "x", "data": nil})
}

func nullSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string][]string{"tags": nil, "ok": {"a"}})
}

func nullPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullBox{Data: nil, Name: "x"})
}

func bigUint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": uint64(18446744073709551615), "big": big})
}

func bigUintMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]uint64{"m": 9223372036854775808})
}

func float32s(w http.ResponseWriter, r *http.Request) {
	const tenth float32 = 0.1
	const named Ratio = 0.1
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"x": float32(0.1), "y": tenth, "z": named})
}

func float32Map(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]float32{"x": 0.1})
}

func negUint8(w http.ResponseWriter, r *http.Request) {
	replyUint8(w, uint8(1))
}

func replyUint8(w http.ResponseWriter, n uint8) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -n})
}

func negInt8(w http.ResponseWriter, r *http.Request) {
	replyInt8(w, int8(1))
}

func replyInt8(w http.ResponseWriter, n int8) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -n})
}
