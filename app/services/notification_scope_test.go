package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChannelGetsOnlyItsAccountsEvents(t *testing.T) {
	a, b, member := "user-a", "user-b", "member-of-a"
	tenantCache.Store(a, a)
	tenantCache.Store(b, b)
	tenantCache.Store(member, a)
	assert.True(t, channelGets(&a, false, &a), "own event")
	assert.True(t, channelGets(&member, false, &a), "a team member gets the account's events")
	assert.False(t, channelGets(&a, false, &b), "another account's event")
	assert.False(t, channelGets(&member, false, &b), "nor does the member")
	assert.False(t, channelGets(&a, false, nil), "a system event on a personal channel")
	assert.True(t, channelGets(nil, false, &b), "legacy channel without owner gets everything")
}
