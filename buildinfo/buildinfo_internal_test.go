package buildinfo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // Sets the clientVersion ldflag variable, which only this test reads.
func TestClientVersion(t *testing.T) {
	require.Equal(t, Version(), ClientVersion(), "falls back to Version when the ldflag is unset")

	t.Cleanup(func() { clientVersion = "" })
	clientVersion = "v1.2.3+abcdef0"
	require.Equal(t, "v1.2.3+abcdef0", ClientVersion())
	require.NotEqual(t, ClientVersion(), Version(), "Version keeps the build's own tag")
}
