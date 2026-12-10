package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChannelGetsOnlyItsAccountsEvents(t *testing.T) {
	a, b := "user-a", "user-b"
	assert.True(t, channelGets(&a, false, &a), "own event")
	assert.False(t, channelGets(&a, false, &b), "another account's event")
	assert.False(t, channelGets(&a, false, nil), "a system event on a personal channel")
	assert.True(t, channelGets(nil, false, &b), "legacy channel without owner gets everything")
}
