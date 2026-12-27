package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMergeSecurity_PublicOrProtected(t *testing.T) {
	protected := []SecurityRequirement{{"bearerAuth": {}}}
	empty := []SecurityRequirement(nil)

	got := mergeSecurity(empty, protected)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(protected, empty)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	already := []SecurityRequirement{{}, {"bearerAuth": {}}}
	got = mergeSecurity(empty, already)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(already, empty)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(nil, nil)
	require.Nil(t, got)

	got = mergeSecurity(empty, empty)
	require.Nil(t, got)

	got = mergeSecurity(protected, protected)
	require.Equal(t, protected, got)
}
