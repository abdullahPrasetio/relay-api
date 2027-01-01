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
