package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSkipDepPkgPath(t *testing.T) {
	require.True(t, skipDepPkgPath(""))
	require.True(t, skipDepPkgPath("net/http"))
	require.True(t, skipDepPkgPath("fmt"))
	require.True(t, skipDepPkgPath("encoding/json"))
	require.True(t, skipDepPkgPath("os"))
	require.True(t, skipDepPkgPath("strings"))
	require.True(t, skipDepPkgPath("net/url"))
	require.True(t, skipDepPkgPath("github.com/gin-gonic/gin"))
	require.True(t, skipDepPkgPath("github.com/gin-gonic/gin/binding"))
	require.True(t, skipDepPkgPath("github.com/gorilla/mux"))
	require.True(t, skipDepPkgPath("github.com/go-chi/chi"))
	require.True(t, skipDepPkgPath("github.com/go-chi/chi/v5"))
	require.True(t, skipDepPkgPath("github.com/go-chi/chi/v5/middleware"))
	require.True(t, skipDepPkgPath("github.com/julienschmidt/httprouter"))
	require.False(t, skipDepPkgPath("github.com/moov-io/base/http"))
	require.False(t, skipDepPkgPath("github.com/moov-io/base"))
}

func TestLoadDepPackageUnavailable(t *testing.T) {
	p := &Program{}
	dp := p.loadDepPackage("example.com/missing/pkg", nil)
	require.NotNil(t, dp)
	require.True(t, dp.failed)
	params, onPath := p.depCallParams(nil, staticCall{PkgPath: "example.com/missing/pkg", Name: "Foo"}, []byte{'R'})
	require.Nil(t, params)
	require.Nil(t, onPath)
}

func TestIsStdlibPkgPath(t *testing.T) {
	require.True(t, isStdlibPkgPath("fmt"))
	require.True(t, isStdlibPkgPath("net/http"))
	require.True(t, isStdlibPkgPath("encoding/json"))
	require.False(t, isStdlibPkgPath("github.com/moov-io/base"))
	require.False(t, isStdlibPkgPath("golang.org/x/net/http2"))
}

func TestBoundDepFilesSkipsMissing(t *testing.T) {
	require.Empty(t, boundDepFiles([]string{"/no/such/file.go"}))
	require.Empty(t, listDepGoFiles("/no/such/dir"))
	require.Equal(t, []string{"bar.go"}, filterDepGoFiles([]string{"foo_test.go", "foo.s", "bar.go"}))
}
