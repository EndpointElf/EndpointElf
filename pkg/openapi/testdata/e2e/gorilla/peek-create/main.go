package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gorilla/mux"
)

type File struct {
	ID      string `json:"id"`
	Payload string `json:"payload"`
}

type Options struct {
	Skip bool `json:"skip"`
}

type fileReader struct{}

func NewReader(r io.Reader) *fileReader { return &fileReader{} }

func (fileReader) Read() (File, error) { return File{}, nil }

func readOpts(r *http.Request) (io.ReadCloser, *Options, error) {
	bs, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, err
	}
	opts := &Options{}
	json.Unmarshal(bs, opts)
	return io.NopCloser(bytes.NewReader(bs)), opts, nil
}

func readBody(body io.ReadCloser) ([]byte, error) {
	defer body.Close()
	return io.ReadAll(body)
}

func FileFromJSONWith(bs []byte, opts *Options) (*File, error) {
	type Aux struct {
		ValidateOpts *Options `json:"validateOpts"`
	}
	var aux Aux
	if err := json.Unmarshal(bs, &aux); err != nil {
		return nil, err
	}
	_ = opts
	var f File
	if err := json.NewDecoder(bytes.NewReader(bs)).Decode(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

func createFile(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["fileID"]
	body, opts, err := readOpts(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	bs, err := readBody(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if json.Valid(bs) {
		f, err := FileFromJSONWith(bs, opts)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(f)
		return
	}
	f, err := NewReader(bytes.NewReader(bs)).Read()
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(f)
}

func validateFile(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["fileID"]
	_, opts, err := readOpts(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(opts)
}

func main() {
	r := mux.NewRouter()
	r.Methods("POST").Path("/files/{fileID}").HandlerFunc(createFile)
	r.Methods("POST").Path("/files/{fileID}/new").HandlerFunc(createFile)
	r.Methods("POST").Path("/files/{fileID}/validate").HandlerFunc(validateFile)
	http.ListenAndServe(":8080", r)
}
