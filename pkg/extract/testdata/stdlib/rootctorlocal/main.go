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
	go http.ListenAndServe(":8092", makeIIFEHandler())
	go http.ListenAndServe(":8093", makeContinueAssignHandler())
	go http.ListenAndServe(":8094", makeFwdSlot0Handler())
	go http.ListenAndServe(":8095", makeFwdSlot1Handler())
	go http.ListenAndServe(":8096", makeRecHandler())
	go http.ListenAndServe(":8097", makeCapturedIIFEHandler())
	go http.ListenAndServe(":8098", makeCapturedIIFEAssignHandler())
	go http.ListenAndServe(":8099", makeNestedCapturedIIFEHandler())
	go http.ListenAndServe(":8100", makeLabeledBreakHandler())
	go http.ListenAndServe(":8101", makeLabeledBreakInnerLoopHandler())
	go http.ListenAndServe(":8102", makeLabeledBreakInnerSwitchHandler())
	go http.ListenAndServe(":8103", makeLabeledContinueHandler())
	go http.ListenAndServe(":8104", makeFallthroughHandler())
	go http.ListenAndServe(":8105", makeInfLoopBreakHandler())
	go http.ListenAndServe(":8106", makeInfLoopContinueHandler())
	go http.ListenAndServe(":8107", makeForPostHandler())
	go http.ListenAndServe(":8108", makeLabeledSwitchExitHandler())
	go http.ListenAndServe(":8109", makeGotoHandler())
	go http.ListenAndServe(":8110", makeFallthroughAllRetHandler())
	go http.ListenAndServe(":8111", makeIIFECallTimeHandler())
	go http.ListenAndServe(":8112", makeBackwardGotoHandler())
	go http.ListenAndServe(":8113", makeLabeledContinuePostHandler())
	go http.ListenAndServe(":8114", makeLabeledContinueExitHandler())
	go http.ListenAndServe(":8115", makePostExitHandler())
	go http.ListenAndServe(":8116", makePostExitInfHandler())
	go http.ListenAndServe(":8117", makeIIFELoopHandler())
	go http.ListenAndServe(":8118", makeBackwardGotoIIFEHandler())
	go http.ListenAndServe(":8119", makeStarvedRepassHandler())
	go http.ListenAndServe(":8120", makePkgEmptySnapHandler())
	go http.ListenAndServe(":8121", makeManyBackwardGotoHandler())
	go http.ListenAndServe(":8122", makeSuppressedInnerLoopHandler())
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

func makeIIFEHandler() http.Handler {
	return func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/iife" {
				w.WriteHeader(http.StatusOK)
			}
		})
	}()
}

func makeContinueAssignHandler() http.Handler {
	a := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cont-a" {
			w.WriteHeader(http.StatusOK)
		}
	})
	x := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cont-x" {
			w.WriteHeader(http.StatusOK)
		}
	})
	y := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cont-y" {
			w.WriteHeader(http.StatusOK)
		}
	})
	other := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cont-other" {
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
		h = y
		return other
	}
	return h
}

func pairFwdUsedDiscarded() (http.Handler, http.Handler) {
	used := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fwd-used" {
			w.WriteHeader(http.StatusOK)
		}
	})
	discarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fwd-discarded" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return used, discarded
}

func forwardUsedDiscarded() (http.Handler, http.Handler) {
	return pairFwdUsedDiscarded()
}

func makeFwdSlot0Handler() http.Handler {
	h, _ := forwardUsedDiscarded()
	return h
}

func pairFwdFirstSecond() (http.Handler, http.Handler) {
	first := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fwd-first" {
			w.WriteHeader(http.StatusOK)
		}
	})
	second := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fwd-second" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return first, second
}

func forwardFirstSecond() (http.Handler, http.Handler) {
	return pairFwdFirstSecond()
}

func makeFwdSlot1Handler() http.Handler {
	_, h := forwardFirstSecond()
	return h
}

func recOK(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/rec-ok" {
		w.WriteHeader(http.StatusOK)
	}
}

func recPair(n int) (http.Handler, error) {
	if n > 0 {
		return recPair(n - 1)
	}
	return http.HandlerFunc(recOK), nil
}

func makeRecHandler() http.Handler {
	h, _ := recPair(1)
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

func iifeUnused(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-unused" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeActual(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-actual" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeAsgUnused(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-asg-unused" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeAsgActual(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-asg-actual" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeNestUnused(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-nest-unused" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeNestActual(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-nest-actual" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkLoopA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-loop-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkLoopX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-loop-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkLoopOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-loop-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkSwA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-sw-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkSwX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-sw-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblBrkSwOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-brk-sw-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func ftA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ft-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func ftX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ft-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func ftOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ft-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func infA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/inf-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func infX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/inf-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func infContA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/inf-cont-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func infContX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/inf-cont-x" {
		w.WriteHeader(http.StatusOK)
	}
}

func makeCapturedIIFEHandler() http.Handler {
	h := http.HandlerFunc(iifeUnused)
	h = http.HandlerFunc(iifeActual)
	return func() http.Handler { return h }()
}

func makeCapturedIIFEAssignHandler() http.Handler {
	h := http.HandlerFunc(iifeAsgUnused)
	h = http.HandlerFunc(iifeAsgActual)
	x := func() http.Handler { return h }()
	return x
}

func makeNestedCapturedIIFEHandler() http.Handler {
	h := http.HandlerFunc(iifeNestUnused)
	h = http.HandlerFunc(iifeNestActual)
	return func() http.Handler {
		return func() http.Handler { return h }()
	}()
}

func makeLabeledBreakHandler() http.Handler {
	a := http.HandlerFunc(lblBrkA)
	x := http.HandlerFunc(lblBrkX)
	other := http.HandlerFunc(lblBrkOther)
	h := a
Outer:
	for _, stop := range []bool{true} {
		h = x
		if stop {
			break Outer
		}
		return other
	}
	return h
}

func makeLabeledBreakInnerLoopHandler() http.Handler {
	a := http.HandlerFunc(lblBrkLoopA)
	x := http.HandlerFunc(lblBrkLoopX)
	other := http.HandlerFunc(lblBrkLoopOther)
	h := a
Outer:
	for _, stop := range []bool{true} {
		h = x
		for {
			if stop {
				break Outer
			}
		}
		return other
	}
	return h
}

func makeLabeledBreakInnerSwitchHandler() http.Handler {
	a := http.HandlerFunc(lblBrkSwA)
	x := http.HandlerFunc(lblBrkSwX)
	other := http.HandlerFunc(lblBrkSwOther)
	h := a
Outer:
	for _, stop := range []bool{true} {
		h = x
		switch {
		case true:
			if stop {
				break Outer
			}
		}
		return other
	}
	return h
}

func makeLabeledContinueHandler() http.Handler {
	a := http.HandlerFunc(lblContA)
	x := http.HandlerFunc(lblContX)
	other := http.HandlerFunc(lblContOther)
	h := a
Outer:
	for _, stop := range []bool{true} {
		h = x
		if stop {
			continue Outer
		}
		return other
	}
	return h
}

func makeFallthroughHandler() http.Handler {
	a := http.HandlerFunc(ftA)
	x := http.HandlerFunc(ftX)
	other := http.HandlerFunc(ftOther)
	n := 1
	h := a
	switch n {
	case 1:
		h = x
		fallthrough
	case 2:
		return h
	}
	return other
}

func makeInfLoopBreakHandler() http.Handler {
	a := http.HandlerFunc(infA)
	x := http.HandlerFunc(infX)
	h := a
	for {
		h = x
		break
	}
	return h
}

func makeInfLoopContinueHandler() http.Handler {
	a := http.HandlerFunc(infContA)
	x := http.HandlerFunc(infContX)
	h := a
	first := true
	for {
		if first {
			first = false
			h = x
			continue
		}
		break
	}
	return h
}

func forPostA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/for-post-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func forPostB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/for-post-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblExitA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-exit-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblExitX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-exit-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func gotoA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/goto-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func gotoB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/goto-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func ftRetH(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ft-ret-h" {
		w.WriteHeader(http.StatusOK)
	}
}
func ftRetOther(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ft-ret-other" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeSnapA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-snap-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeSnapX(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-snap-x" {
		w.WriteHeader(http.StatusOK)
	}
}
func backGotoA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/back-goto-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func backGotoB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/back-goto-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContPostA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-post-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContPostB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-post-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContExitA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-exit-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func lblContExitB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/lbl-cont-exit-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitC(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-c" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitInfA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-inf-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitInfB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-inf-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func postExitInfC(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/post-exit-inf-c" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeLoopA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-loop-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func iifeLoopB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/iife-loop-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func backGotoIifeA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/back-goto-iife-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func backGotoIifeB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/back-goto-iife-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func starvedRepassA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/starved-repass-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func starvedRepassB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/starved-repass-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func starvedRepassC(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/starved-repass-c" {
		w.WriteHeader(http.StatusOK)
	}
}

func makeForPostHandler() http.Handler {
	a := http.HandlerFunc(forPostA)
	b := http.HandlerFunc(forPostB)
	h := a
	for i := 0; i < 2; i, h = i+1, b {
		if i == 1 {
			return h
		}
	}
	return h
}

func makeLabeledSwitchExitHandler() http.Handler {
	h := http.HandlerFunc(lblExitA)
Exit:
	switch {
	default:
		h = http.HandlerFunc(lblExitX)
		break Exit
	}
	return h
}

func makeGotoHandler() http.Handler {
	h := http.HandlerFunc(gotoA)
	goto L
	h = http.HandlerFunc(gotoB)
L:
	return h
}

func makeFallthroughAllRetHandler() http.Handler {
	h := http.HandlerFunc(ftRetH)
	other := http.HandlerFunc(ftRetOther)
	c := true
	switch {
	case c:
		fallthrough
	default:
		return h
	}
	return other
}

func makeIIFECallTimeHandler() http.Handler {
	h := http.HandlerFunc(iifeSnapA)
	result := func() http.Handler { return h }()
	r2 := result
	h = http.HandlerFunc(iifeSnapX)
	return r2
}

func makeBackwardGotoHandler() http.Handler {
	a := http.HandlerFunc(backGotoA)
	b := http.HandlerFunc(backGotoB)
	var flag bool
	h := a
L:
	if flag {
		return h
	}
	flag = true
	h = b
	goto L
}

func makeLabeledContinuePostHandler() http.Handler {
	a := http.HandlerFunc(lblContPostA)
	b := http.HandlerFunc(lblContPostB)
	h := a
Outer:
	for i := 0; i < 2; i, h = i+1, b {
		if i == 0 {
			continue Outer
		}
		return h
	}
	return h
}

func makeLabeledContinueExitHandler() http.Handler {
	a := http.HandlerFunc(lblContExitA)
	b := http.HandlerFunc(lblContExitB)
	h := a
Outer:
	for i := 0; i < 1; i++ {
		h = b
		continue Outer
	}
	return h
}

func makePostExitHandler() http.Handler {
	a := http.HandlerFunc(postExitA)
	b := http.HandlerFunc(postExitB)
	c := http.HandlerFunc(postExitC)
	h := a
	for i := 0; i < 1; i, h = i+1, b {
		h = c
	}
	return h
}

func makePostExitInfHandler() http.Handler {
	a := http.HandlerFunc(postExitInfA)
	b := http.HandlerFunc(postExitInfB)
	c := http.HandlerFunc(postExitInfC)
	h := a
	for i := 0; ; i, h = i+1, b {
		h = c
		break
	}
	return h
}

func makeIIFELoopHandler() http.Handler {
	h := http.HandlerFunc(iifeLoopA)
	var result http.Handler
	for i := 0; i < 2; i++ {
		result = func() http.Handler { return h }()
		h = http.HandlerFunc(iifeLoopB)
	}
	return result
}

func makeBackwardGotoIIFEHandler() http.Handler {
	a := http.HandlerFunc(backGotoIifeA)
	b := http.HandlerFunc(backGotoIifeB)
	var flag bool
	h := a
L:
	if flag {
		return func() http.Handler { return h }()
	}
	flag = true
	h = b
	goto L
}

func makeStarvedRepassHandler() http.Handler {
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	for i := 0; i < 2; i = i + 1 {
	}
	a := http.HandlerFunc(starvedRepassA)
	b := http.HandlerFunc(starvedRepassB)
	c := http.HandlerFunc(starvedRepassC)
	h := a
	for i := 0; i < 2; i, h = i+1, b {
		if i == 1 {
			return h
		}
	}
	return c
}

func pkgEmptySnapA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/pkg-snap-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func pkgEmptySnapB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/pkg-snap-b" {
		w.WriteHeader(http.StatusOK)
	}
}

var pkgEmptySnapH http.Handler = http.HandlerFunc(pkgEmptySnapA)

func makePkgEmptySnapHandler() http.Handler {
	result := func() http.Handler { return pkgEmptySnapH }()
	pkgEmptySnapH = http.HandlerFunc(pkgEmptySnapB)
	return result
}

func manyGotoA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/many-goto-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func manyGotoB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/many-goto-b" {
		w.WriteHeader(http.StatusOK)
	}
}

func makeManyBackwardGotoHandler() http.Handler {
	{
		f1 := false
	L1:
		if !f1 {
			f1 = true
			goto L1
		}
	}
	{
		f2 := false
	L2:
		if !f2 {
			f2 = true
			goto L2
		}
	}
	{
		f3 := false
	L3:
		if !f3 {
			f3 = true
			goto L3
		}
	}
	{
		f4 := false
	L4:
		if !f4 {
			f4 = true
			goto L4
		}
	}
	{
		f5 := false
	L5:
		if !f5 {
			f5 = true
			goto L5
		}
	}
	{
		f6 := false
	L6:
		if !f6 {
			f6 = true
			goto L6
		}
	}
	{
		f7 := false
	L7:
		if !f7 {
			f7 = true
			goto L7
		}
	}
	{
		f8 := false
	L8:
		if !f8 {
			f8 = true
			goto L8
		}
	}
	{
		f9 := false
	L9:
		if !f9 {
			f9 = true
			goto L9
		}
	}
	{
		f10 := false
	L10:
		if !f10 {
			f10 = true
			goto L10
		}
	}
	{
		f11 := false
	L11:
		if !f11 {
			f11 = true
			goto L11
		}
	}
	{
		f12 := false
	L12:
		if !f12 {
			f12 = true
			goto L12
		}
	}
	{
		f13 := false
	L13:
		if !f13 {
			f13 = true
			goto L13
		}
	}
	{
		f14 := false
	L14:
		if !f14 {
			f14 = true
			goto L14
		}
	}
	{
		f15 := false
	L15:
		if !f15 {
			f15 = true
			goto L15
		}
	}
	{
		f16 := false
	L16:
		if !f16 {
			f16 = true
			goto L16
		}
	}
	a := http.HandlerFunc(manyGotoA)
	b := http.HandlerFunc(manyGotoB)
	flag := false
	h := a
L17:
	if !flag {
		flag = true
		h = b
		goto L17
	}
	return h
}

func nestedRepassA(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/nested-repass-a" {
		w.WriteHeader(http.StatusOK)
	}
}
func nestedRepassB(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/nested-repass-b" {
		w.WriteHeader(http.StatusOK)
	}
}
func nestedRepassC(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/nested-repass-c" {
		w.WriteHeader(http.StatusOK)
	}
}

func makeSuppressedInnerLoopHandler() http.Handler {
	h := http.HandlerFunc(nestedRepassA)
	x := h
	for i := 0; i < 2; i, h = i+1, http.HandlerFunc(nestedRepassB) {
		for j := 0; j < 2; j++ {
			if i == 1 && j == 1 {
				return x
			}
			x = h
		}
	}
	return http.HandlerFunc(nestedRepassC)
}
