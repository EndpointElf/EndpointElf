package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /public", public)
	mux.HandleFunc("GET /unused-apikey", unusedAPIKey)
	mux.HandleFunc("GET /unused-bearer", unusedBearer)
	mux.HandleFunc("GET /used-apikey", usedAPIKey)
	mux.HandleFunc("GET /used-bearer", usedBearer)
	mux.HandleFunc("GET /discarded-handlerfunc", discardedHandlerFunc)
	mux.HandleFunc("GET /local-invoked", localInvoked)
	mux.HandleFunc("GET /local-decl-only", localDeclOnly)
	mux.HandleFunc("GET /local-reassigned", localReassigned)
	mux.HandleFunc("GET /discarded-factory", discardedFactory)
	mux.HandleFunc("GET /kept-factory", keptFactory)
	mux.HandleFunc("GET /assigned-keep", assignedKeep)
	mux.HandleFunc("GET /assigned-discard", assignedDiscard)
	mux.HandleFunc("GET /discarded-ignored", discardedIgnored)
	mux.HandleFunc("GET /discarded-name", discardedName)
	http.ListenAndServe(":8080", mux)
}

func public(w http.ResponseWriter, r *http.Request) {
	callback := func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := r.BasicAuth(); !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	_ = callback
	w.WriteHeader(http.StatusOK)
}

func unusedAPIKey(w http.ResponseWriter, r *http.Request) {
	callback := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	_ = callback
	w.WriteHeader(http.StatusOK)
}

func unusedBearer(w http.ResponseWriter, r *http.Request) {
	callback := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	_ = callback
	w.WriteHeader(http.StatusOK)
}

func usedAPIKey(w http.ResponseWriter, r *http.Request) {
	http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w, r)
}

func usedBearer(w http.ResponseWriter, r *http.Request) {
	(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})(w, r)
}

func discardedHandlerFunc(w http.ResponseWriter, r *http.Request) {
	_ = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	w.WriteHeader(http.StatusOK)
}

func localInvoked(w http.ResponseWriter, r *http.Request) {
	f := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	f(w, r)
}

func localDeclOnly(w http.ResponseWriter, r *http.Request) {
	f := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	_ = f
	w.WriteHeader(http.StatusOK)
}

func localReassigned(w http.ResponseWriter, r *http.Request) {
	f := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	f = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}
	f(w, r)
}

func discard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func keep(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func gate(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func discardedFactory(w http.ResponseWriter, r *http.Request) {
	_ = discard(http.HandlerFunc(gate))
	w.WriteHeader(http.StatusOK)
}

func keptFactory(w http.ResponseWriter, r *http.Request) {
	keep(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func assignedKeep(w http.ResponseWriter, r *http.Request) {
	h := keep(http.HandlerFunc(gate))
	h.ServeHTTP(w, r)
}

func assignedDiscard(w http.ResponseWriter, r *http.Request) {
	h := discard(http.HandlerFunc(gate))
	h.ServeHTTP(w, r)
}

func ignore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func discardedIgnored(w http.ResponseWriter, r *http.Request) {
	ignore(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func discardedName(w http.ResponseWriter, r *http.Request) {
	HandlerFunc := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
	}
	HandlerFunc(http.HandlerFunc(gate)).ServeHTTP(w, r)
}
