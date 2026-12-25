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

type NullOmit struct {
	Data *string `json:"data,omitempty"`
	Name string  `json:"name"`
}

type NullOmitZero struct {
	Data *string `json:"data,omitzero"`
	Name string  `json:"name"`
}

type Child struct {
	X int `json:"x"`
}

type PtrChildBox struct {
	Child *Child `json:"child"`
	Name  string `json:"name"`
}

type Value interface{}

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
	mux.HandleFunc("GET /neg-local-status", negLocalStatus)
	mux.HandleFunc("GET /shadow-nil", shadowNil)
	mux.HandleFunc("GET /shadow-nil-struct", shadowNilStruct)
	mux.HandleFunc("GET /null-list", nullList)
	mux.HandleFunc("GET /null-list-keyed", nullListKeyed)
	mux.HandleFunc("GET /null-omit", nullOmit)
	mux.HandleFunc("GET /null-omitzero", nullOmitZero)
	mux.HandleFunc("GET /ptr-child-map", ptrChildMap)
	mux.HandleFunc("GET /ptr-child-map-mixed", ptrChildMapMixed)
	mux.HandleFunc("GET /ptr-child-field", ptrChildField)
	mux.HandleFunc("GET /ptr-child-slice", ptrChildSlice)
	mux.HandleFunc("GET /child", childValue)
	mux.HandleFunc("GET /named-any", namedAny)
	mux.HandleFunc("GET /named-any-ptr", namedAnyPtr)
	mux.HandleFunc("GET /local-ident", localIdent)
	mux.HandleFunc("GET /neg-local-ident", negLocalIdent)
	mux.HandleFunc("GET /const-local-ident", constLocalIdent)
	mux.HandleFunc("GET /neg-http-status", negHTTPStatus)
	mux.HandleFunc("GET /ptr-ptr-child-map", ptrPtrChildMap)
	mux.HandleFunc("GET /ptr-ptr-named-any", ptrPtrNamedAny)
	mux.HandleFunc("GET /keyed-array", keyedArray)
	mux.HandleFunc("GET /keyed-struct-slice", keyedStructSlice)
	mux.HandleFunc("GET /keyed-out-of-order", keyedOutOfOrder)
	mux.HandleFunc("GET /keyed-ptr-child", keyedPtrChild)
	mux.HandleFunc("GET /keyed-in-map", keyedInMap)
	mux.HandleFunc("GET /keyed-const-index", keyedConstIndex)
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

func negLocalStatus(w http.ResponseWriter, r *http.Request) {
	http := struct{ StatusOK int }{StatusOK: 7}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -http.StatusOK, "ok": true})
}

func shadowNil(w http.ResponseWriter, r *http.Request) {
	const nil = "value"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"data": nil, "name": "x"})
}

func shadowNilStruct(w http.ResponseWriter, r *http.Request) {
	const nil = "value"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Data any    `json:"data"`
		Name string `json:"name"`
	}{Data: nil, Name: "x"})
}

func nullList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": []any{1, nil, "a"}})
}

func nullListKeyed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{2: nil})
}

func nullOmit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullOmit{Data: nil, Name: "x"})
}

func nullOmitZero(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(NullOmitZero{Data: nil, Name: "x"})
}

func ptrChildMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Child{"data": nil})
}

func ptrChildMapMixed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Child{"data": nil, "ok": {X: 1}})
}

func ptrChildField(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(PtrChildBox{Child: nil, Name: "x"})
}

func ptrChildSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]*Child{nil, {X: 1}})
}

func childValue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Child{X: 1})
}

func namedAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]Value{"data": nil, "name": "x"})
}

func namedAnyPtr(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]*Value{"data": nil})
}

func localIdent(w http.ResponseWriter, r *http.Request) {
	StatusOK := 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": StatusOK, "ok": true})
}

func negLocalIdent(w http.ResponseWriter, r *http.Request) {
	StatusOK := 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -StatusOK, "ok": true})
}

func constLocalIdent(w http.ResponseWriter, r *http.Request) {
	const StatusOK = 7
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": StatusOK, "ok": true})
}

func negHTTPStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"n": -http.StatusOK, "ok": true})
}

func ptrPtrChildMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]**Child{"data": nil})
}

func ptrPtrNamedAny(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]**Value{"data": nil})
}

func keyedArray(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([4]string{2: "c"})
}

func keyedStructSlice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]Child{{X: 1}, 3: {X: 4}})
}

func keyedOutOfOrder(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]int{3: 5, 1: 2})
}

func keyedPtrChild(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]*Child{2: nil})
}

func keyedInMap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tags": []any{2: nil}})
}

func keyedConstIndex(w http.ResponseWriter, r *http.Request) {
	const i = 2
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]any{i: nil})
}
