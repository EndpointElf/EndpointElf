package main

import (
	"errors"
	"net/http"
	"os"
)

type handleFunc func(w http.ResponseWriter, r *http.Request) (int, error)

type apiStatus int

const (
	apiCreated apiStatus = 201
	apiInvalid apiStatus = 400
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("POST /create", handle(create))
	mux.Handle("POST /accept", handle(accept))
	mux.Handle("POST /typed", handle(typed))
	mux.Handle("GET /ignored", ignore(create))
	mux.Handle("GET /ignored-write", ignoreWrite(create))
	mux.Handle("GET /dynamic", handle(dynamic))
	mux.Handle("GET /secure", handle(withUser(create)))
	mux.Handle("GET /fail", handleErr(fail))

	monkey := func(fn handleFunc, prefix string) http.Handler {
		return forward(fn, prefix)
	}
	mux.Handle("POST /forward", monkey(create, ""))
	mux.Handle("POST /nested", monkey(withAdmin(create), ""))
	mux.Handle("POST /prefixed", monkey(create, "/pre"))
	mux.Handle("GET /zero", handle(zeroOK))
	mux.Handle("GET /errconst", handleErrConst(failErr))
	mux.Handle("GET /errnone", handleErrConst(okErr))
	mux.Handle("GET /reassign", handleReassign(create))
	mux.HandleFunc("POST /submit", submit)
	mux.HandleFunc("GET /mixed", mixedWrite)
	mux.Handle("GET /named-err", handleNamedErr(namedBare))
	mux.Handle("GET /zero-else", handleZeroElse(zeroOK))
	mux.Handle("GET /zero-later", handleZeroLater(zeroOK))
	mux.HandleFunc("POST /continue", continueJSON)
	mux.Handle("GET /factory-reassign", handleFactoryReassign(create))
	mux.Handle("GET /assign-err", handleAssignErr(alwaysOK))
	mux.Handle("GET /env-prefix", wrapEnv("x"))
	mux.Handle("GET /named-defer", handleNamedErr(namedDefer))
	mux.Handle("GET /addr-err", handleAddrErr(alwaysOK))
	mux.Handle("GET /branch-prefix", wrapBranch("x", ""))
	mux.Handle("GET /swap-prefix", wrapSwap("", "x"))
	mux.Handle("GET /append-prefix", wrapAppend("pre"))
	mux.Handle("GET /fwd-err", handleNamedErr(forwardTuple))
	mux.Handle("GET /zero-maybe", handleZeroMaybe(zeroOK))
	mux.Handle("GET /capture-prefix", wrapCapture("x"))
	mux.Handle("GET /reset-prefix", wrapReset("x"))
	_ = http.ListenAndServe(":8080", mux)
}

func forward(fn handleFunc, prefix string) http.Handler {
	return wrapPrefix(prefix, handle(fn))
}

func wrapPrefix(prefix string, h http.Handler) http.Handler {
	if prefix == "" || prefix == "/" {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == prefix {
			http.Redirect(w, r, prefix+"/", http.StatusMovedPermanently)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func handle(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func handleErr(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func ignore(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fn(w, r)
	})
}

func ignoreWrite(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fn(w, r)
		w.WriteHeader(http.StatusNoContent)
	})
}

func withUser(fn handleFunc) handleFunc {
	return func(w http.ResponseWriter, r *http.Request) (int, error) {
		if r.Header.Get("Authorization") == "" {
			return http.StatusUnauthorized, nil
		}
		return fn(w, r)
	}
}

func withAdmin(fn handleFunc) handleFunc {
	return withUser(func(w http.ResponseWriter, r *http.Request) (int, error) {
		if r.Header.Get("X-Admin") == "" {
			return http.StatusForbidden, nil
		}
		return fn(w, r)
	})
}

func handleErrConst(fn func(http.ResponseWriter, *http.Request) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
	})
}

func handleReassign(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fn = dynamic
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func handleNamedErr(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func handleZeroElse(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

func handleZeroLater(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleFactoryReassign(fn handleFunc) http.Handler {
	fn = fail
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func handleAssignErr(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if r.URL.Query().Get("bad") != "" {
			err = errMissing
		}
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func wrapEnv(prefix string) http.Handler {
	prefix = os.Getenv("PREFIX")
	if prefix == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

func handleAddrErr(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := fn(w, r)
		if r.URL.Query().Get("bad") != "" {
			setErr(&err)
		}
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
		}
	})
}

func setErr(err *error) {
	*err = errMissing
}

func wrapBranch(prefix, other string) http.Handler {
	if os.Getenv("FLAG") == "1" {
		prefix = other
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	if prefix == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

func wrapSwap(a, b string) http.Handler {
	a, b = b, a
	if a == b {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

func wrapAppend(prefix string) http.Handler {
	prefix += "/"
	if prefix == "/" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

type fwdKey struct{}

func forwardTuple(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("x") == "nil" {
		return http.StatusCreated, nil
	}
	fn := r.Context().Value(fwdKey{}).(handleFunc)
	return fn(w, r)
}

func handleZeroMaybe(fn handleFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, _ := fn(w, r)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if r.URL.Query().Get("x") == "1" {
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

func wrapCapture(prefix string) http.Handler {
	setEmpty := func() {
		prefix = ""
	}
	setEmpty()
	if prefix == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

func wrapReset(prefix string) http.Handler {
	if resetPrefix(&prefix); prefix == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
}

func resetPrefix(p *string) {
	*p = ""
}

func create(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("name") == "" {
		return http.StatusBadRequest, nil
	}
	return http.StatusCreated, nil
}

func accept(w http.ResponseWriter, r *http.Request) (int, error) {
	return http.StatusAccepted, nil
}

func typed(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("name") == "" {
		return int(apiInvalid), nil
	}
	return int(apiCreated), nil
}

func dynamic(w http.ResponseWriter, r *http.Request) (int, error) {
	return unknownCode(r), nil
}

func unknownCode(r *http.Request) int {
	return len(r.URL.Path)
}

func fail(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("id") == "" {
		return http.StatusBadRequest, errMissing
	}
	return http.StatusNoContent, nil
}

func zeroOK(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("name") == "" {
		return http.StatusBadRequest, nil
	}
	return 0, nil
}

func failErr(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("id") == "" {
		return errMissing
	}
	return nil
}

func okErr(w http.ResponseWriter, r *http.Request) error {
	return nil
}

func decode(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.ContentLength > 1024 {
		return http.StatusRequestEntityTooLarge, errMissing
	}
	if r.Header.Get("Content-Type") != "application/json" {
		return http.StatusBadRequest, errMissing
	}
	return 0, nil
}

func submit(w http.ResponseWriter, r *http.Request) {
	if status, err := decode(w, r); err != nil {
		if status == http.StatusRequestEntityTooLarge {
			http.Error(w, "too large", status)
		} else {
			http.Error(w, "invalid json", status)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func mixedCode(w http.ResponseWriter, r *http.Request) (int, error) {
	if r.URL.Query().Get("x") == "" {
		return http.StatusBadRequest, errMissing
	}
	return unknownCode(r), errMissing
}

func mixedWrite(w http.ResponseWriter, r *http.Request) {
	if status, err := mixedCode(w, r); err != nil {
		if status == http.StatusBadRequest {
			http.Error(w, "invalid json", status)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("fallback"))
		return
	}
}

func namedBare(w http.ResponseWriter, r *http.Request) (code int, err error) {
	if r.URL.Query().Get("ok") != "" {
		return http.StatusCreated, nil
	}
	err = errMissing
	return
}

func namedDefer(w http.ResponseWriter, r *http.Request) (code int, err error) {
	defer func() {
		err = errMissing
	}()
	return http.StatusNoContent, nil
}

func alwaysOK(w http.ResponseWriter, r *http.Request) (int, error) {
	return http.StatusNoContent, nil
}

func continueJSON(w http.ResponseWriter, r *http.Request) {
	status, _ := create(w, r)
	if status == http.StatusBadRequest {
		http.Error(w, "bad", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

var errMissing = errors.New("missing")
