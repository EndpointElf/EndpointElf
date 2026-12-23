package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"example.com/gokitbasic/factory"
	"example.com/gokitbasic/userappend"
	"github.com/go-kit/kit/endpoint"
	httptransport "github.com/go-kit/kit/transport/http"
	gorillamux "github.com/gorilla/mux"
)

type Item struct {
	Name string `json:"name"`
}

type itemResponse struct {
	Item Item  `json:"item"`
	Err  error `json:"error"`
}

type ptrResponse struct {
	ID string `json:"id"`
}

type errOnlyResponse struct {
	Err error `json:"error"`
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /item", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /ptr", httptransport.NewServer(ptrEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /anon", httptransport.NewServer(anonEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /factory", httptransport.NewServer(factoryEndpoint(), decodeNop, encodeJSON))
	mux.Handle("GET /errpath", httptransport.NewServer(errPathEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /nil", httptransport.NewServer(nilEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /text", httptransport.NewServer(readerEndpoint, decodeNop, encodeText))
	mux.Handle("GET /mapped", httptransport.NewServer(itemEndpoint, decodeNop, encodeMap))
	mux.Handle("GET /returned", kitHandler())
	mux.Handle("GET /wrapped", wrap(http.HandlerFunc(noopHandler)))
	mux.Handle("GET /dual", httptransport.NewServer(dualEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /bang", httptransport.NewServer(bangEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /cycle", httptransport.NewServer(cycleEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /helperarg", mk(factoryEndpoint()))
	mux.Handle("GET /factorybranch", factoryBranch("a"))
	mux.Handle("GET /factoryhelper", factoryHelperBranch("a"))
	mux.Handle("GET /noterr", httptransport.NewServer(notErrEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /nilreq", httptransport.NewServer(nilReqEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /errvar", httptransport.NewServer(errVarEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /okreassign", httptransport.NewServer(okReassignEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /okifreassign", httptransport.NewServer(okIfReassignEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /okswitchreassign", httptransport.NewServer(okSwitchReassignEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /sameshape", httptransport.NewServer(sameShapeEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /diffshape", httptransport.NewServer(diffShapeEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /discard", httptransport.NewServer(jsonReaderEndpoint, decodeNop, encodeDiscard))
	mux.Handle("GET /fieldcopy", httptransport.NewServer(itemEndpoint, decodeNop, encodeFieldCopy))
	mux.Handle("GET /reflectlog", httptransport.NewServer(itemEndpoint, decodeNop, encodeReflectLog))
	mux.Handle("GET /rawjsontag", httptransport.NewServer(rawTagEndpoint, decodeNop, encodeRawJSONTag))
	mux.Handle("GET /dualwrite", httptransport.NewServer(itemEndpoint, decodeNop, encodeDirectOrUnknown))
	mux.Handle("GET /errnilunknown", httptransport.NewServer(itemEndpoint, decodeNop, encodeErrNilUnknown))
	mux.Handle("GET /lateheader", httptransport.NewServer(itemEndpoint, decodeNop, encodeBodyThenErrorHeader))
	mux.Handle("GET /inlinemap", httptransport.NewServer(itemEndpoint, decodeNop, encodeInlineMapOrDirect))
	mux.Handle("GET /achlike", httptransport.NewServer(itemEndpoint, decodeNop, encodeACHLike))
	mux.Handle("GET /enc-direct", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeConst400)))
	kitOpts := []httptransport.ServerOption{
		httptransport.ServerErrorEncoder(encodeKitError),
	}
	mux.Handle("GET /enc-spread", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, kitOpts...))
	mux.Handle("GET /enc-param", kitWithOpts(itemEndpoint, encodeJSON, kitOpts))
	mux.Handle("GET /errorer", httptransport.NewServer(itemEndpoint, decodeNop, encodeErrorer))
	mux.Handle("GET /maybeok", httptransport.NewServer(itemEndpoint, decodeNop, encodeMaybeOK))
	mux.Handle("GET /created-only", httptransport.NewServer(itemEndpoint, decodeNop, encodeCreatedUnknown, httptransport.ServerErrorEncoder(encodeConst400)))
	mux.Handle("GET /localcode", httptransport.NewServer(itemEndpoint, decodeNop, encodeLocalCode))
	mux.Handle("GET /localmaybe", httptransport.NewServer(itemEndpoint, decodeNop, encodeLocalMaybe))
	mux.Handle("GET /condassign", httptransport.NewServer(itemEndpoint, decodeNop, encodeCondAssign))
	mux.Handle("GET /metrics-helper", httptransport.NewServer(itemEndpoint, decodeNop, encodeMetricsHelper))
	crossOpts := []httptransport.ServerOption{httptransport.ServerErrorEncoder(encodeCaller403)}
	mux.Handle("GET /crossopt", factory.New(itemEndpoint, decodeNop, encodeJSON, crossOpts...))
	mux.Handle("GET /enc-split", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSplitBodies)))
	mux.Handle("GET /enc-altbody", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeAltBodies)))
	mux.Handle("GET /enc-builtin-append", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, append([]httptransport.ServerOption{}, httptransport.ServerErrorEncoder(encodeConst401))...))
	mux.Handle("GET /enc-user-append", userappend.Handler(itemEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /enc-typedmap", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeTypedMap)))
	mux.Handle("GET /enc-translate", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeTranslate)))
	mux.Handle("GET /enc-assign-nil", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeAssignNil)))
	mux.Handle("GET /enc-unpaired", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeUnpaired)))
	mux.Handle("GET /enc-loop-assign", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeLoopAssign)))
	mux.Handle("GET /enc-false-and", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeFalseAnd)))
	mux.Handle("GET /enc-false-or", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeFalseOr)))
	mux.Handle("GET /enc-shadow", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeShadow)))
	mux.Handle("GET /enc-nobody", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeNobody413)))
	mux.Handle("GET /enc-body-then-status", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeBodyThenStatus)))
	mux.Handle("GET /enc-status-then-body", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeStatusThenBody)))
	mux.Handle("GET /enc-status-alts-then-body", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeStatusAltsThenBody)))
	mux.Handle("GET /enc-if-init", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeIfInit)))
	mux.Handle("GET /enc-else-return", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeElseReturn)))
	mux.Handle("GET /enc-cond-clear", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeCondClear)))
	mux.Handle("GET /enc-repair-unpaired", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeRepairUnpaired)))
	registerSwitchGaps(mux)
	registerReassign(mux)
	registerHolders(mux)
	registerPkg(mux)
	mux.HandleFunc("GET /plain", plainHandler)

	r := gorillamux.NewRouter()
	r.Methods("GET").Path("/gorilla-item").Handler(httptransport.NewServer(factoryWithSvc(svc{}), decodeNop, encodeJSON))
	r.Methods("GET").Path("/gorilla-wrap").Handler(wrap(http.HandlerFunc(noopHandler)))
}

func itemEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return itemResponse{Item: Item{Name: "x"}}, nil
}

func ptrEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return &ptrResponse{ID: "1"}, nil
}

func anonEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return struct {
		OK bool `json:"ok"`
	}{OK: true}, nil
}

func factoryEndpoint() endpoint.Endpoint {
	return func(_ context.Context, _ interface{}) (interface{}, error) {
		return itemResponse{Item: Item{Name: "f"}}, nil
	}
}

type svc struct{}

func factoryWithSvc(_ svc) endpoint.Endpoint {
	return factoryEndpoint()
}

func kitHandler() http.Handler {
	return httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON)
}

func mk(e endpoint.Endpoint) http.Handler {
	return httptransport.NewServer(e, decodeNop, encodeJSON)
}

func factoryBranch(which string) http.Handler {
	if which == "a" {
		return httptransport.NewServer(alphaOnly, decodeNop, encodeJSON)
	}
	return httptransport.NewServer(betaOnly, decodeNop, encodeJSON)
}

func factoryHelperBranch(which string) http.Handler {
	if which == "a" {
		return mk(alphaOnly)
	}
	return mk(betaOnly)
}

func alphaOnly(_ context.Context, _ interface{}) (interface{}, error) {
	return alphaResponse{A: 1}, nil
}

func betaOnly(_ context.Context, _ interface{}) (interface{}, error) {
	return betaResponse{B: true}, nil
}

var pkgHandler http.Handler

func registerPkg(mux *http.ServeMux) {
	pkgHandler = httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON)
	mux.Handle("GET /pkg-a", pkgHandler)
	pkgHandler = httptransport.NewServer(ptrEndpoint, decodeNop, encodeJSON)
	mux.Handle("GET /pkg-b", pkgHandler)
}

func registerReassign(mux *http.ServeMux) {
	h := httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON)
	mux.Handle("GET /re-a", h)
	h = httptransport.NewServer(ptrEndpoint, decodeNop, encodeJSON)
	mux.Handle("GET /re-b", h)
}

type holder struct {
	H http.Handler
}

func registerHolders(mux *http.ServeMux) {
	var a, b holder
	a.H = httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON)
	b.H = httptransport.NewServer(ptrEndpoint, decodeNop, encodeJSON)
	mux.Handle("GET /hold-a", a.H)
	mux.Handle("GET /hold-b", b.H)
}

type leakedResponse struct {
	Secret string `json:"secret"`
}

type wrapPayload struct {
	OK bool `json:"ok"`
}

func leakedEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return leakedResponse{Secret: "nope"}, nil
}

func wrap(h http.Handler) http.Handler {
	_ = h
	_ = httptransport.NewServer(leakedEndpoint, decodeNop, encodeJSON)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wrapPayload{OK: true})
	})
}

func noopHandler(http.ResponseWriter, *http.Request) {}

type alphaResponse struct {
	A int `json:"a"`
}

type betaResponse struct {
	B bool `json:"b"`
}

func dualEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	flag, _ := request.(bool)
	if flag {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

func notErrEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	flag, _ := request.(bool)
	if !flag {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

func nilReqEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	if request != nil {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

func errVarEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	var err error
	flag, _ := request.(bool)
	if flag {
		return alphaResponse{A: 1}, err
	}
	return betaResponse{B: true}, nil
}

func okReassignEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	_, ok := request.(string)
	ok = request != nil
	if !ok {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

func okIfReassignEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	s, ok := request.(string)
	if s == "reset" {
		ok = false
	}
	if !ok {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

func okSwitchReassignEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	s, ok := request.(string)
	switch s {
	case "reset":
		ok = false
	}
	if !ok {
		return alphaResponse{A: 1}, nil
	}
	return betaResponse{B: true}, nil
}

type sameA struct {
	Value string `json:"value"`
}

type sameB struct {
	Value string `json:"value"`
}

func sameShapeEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	flag, _ := request.(bool)
	if flag {
		return sameA{Value: "a"}, nil
	}
	return sameB{Value: "b"}, nil
}

type coalesceInner struct {
	Value string `json:"value"`
}

type coalesceA struct {
	X coalesceInner `json:"x"`
	Y coalesceInner `json:"y"`
}

type coalesceB struct {
	X struct {
		Value string `json:"value"`
	} `json:"x"`
	Y struct {
		Value int `json:"value"`
	} `json:"y"`
}

func diffShapeEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	flag, _ := request.(bool)
	if flag {
		return coalesceA{}, nil
	}
	return coalesceB{}, nil
}

func cycleEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	var r any = itemResponse{Item: Item{Name: "c"}}
	r = r
	return r, nil
}

type jsonReader struct {
	N int `json:"n"`
}

func (jsonReader) Read(p []byte) (int, error) {
	return 0, io.EOF
}

func jsonReaderEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return jsonReader{N: 1}, nil
}

type okResponse struct {
	OK bool `json:"ok"`
}

func bangEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	s, _ := request.(string)
	if !strings.Contains(s, "ok") {
		return okResponse{OK: true}, nil
	}
	return nil, errors.New("nope")
}

func errPathEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	_, ok := request.(string)
	if !ok {
		return itemResponse{Err: errors.New("bad request")}, errors.New("bad request")
	}
	return itemResponse{Item: Item{Name: "ok"}}, nil
}

func nilEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return nil, errors.New("empty")
}

func readerEndpoint(_ context.Context, request interface{}) (interface{}, error) {
	_, ok := request.(string)
	if !ok {
		return errOnlyResponse{Err: errors.New("bad request")}, errors.New("bad request")
	}
	r := strings.NewReader("hello")
	return r, nil
}

func decodeNop(_ context.Context, _ *http.Request) (interface{}, error) {
	return nil, nil
}

func encodeJSON(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func encodeMap(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	out := make(map[string]interface{})
	out["wrapped"] = response
	return json.NewEncoder(w).Encode(out)
}

func encodeText(_ context.Context, w http.ResponseWriter, response interface{}) error {
	if r, ok := response.(io.Reader); ok {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, err := io.Copy(w, r)
		return err
	}
	return nil
}

func encodeDiscard(_ context.Context, w http.ResponseWriter, response interface{}) error {
	_, _ = io.Copy(io.Discard, strings.NewReader("noise"))
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func encodeFieldCopy(_ context.Context, w http.ResponseWriter, response interface{}) error {
	v := reflect.ValueOf(response)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	out := make(map[string]interface{}, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		value := v.Field(i).Interface()
		if err, ok := value.(error); ok {
			out["error"] = err.Error()
		} else {
			out[name] = value
		}
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(out)
}

func encodeReflectLog(_ context.Context, w http.ResponseWriter, response interface{}) error {
	_ = reflect.TypeOf(response).String()
	w.Header().Set("Content-Type", "application/json")
	out := map[string]interface{}{"kind": "log"}
	return json.NewEncoder(w).Encode(out)
}

type rawTagResponse struct {
	Item Item  `json:"item,omitempty"`
	Err  error `json:"error,omitempty"`
}

func rawTagEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return rawTagResponse{Item: Item{Name: "x"}}, nil
}

func encodeRawJSONTag(_ context.Context, w http.ResponseWriter, response interface{}) error {
	v := reflect.ValueOf(response)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	out := make(map[string]interface{}, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		field := v.Type().Field(i)
		out[field.Tag.Get("json")] = v.Field(i).Interface()
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(out)
}

func encodeDirectOrUnknown(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	flag, _ := response.(bool)
	if flag {
		return json.NewEncoder(w).Encode(response)
	}
	out := map[string]interface{}{"alt": true}
	return json.NewEncoder(w).Encode(out)
}

func encodeErrNilUnknown(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	var err error
	if e, ok := response.(error); ok {
		err = e
	}
	if err != nil {
		out := map[string]interface{}{"oops": true}
		return json.NewEncoder(w).Encode(out)
	}
	return json.NewEncoder(w).Encode(response)
}

func encodeBodyThenErrorHeader(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	flag, _ := response.(bool)
	if flag {
		out := map[string]interface{}{"alt": true}
		_ = json.NewEncoder(w).Encode(out)
		w.WriteHeader(http.StatusInternalServerError)
		return nil
	}
	return json.NewEncoder(w).Encode(response)
}

func encodeInlineMapOrDirect(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	flag, _ := response.(bool)
	if flag {
		return json.NewEncoder(w).Encode(map[string]any{"alt": true})
	}
	return json.NewEncoder(w).Encode(response)
}

type errorer interface {
	error() error
}

func codeFrom(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusInternalServerError
}

func marshalStructWithError(in interface{}, w http.ResponseWriter) error {
	v := reflect.ValueOf(in)
	out := make(map[string]interface{}, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		value := v.Field(i).Interface()
		if value == nil {
			continue
		}
		if err, ok := value.(error); ok {
			out["error"] = err.Error()
		} else {
			out[name] = value
		}
	}
	return json.NewEncoder(w).Encode(out)
}

func encodeACHLike(_ context.Context, w http.ResponseWriter, response interface{}) error {
	if e, ok := response.(errorer); ok && e.error() != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(codeFrom(e.error()))
		return marshalStructWithError(response, w)
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func kitWithOpts(e endpoint.Endpoint, enc httptransport.EncodeResponseFunc, options []httptransport.ServerOption) http.Handler {
	return httptransport.NewServer(e, decodeNop, enc, options...)
}

var (
	errBug           = fmt.Errorf("snuck into encodeError with err == nil")
	errNotFound      = errors.New("not found")
	errAlreadyExists = errors.New("already exists")
	errTooLarge      = errors.New("too large")
)

func encodeConst400(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func encodeKitError(_ context.Context, err error, w http.ResponseWriter) {
	if err == nil {
		err = errBug
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusFrom(err))
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": err.Error(),
	})
}

func statusFrom(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if errors.Is(err, errTooLarge) {
		return http.StatusRequestEntityTooLarge
	}
	switch err {
	case errNotFound:
		return http.StatusNotFound
	case errAlreadyExists:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func encodeErrorer(_ context.Context, w http.ResponseWriter, response interface{}) error {
	if e, ok := response.(errorer); ok && e.error() != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(statusFrom(e.error()))
		return marshalStructWithError(response, w)
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func statusMaybeOK(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if errors.Is(err, errAlreadyExists) {
		return http.StatusOK
	}
	return http.StatusInternalServerError
}

func encodeMaybeOK(_ context.Context, w http.ResponseWriter, response interface{}) error {
	var err error
	if e, ok := response.(error); ok {
		err = e
	}
	if err != nil {
		w.WriteHeader(statusMaybeOK(err))
		return json.NewEncoder(w).Encode(map[string]any{"alt": true})
	}
	return json.NewEncoder(w).Encode(response)
}

func encodeCreatedUnknown(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	return json.NewEncoder(w).Encode(map[string]any{"created": true})
}

func encodeLocalCode(_ context.Context, w http.ResponseWriter, response interface{}) error {
	if e, ok := response.(errorer); ok && e.error() != nil {
		code := http.StatusInternalServerError
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		return json.NewEncoder(w).Encode(map[string]interface{}{"error": e.error().Error()})
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func encodeLocalMaybe(_ context.Context, w http.ResponseWriter, response interface{}) error {
	var err error
	if e, ok := response.(error); ok {
		err = e
	}
	if err != nil {
		code := statusMaybeOK(err)
		w.WriteHeader(code)
		return json.NewEncoder(w).Encode(map[string]any{"alt": true})
	}
	return json.NewEncoder(w).Encode(response)
}

func encodeCondAssign(_ context.Context, w http.ResponseWriter, response interface{}) error {
	var err error
	if e, ok := response.(error); ok {
		err = e
	}
	flag, _ := response.(bool)
	if flag {
		err = errBug
	}
	if e, ok := response.(errorer); ok && e.error() != nil {
		w.WriteHeader(codeFrom(err))
		return json.NewEncoder(w).Encode(map[string]any{"alt": true})
	}
	return json.NewEncoder(w).Encode(response)
}

func encodeMetricsHelper(_ context.Context, w http.ResponseWriter, response interface{}) error {
	recordMappedStatus(w, errBug)
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}

func recordMappedStatus(w http.ResponseWriter, err error) {
	if err != nil {
		w.WriteHeader(statusFrom(err))
	}
}

func encodeCaller403(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(int(http.StatusForbidden))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func encodeSplitBodies(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		w.WriteHeader(dyn404(err))
		json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
		return
	}
	w.WriteHeader(dyn500(err))
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func dyn404(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusNotFound
}

func dyn500(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusInternalServerError
}

func encodeAltBodies(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]bool{"alpha": true})
		return
	}
	w.WriteHeader(http.StatusBadGateway)
	json.NewEncoder(w).Encode(map[string]bool{"beta": true})
}

func encodeBodyThenStatus(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		json.NewEncoder(w).Encode(map[string]bool{"alpha": true})
	} else {
		json.NewEncoder(w).Encode(map[string]bool{"beta": true})
	}
	w.WriteHeader(dyn502(err))
}

func encodeStatusThenBody(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(dyn502(err))
	if errors.Is(err, errNotFound) {
		json.NewEncoder(w).Encode(map[string]bool{"alpha": true})
	} else {
		json.NewEncoder(w).Encode(map[string]bool{"beta": true})
	}
}

func encodeStatusAltsThenBody(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		w.WriteHeader(http.StatusNotFound)
	} else {
		w.WriteHeader(http.StatusInternalServerError)
	}
	json.NewEncoder(w).Encode(map[string]bool{"shared": true})
}

func encodeIfInit(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if w.WriteHeader(http.StatusBadGateway); errors.Is(err, errNotFound) {
		json.NewEncoder(w).Encode(map[string]bool{"alpha": true})
	} else {
		json.NewEncoder(w).Encode(map[string]bool{"beta": true})
	}
}

func encodeElseReturn(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		w.WriteHeader(dyn404(err))
	} else {
		w.WriteHeader(dyn500(err))
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
}

func encodeCondClear(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	flag := shouldReady()
	w.WriteHeader(mapperCondClear(errBug, flag))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperCondClear(err error, clear bool) int {
	if clear {
		err = nil
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeRepairUnpaired(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	var err2 error
	if err2 == nil {
		err2 = errors.New("seed")
		_, err2 = maybeNilPair()
	}
	w.WriteHeader(codeNil400(err2))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func dyn502(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusBadGateway
}

func encodeConst401(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func encodeTypedMap(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	out := map[string]interface{}{}
	out["error"] = err.Error()
	out["retryable"] = true
	json.NewEncoder(w).Encode(out)
}

func encodeTranslate(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(outerStatus(err))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func outerStatus(err error) int {
	return translateStatus(400)
}

func translateStatus(code int) int {
	return http.StatusNotFound
}

func encodeAssignNil(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperClearsErr(errBug))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperClearsErr(err error) int {
	err = nil
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeUnpaired(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	err2 := errBug
	_, err2 = maybeNilPair()
	w.WriteHeader(codeNil400(err2))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func encodeLoopAssign(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	err2 := errBug
	for i := 0; i < 1; i++ {
		err2 = maybeNilErr()
	}
	w.WriteHeader(codeNil400(err2))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func maybeNilPair() (int, error) {
	return 0, nil
}

func maybeNilErr() error {
	return nil
}

func encodeFalseAnd(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	cause := err
	ready := shouldReady()
	if cause == nil && ready {
		w.WriteHeader(http.StatusOK)
		return
	} else {
		w.WriteHeader(codeNil400(cause))
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "x"})
	}
}

func encodeFalseOr(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	var cause, other error
	if cause == nil || other == nil {
		return
	} else {
		w.WriteHeader(codeNil400(cause))
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "x"})
	}
}

func encodeShadow(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		var err error
		w.WriteHeader(codeNil400(err))
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "x"})
		return
	}
}

func encodeNobody413(_ context.Context, err error, w http.ResponseWriter) {
	w.WriteHeader(http.StatusRequestEntityTooLarge)
}

func codeNil400(err error) int {
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func shouldReady() bool {
	return false
}

func plainHandler(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]interface{}{"k": "v"})
}

func registerSwitchGaps(mux *http.ServeMux) {
	mux.Handle("GET /enc-switch-gap-return", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchGapReturn)))
	mux.Handle("GET /enc-nested-switch-gap", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeNestedSwitchGap)))
	mux.Handle("GET /enc-switch-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchBreak)))
	mux.Handle("GET /enc-switch-labeled-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchLabeledBreak)))
	mux.Handle("GET /enc-switch-inner-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchInnerBreak)))
	mux.Handle("GET /enc-switch-nested-if-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchNestedIfBreak)))
	mux.Handle("GET /enc-switch-nested-if-labeled-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchNestedIfLabeledBreak)))
	mux.Handle("GET /enc-switch-nested-switch-outer-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchNestedSwitchOuterBreak)))
	mux.Handle("GET /enc-switch-select-outer-break", httptransport.NewServer(itemEndpoint, decodeNop, encodeJSON, httptransport.ServerErrorEncoder(encodeSwitchSelectOuterBreak)))
}

func encodeSwitchGapReturn(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case errors.Is(err, errNotFound):
		w.WriteHeader(dyn404(err))
	case errors.Is(err, errBug):
		w.WriteHeader(dyn500(err))
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	default:
		w.WriteHeader(dyn502(err))
	}
	json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
}

func encodeNestedSwitchGap(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if errors.Is(err, errNotFound) {
		w.WriteHeader(dyn404(err))
	} else {
		switch {
		case errors.Is(err, errBug):
			w.WriteHeader(dyn500(err))
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		default:
			w.WriteHeader(dyn502(err))
		}
	}
	json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
}

func encodeSwitchBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchBreak(errBug, shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchBreak(err error, clear, stop bool) int {
	switch {
	case clear:
		err = nil
		if stop {
			break
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchLabeledBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchLabeledBreak(errBug, shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchLabeledBreak(err error, clear, stop bool) int {
outer:
	switch {
	case clear:
		err = nil
		for i := 0; i < 1; i++ {
			if stop {
				break outer
			}
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchInnerBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchInnerBreak(errBug, shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

// The unlabeled break leaves the inner loop, not the switch, so this case
// always returns and the err == nil branch below stays unreachable.
func mapperSwitchInnerBreak(err error, clear bool) int {
	switch {
	case clear:
		err = nil
		for i := 0; i < 1; i++ {
			break
		}
		switch {
		case true:
			break
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchNestedIfBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchNestedIfBreak(errBug, shouldReady(), shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchNestedIfBreak(err error, clear, nested, stop bool) int {
	switch {
	case clear:
		if nested {
			err = nil
			if stop {
				break
			}
			return http.StatusInternalServerError
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchNestedIfLabeledBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchNestedIfLabeledBreak(errBug, shouldReady(), shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchNestedIfLabeledBreak(err error, clear, nested, stop bool) int {
outer:
	switch {
	case clear:
		if nested {
			err = nil
			for i := 0; i < 1; i++ {
				if stop {
					break outer
				}
			}
			return http.StatusInternalServerError
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchNestedSwitchOuterBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchNestedSwitchOuterBreak(errBug, shouldReady(), shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchNestedSwitchOuterBreak(err error, clear, nested, stop bool) int {
outer:
	switch {
	case clear:
		switch {
		case nested:
			err = nil
			if stop {
				break outer
			}
			return http.StatusInternalServerError
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func encodeSwitchSelectOuterBreak(_ context.Context, err error, w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(mapperSwitchSelectOuterBreak(errBug, shouldReady(), shouldReady(), shouldReady()))
	json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
}

func mapperSwitchSelectOuterBreak(err error, clear, nested, stop bool) int {
outer:
	switch {
	case clear:
		if nested {
			err = nil
			select {
			default:
				if stop {
					break outer
				}
			}
			return http.StatusInternalServerError
		}
		return http.StatusInternalServerError
	}
	if err == nil {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
