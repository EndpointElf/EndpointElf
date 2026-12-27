package main

import "net/http"

type skipItem struct {
	skip bool
}

func main() {
	go http.ListenAndServe(":8081", makeOverwriteHandler())
	go http.ListenAndServe(":8082", makeSelectHandler())
	go http.ListenAndServe(":8083", makeLoopReturnHandler())
	go http.ListenAndServe(":8084", makeLoopContinueHandler())
	go http.ListenAndServe(":8085", makeAliasAfterHandler())
	go http.ListenAndServe(":8086", makeAliasBeforeHandler())
	go http.ListenAndServe(":8087", makeNestedLitHandler())
	go http.ListenAndServe(":8088", makeNamedResultHandler())
	go http.ListenAndServe(":8089", makeSelectBreakHandler())
	go http.ListenAndServe(":8090", makeNestedSwitchBreakHandler())
	go http.ListenAndServe(":8091", makePairHandler())
	http.ListenAndServe(":8080", log(makeHandler()))
}

func makeHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return h
}

func makeOverwriteHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/unused" {
			w.WriteHeader(http.StatusOK)
		}
	})
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/actual" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return h
}

func makeSelectHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/select" {
			w.WriteHeader(http.StatusOK)
		}
	})
	select {
	default:
		return h
	}
}

func makeLoopReturnHandler() http.Handler {
	a := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	x := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-x" {
			w.WriteHeader(http.StatusOK)
		}
	})
	other := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-other" {
			w.WriteHeader(http.StatusOK)
		}
	})
	xs := []int{1}
	h := a
	for _, v := range xs {
		_ = v
		h = x
		return other
	}
	return h
}

func makeLoopContinueHandler() http.Handler {
	a := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-cont-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	x := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-cont-x" {
			w.WriteHeader(http.StatusOK)
		}
	})
	other := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop-cont-other" {
			w.WriteHeader(http.StatusOK)
		}
	})
	xs := []skipItem{{skip: true}}
	h := a
	for _, item := range xs {
		h = x
		if item.skip {
			continue
		}
		return other
	}
	return h
}

func makeAliasAfterHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alias-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alias-b" {
			w.WriteHeader(http.StatusOK)
		}
	})
	result := h
	return result
}

func makeAliasBeforeHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alias-keep-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	result := h
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alias-keep-b" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return result
}

func makeNestedLitHandler() http.Handler {
	_ = func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/nested-a" {
				w.WriteHeader(http.StatusOK)
			}
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nested-b" {
			w.WriteHeader(http.StatusOK)
		}
	})
}

func makeNamedResultHandler() (h http.Handler) {
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/named" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return
}

func makeSelectBreakHandler() http.Handler {
	a := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sel-break-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	b := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sel-break-b" {
			w.WriteHeader(http.StatusOK)
		}
	})
	h := a
	var stop bool
	select {
	default:
		if stop {
			break
		}
		h = b
	}
	return h
}

func makeNestedSwitchBreakHandler() http.Handler {
	a := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nsw-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	x := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nsw-x" {
			w.WriteHeader(http.StatusOK)
		}
	})
	other := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nsw-other" {
			w.WriteHeader(http.StatusOK)
		}
	})
	xs := []int{1}
	h := a
	for _, v := range xs {
		_ = v
		h = x
		switch {
		case true:
			break
		}
		return other
	}
	return h
}

func pairHandlers() (http.Handler, http.Handler) {
	used := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/used" {
			w.WriteHeader(http.StatusOK)
		}
	})
	discarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/discarded" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return used, discarded
}

func makePairHandler() http.Handler {
	h, _ := pairHandlers()
	return h
}

func log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logged" {
			w.WriteHeader(http.StatusNoContent)
		}
		next.ServeHTTP(w, r)
	})
}
