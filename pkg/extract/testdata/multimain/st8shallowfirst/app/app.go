package app

import "net/http"

func Deep() { f1() }
func f1()   { f2() }
func f2()   { f3() }
func f3()   { f4() }
func f4()   { f5() }
func f5()   { f6() }
func f6()   { f7() }
func f7()   { Run() }

func Run() {
	Start()
}

func Start() {
	http.ListenAndServe(":8080", http.HandlerFunc(root))
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
