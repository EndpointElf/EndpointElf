package main

import (
	"encoding/json"
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func main() {
	r := httprouter.New()
	r.GET("/ping", ping)
	r.GET("/users/:id", getUser)
	r.POST("/users", createUser)
	r.PUT("/users/:id", replaceUser)
	r.PATCH("/users/:id", patchUser)
	r.DELETE("/users/:id", deleteUser)
	r.HEAD("/users/:id", headUser)
	r.OPTIONS("/users", optionsUsers)
	r.Handle(http.MethodGet, "/handle", handleGet)
	r.Handler("PUT", "/handler", http.HandlerFunc(handlerPut))
	r.HandlerFunc(http.MethodPatch, "/handler-func", handlerPatch)
	r.ServeFiles("/static/*filepath", http.Dir("."))
	r.GET("/files/*filepath", getFile)
	r.GET("/fromctx/:name", fromCtx)

	v := httprouter.Router{}
	v.GET("/value", ping)

	p := &httprouter.Router{}
	p.GET("/ptr", ping)

	n := httprouter.New()
	n.GET("/new", ping)
}

func ping(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("pong"))
}

func getUser(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	id := ps.ByName("id")
	expand := r.URL.Query().Get("expand")
	_ = expand
	if r.Header.Get("X-Request-ID") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(User{ID: id, Name: "Ada"})
}

func createUser(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	var req CreateUser
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(User{ID: "1", Name: req.Name})
}

func replaceUser(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func patchUser(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func deleteUser(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func headUser(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusOK)
}

func optionsUsers(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusNoContent)
}

func handleGet(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("handle"))
}

func handlerPut(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func handlerPatch(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}

func getFile(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("filepath")
	w.WriteHeader(http.StatusOK)
}

func fromCtx(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	_ = httprouter.ParamsFromContext(r.Context()).ByName("name")
	w.WriteHeader(http.StatusOK)
}

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateUser struct {
	Name string `json:"name"`
}
