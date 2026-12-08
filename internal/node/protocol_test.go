package node

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChallengeIsBoundToServerAndKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	nonce := []byte("0123456789abcdef0123456789abcdef")

	sig := SignChallenge(priv, nonce, "server-a")
	assert.True(t, VerifyChallenge(pub, nonce, "server-a", sig))
	assert.False(t, VerifyChallenge(pub, nonce, "server-b", sig), "a signature for one server can't log in as another")
	assert.False(t, VerifyChallenge(otherPub, nonce, "server-a", sig), "another key can't pass")
	assert.False(t, VerifyChallenge(pub, []byte("different nonce, replay attempt.."), "server-a", sig), "replaying an old signature fails")
	assert.False(t, VerifyChallenge(nil, nonce, "server-a", sig))
}
