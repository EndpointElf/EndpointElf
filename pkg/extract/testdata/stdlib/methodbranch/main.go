package main

import (
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthElse)
	mux.HandleFunc("/health2", healthFallthrough)
	mux.HandleFunc("/switchok", switchNon405)
	mux.HandleFunc("/switch405", switch405)
	mux.HandleFunc("/onlypost", onlyPostGuard)
	mux.HandleFunc("/neqelse", neqElse)
	mux.HandleFunc("/queryget", queryGet)
	mux.HandleFunc("/nested", nestedPolarity)
	mux.HandleFunc("/write405", writeAfter405)
	mux.HandleFunc("/helper405", rejectHelper)
	http.ListenAndServe(":8080", mux)
}

func healthElse(rw http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPost {
		rw.WriteHeader(http.StatusAccepted)
	} else {
		rw.WriteHeader(http.StatusOK)
	}
}

func healthFallthrough(rw http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPost {
		rw.WriteHeader(http.StatusAccepted)
		return
	}
	rw.WriteHeader(http.StatusOK)
}

func switchNon405(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func switch405(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPatch:
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func onlyPostGuard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func neqElse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "no", http.StatusMethodNotAllowed)
	} else {
		w.WriteHeader(http.StatusOK)
	}
}

func queryGet(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.URL.Query().Get("q") == "" {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	w.Write([]byte("ok"))
}

func nestedPolarity(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
	} else if r.Method != http.MethodPut {
		http.Error(w, "no", http.StatusMethodNotAllowed)
	} else {
		w.WriteHeader(http.StatusOK)
	}
}

func writeAfter405(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
	w.Write([]byte("no"))
}

func rejectHelper(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	methodNotAllowed(w)
}

func methodNotAllowed(w http.ResponseWriter) {
	http.Error(w, "no", http.StatusMethodNotAllowed)
}
