package journal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCapBodyMasksSecretCutByTheCap(t *testing.T) {
	body := `{"password":"hunter2hunter2","name":"x"}`
	got := CapBody([]byte(body), "application/json", len(`{"password":"hunter2`))
	assert.Equal(t, `{"password":"[redacted]"...[truncated]`, got)
}

func TestCapBodyKeepsOrdinaryFields(t *testing.T) {
	body := `{"name":"token list","url":"https://x.test","count":3}`
	assert.Equal(t, body, CapBody([]byte(body), "application/json", 1024))
}
