package usecase

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"

	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

// A refresh token is base64url(session id || random || tag). It stays opaque to
// clients and is still looked up by hash. The tag only proves that this server
// issued the token for that session, so every superseded token of a session can
// be recognised as reuse without storing them, and nobody can revoke a session
// just by knowing its id.
const (
	refreshSessionLen = 16
	refreshRandomLen  = 32
	refreshTagLen     = 16
	refreshBodyLen    = refreshSessionLen + refreshRandomLen
)

func deriveRefreshKey(secret string) []byte {
	return auth.DeriveKey("relay refresh token family\x00" + secret)
}

func newRefreshToken(key []byte, sessionID uuid.UUID) (string, error) {
	token := make([]byte, refreshBodyLen, refreshBodyLen+refreshTagLen)
	copy(token, sessionID[:])
	if _, err := rand.Read(token[refreshSessionLen:]); err != nil {
		return "", fmt.Errorf("generate refresh token: %w", err)
	}
	token = append(token, refreshTag(key, token)...)
	return base64.RawURLEncoding.EncodeToString(token), nil
}

// refreshTokenSession returns the session a genuine token was issued for. It
// says nothing about whether the token is still current.
func refreshTokenSession(key []byte, token string) (uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != refreshBodyLen+refreshTagLen {
		return uuid.Nil, false
	}
	if !hmac.Equal(raw[refreshBodyLen:], refreshTag(key, raw[:refreshBodyLen])) {
		return uuid.Nil, false
	}
	return uuid.UUID(raw[:refreshSessionLen]), true
}

func refreshTag(key, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return mac.Sum(nil)[:refreshTagLen]
}
