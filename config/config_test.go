package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// load reads the configuration from an empty directory so a developer's .env
// or config.yaml cannot influence the result.
func load(t *testing.T) (*Config, error) {
	t.Helper()
	t.Chdir(t.TempDir())
	return Load()
}

func TestHTTPBodiesAreNotLoggedByDefault(t *testing.T) {
	cfg, err := load(t)
	require.NoError(t, err)
	assert.False(t, cfg.Log.HTTPBodies)
}

func TestRateLimitsRejectNonPositiveValues(t *testing.T) {
	t.Setenv("RATE_LIMIT_AUTH_PER_MINUTE", "0")
	_, err := load(t)
	assert.ErrorContains(t, err, "RATE_LIMIT_AUTH_PER_MINUTE")
}

func TestRegistrationModeDefaultsToInvite(t *testing.T) {
	cfg, err := load(t)
	require.NoError(t, err)
	assert.Equal(t, RegistrationInvite, cfg.App.RegistrationMode)

	t.Setenv("REGISTRATION_MODE", "opne")
	_, err = load(t)
	assert.ErrorContains(t, err, "REGISTRATION_MODE")
}

func TestRefreshGraceDefaultAndOverride(t *testing.T) {
	t.Setenv("JWT_REFRESH_GRACE", "") // an empty value falls back to the default
	cfg, err := load(t)
	require.NoError(t, err)
	assert.Equal(t, "10m", cfg.JWT.RefreshGrace)

	t.Setenv("JWT_REFRESH_GRACE", "45s")
	cfg, err = load(t)
	require.NoError(t, err)
	assert.Equal(t, "45s", cfg.JWT.RefreshGrace)
}
