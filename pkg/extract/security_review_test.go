package extract

import (
	"go/types"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMethodForwardsWriteHeader_TenHelperOrder(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	ten := writeHeaderMethod(t, p, "tenForwarded")
	nine := writeHeaderMethod(t, p, "nineForwarded")

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	alone := p.methodForwardsWriteHeader(nil, ten)

	p.writeHeaderFwd = nil
	p.helperWriteThru = nil
	require.True(t, p.methodForwardsWriteHeader(nil, nine), "suffix chain starting at fwd2 must forward")
	after := p.methodForwardsWriteHeader(nil, ten)

	require.Equal(t, alone, after, "ten-helper forwarding must not depend on cache warm-up order")
	require.True(t, alone, "ten-helper chain analyzed alone must forward")
}

func TestExprIsEncoderToTracked_CyclicInitTerminates(t *testing.T) {
	p, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "authreview6")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	fn := writeHeaderMethod(t, p, "cycleEnc")
	done := make(chan bool, 1)
	go func() {
		done <- p.methodForwardsWriteHeader(nil, fn)
	}()
	select {
	case found := <-done:
		require.True(t, found, "json.NewEncoder on the embedded writer still forwards")
	case <-time.After(2 * time.Second):
		t.Fatal("cyclic encoder initializers did not terminate")
	}
}

func writeHeaderMethod(t *testing.T, p *Program, typeName string) *types.Func {
	t.Helper()
	for _, pkg := range p.userPackages() {
		if pkg.Types == nil {
			continue
		}
		obj := pkg.Types.Scope().Lookup(typeName)
		if obj == nil {
			continue
		}
		if fn := methodInSet(obj.Type(), "WriteHeader"); fn != nil {
			return fn
		}
		if fn := methodInSet(types.NewPointer(obj.Type()), "WriteHeader"); fn != nil {
			return fn
		}
	}
	t.Fatalf("WriteHeader method for %s not found", typeName)
	return nil
}
