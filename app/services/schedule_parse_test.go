package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseScheduleRecurringKeepsWallClockAcrossDST(t *testing.T) {
	// Every Sunday 20:00 in New York: 20:00 local both before and after the
	// November DST change, so the UTC hour shifts from 00:00 to 01:00.
	first, rule, err := parseSchedule(ScheduleInput{Kind: "recurring", Timezone: "America/New_York", StartsAt: "2026-10-25T20:00", RRule: "FREQ=WEEKLY;BYDAY=SU"})
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), first)
	next := nextAfter(first, rule, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	require.NotNil(t, next)
	assert.Equal(t, time.Date(2026, 11, 2, 1, 0, 0, 0, time.UTC), *next, "Sun 1 Nov 20:00 EST (DST ended that morning) is 01:00 UTC")
}

func TestParseScheduleValidation(t *testing.T) {
	cases := map[string]ScheduleInput{
		"no timezone":   {Kind: "once", StartsAt: "2030-01-01T10:00"},
		"bad start":     {Kind: "once", Timezone: "UTC", StartsAt: "tomorrow"},
		"bad kind":      {Kind: "weekly", Timezone: "UTC", StartsAt: "2030-01-01T10:00"},
		"empty rule":    {Kind: "recurring", Timezone: "UTC", StartsAt: "2030-01-01T10:00"},
		"minutely":      {Kind: "recurring", Timezone: "UTC", StartsAt: "2030-01-01T10:00", RRule: "FREQ=MINUTELY"},
		"dtstart given": {Kind: "recurring", Timezone: "UTC", StartsAt: "2030-01-01T10:00", RRule: "DTSTART:20300101T000000Z;FREQ=DAILY"},
		"garbage":       {Kind: "recurring", Timezone: "UTC", StartsAt: "2030-01-01T10:00", RRule: "FREQ=SOMETIMES"},
	}
	for name, in := range cases {
		_, _, err := parseSchedule(in)
		assert.Error(t, err, name)
	}
	first, rule, err := parseSchedule(ScheduleInput{Kind: "once", Timezone: "Africa/Cairo", StartsAt: "2030-06-01T21:30"})
	require.NoError(t, err)
	assert.Nil(t, rule)
	assert.Equal(t, 18, first.Hour(), "21:30 in Cairo (UTC+3 in summer) is 18:30 UTC")
}
