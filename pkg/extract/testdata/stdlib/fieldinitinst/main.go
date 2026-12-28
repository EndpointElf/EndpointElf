package main

import "net/http"

type API struct {
	mw func(http.Handler) http.Handler
}

func passThrough(next http.Handler) http.Handler {
	return next
}

func requireBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func NewAssigned() *API {
	a := &API{}
	a.mw = requireBearer
	return a
}

func NewPublicAssigned() *API {
	a := &API{}
	a.mw = passThrough
	return a
}

var skipMaybe bool

func NewMaybe() *API {
	a := &API{mw: requireBearer}
	if skipMaybe {
		a.mw = passThrough
	}
	return a
}

func NewOverwritten() *API {
	a := &API{mw: requireBearer}
	a.mw = passThrough
	return a
}

func NewEarlyReturn() *API {
	a := &API{mw: requireBearer}
	if skipMaybe {
		return a
	}
	a.mw = passThrough
	return a
}

func NewForOverwrite() *API {
	a := &API{mw: requireBearer}
	for i := 0; i < 1; i++ {
		a.mw = passThrough
	}
	return a
}

func NewUnrelatedReturn() *API {
	a := &API{mw: requireBearer}
	if skipMaybe {
		return &API{mw: passThrough}
	}
	a.mw = passThrough
	return a
}

func main() {
	public := &API{mw: passThrough}
	private := &API{mw: requireBearer}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /public", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		public.mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /private", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		private.mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /assigned", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewAssigned().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /public-assigned", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewPublicAssigned().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /maybe", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewMaybe().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /overwritten", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewOverwritten().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /early-return", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewEarlyReturn().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /for-overwrite", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewForOverwrite().mw(inner).ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /unrelated-return", func(w http.ResponseWriter, r *http.Request) {
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		NewUnrelatedReturn().mw(inner).ServeHTTP(w, r)
	})
	http.ListenAndServe(":8080", mux)
}
