package server

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHashToken(t *testing.T) {
	require.Equal(t, "c91cbbedf8c712e8e2b7517ddeca8fe4fde839ebd8339e0b2001363002b37712", HashToken("dev-token"))
}

func TestNewToken(t *testing.T) {
	a, err := NewToken()
	require.NoError(t, err)
	b, _ := NewToken()
	require.Len(t, a, 43)
	require.NotEqual(t, a, b)
}

func TestLookup(t *testing.T) {
	ts := newTokens(map[string]string{"alpha": HashToken("alpha-token")})
	client, ok := ts.lookup("alpha-token")
	require.True(t, ok)
	require.Equal(t, "alpha", client.Bot)
	_, ok = ts.lookup("other")
	require.False(t, ok)
}
