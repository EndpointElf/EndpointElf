package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/generics/api"
)

type Status struct {
	State string `json:"state"`
}

type errorResponse struct {
	Error string `json:"error"`
}

type Item struct {
	Name string `json:"name"`
}

type TypeA struct {
	A string `json:"a"`
}

type TypeB struct {
	B int `json:"b"`
}

type Envelope[T any] struct {
	Data T `json:"data"`
}

// SourceData is a named empty interface, matching watchman Entity[T Value].
type SourceData interface{}

type Entity[T SourceData] struct {
	Name       string `json:"name"`
	SourceData T      `json:"sourceData"`
}

func encodeError(w http.ResponseWriter, err error) error {
	return json.NewEncoder(w).Encode(errorResponse{Error: err.Error()})
}

func jsonResponse[T any](w http.ResponseWriter, obj T) error {
	w.Header().Set("Content-Type", "application/json")
	data, err := json.Marshal(obj)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return encodeError(w, err)
	}
	_, err = w.Write(data)
	return err
}

func wrap[T any](w http.ResponseWriter, obj T) error {
	return jsonResponse(w, obj)
}

func rec[T any](w http.ResponseWriter, obj T) {
	_ = jsonResponse(w, obj)
	rec(w, obj)
}

func jsonEncode[T any](w http.ResponseWriter, obj T) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(obj)
}

type helper[T any] struct{}

func (h helper[T]) JSON(w http.ResponseWriter, obj T) error {
	return jsonResponse(w, obj)
}

func (h *helper[T]) JSONPtr(w http.ResponseWriter, obj T) error {
	return jsonResponse(w, obj)
}

func (h helper[T]) Nested(w http.ResponseWriter, obj T) error {
	inner := helper[T]{}
	return inner.JSON(w, obj)
}

// pairHelper has two receiver type params; JSON writes U so a bug that
// bound only T (or swapped T/U) would emit Status instead of Item.
type pairHelper[T, U any] struct{}

func (h pairHelper[T, U]) JSON(w http.ResponseWriter, obj U) error {
	return jsonResponse(w, obj)
}

type boxed struct {
	helper[Status]
}

func writeFail(w http.ResponseWriter, msg string) {
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: msg})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", status)
	mux.HandleFunc("GET /items", items)
	mux.HandleFunc("GET /item-ptr", itemPtr)
	mux.HandleFunc("GET /item-map", itemMap)
	mux.HandleFunc("GET /envelope", envelope)
	mux.HandleFunc("GET /type-a", typeA)
	mux.HandleFunc("GET /type-b", typeB)
	mux.HandleFunc("GET /multi", multi)
	mux.HandleFunc("GET /wrap", wrapped)
	mux.HandleFunc("GET /rec", recursive)
	mux.HandleFunc("GET /explicit", explicit)
	mux.HandleFunc("GET /cross", cross)
	mux.HandleFunc("GET /method", methodRecv)
	mux.HandleFunc("GET /method-ptr", methodPtr)
	mux.HandleFunc("GET /method-map", methodMap)
	mux.HandleFunc("GET /method-nested", methodNested)
	mux.HandleFunc("GET /method-embed", methodEmbed)
	mux.HandleFunc("GET /encode", encodeOnly)
	mux.HandleFunc("GET /inherit", inheritStatus)
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /lists", lists)
	mux.HandleFunc("GET /refresh", refresh)
	mux.HandleFunc("GET /after-switch", afterSwitch)
	mux.HandleFunc("GET /after-helper", afterHelper)
	mux.HandleFunc("GET /entity-iface", entityIface)
	mux.HandleFunc("GET /entity-item", entityItem)
	http.ListenAndServe(":8080", mux)
}

func status(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, Status{State: "ok"})
}

func items(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse[[]Item](w, []Item{{Name: "x"}})
}

func itemPtr(w http.ResponseWriter, r *http.Request) {
	it := Item{Name: "p"}
	_ = jsonResponse[*Item](w, &it)
}

func itemMap(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, map[string]Item{"k": {Name: "m"}})
}

func envelope(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, Envelope[Item]{Data: Item{Name: "e"}})
}

func typeA(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, TypeA{A: "a"})
}

func typeB(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, TypeB{B: 2})
}

func multi(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Alt") != "" {
		_ = jsonResponse(w, TypeB{B: 1})
		return
	}
	_ = jsonResponse(w, TypeA{A: "a"})
}

func wrapped(w http.ResponseWriter, r *http.Request) {
	_ = wrap(w, Status{State: "wrapped"})
}

func recursive(w http.ResponseWriter, r *http.Request) {
	rec(w, Status{State: "rec"})
}

func explicit(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse[Status](w, Status{State: "explicit"})
}

func cross(w http.ResponseWriter, r *http.Request) {
	_ = api.JsonResponse(w, Status{State: "cross"})
}

func methodRecv(w http.ResponseWriter, r *http.Request) {
	h := helper[Status]{}
	_ = h.JSON(w, Status{State: "method"})
}

func methodPtr(w http.ResponseWriter, r *http.Request) {
	h := helper[Item]{}
	_ = h.JSONPtr(w, Item{Name: "ptr"})
}

func methodMap(w http.ResponseWriter, r *http.Request) {
	h := pairHelper[Status, Item]{}
	_ = h.JSON(w, Item{Name: "mapped"})
}

func methodNested(w http.ResponseWriter, r *http.Request) {
	h := helper[Status]{}
	_ = h.Nested(w, Status{State: "nested"})
}

func methodEmbed(w http.ResponseWriter, r *http.Request) {
	b := boxed{}
	_ = b.JSON(w, Status{State: "embed"})
}

func encodeOnly(w http.ResponseWriter, r *http.Request) {
	_ = jsonEncode(w, Item{Name: "enc"})
}

func inheritStatus(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Err") != "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = encodeError(w, errors.New("bad"))
		return
	}
	if r.Header.Get("X-Fail") != "" {
		w.WriteHeader(http.StatusBadRequest)
		writeFail(w, "boom")
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Write([]byte("ok"))
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.WriteHeader(code)
	_ = encodeError(w, err)
}

func healthz(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Down") != "" {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = jsonEncode(w, Status{State: "ok"})
}

func lists(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Err") != "" {
		writeErr(w, http.StatusBadRequest, errors.New("bad"))
		return
	}
	_ = jsonResponse(w, TypeA{A: "ok"})
}

func writeStatusResponse(w http.ResponseWriter, code int, status Status) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(status)
}

func refresh(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Busy") != "" {
		writeStatusResponse(w, http.StatusConflict, Status{State: "busy"})
		return
	}
	writeStatusResponse(w, http.StatusAccepted, Status{State: "ok"})
}

func afterSwitch(w http.ResponseWriter, r *http.Request) {
	switch r.Header.Get("X") {
	case "err":
		w.WriteHeader(http.StatusBadRequest)
		_ = encodeError(w, errors.New("bad"))
		return
	}
	_ = jsonResponse(w, Status{State: "ok"})
}

func writeNotFound(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
}

func afterHelper(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ok") != "" {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok"))
		return
	}
	writeNotFound(w)
	_ = json.NewEncoder(w).Encode(Status{State: "missing"})
}

func entityIface(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, Entity[SourceData]{Name: "x"})
}

func entityItem(w http.ResponseWriter, r *http.Request) {
	_ = jsonResponse(w, Entity[Item]{Name: "x", SourceData: Item{Name: "d"}})
}
