package api

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidationFields(t *testing.T) {
	got := ValidationFields(map[string]map[string]string{
		"email":    {"required": "The email field is required.", "email": "Must be an email."},
		"password": {"required": "The password field is required."},
	})
	sort.Strings(got["email"])
	assert.Equal(t, []string{"Must be an email.", "The email field is required."}, got["email"])
	assert.Equal(t, []string{"The password field is required."}, got["password"])
}
