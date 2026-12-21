package extract

import "testing"

func TestIsChiPkgPath(t *testing.T) {
	t.Parallel()
	want := map[string]bool{
		"github.com/go-chi/chi":                    true,
		"github.com/go-chi/chi/middleware":         true,
		"github.com/go-chi/chi/v5":                 true,
		"github.com/go-chi/chi/v5/middleware":      true,
		"github.com/go-chi/chi/v5/middleware/flow": true,
		"github.com/go-chi/cors":                   false,
		"github.com/gorilla/mux":                   false,
		"github.com/gin-gonic/gin":                 false,
		"github.com/go-chi/chihiro":                false,
		"":                                         false,
	}
	for path, ok := range want {
		if got := isChiPkgPath(path); got != ok {
			t.Errorf("isChiPkgPath(%q)=%v, want %v", path, got, ok)
		}
	}
}
