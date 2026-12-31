package governance

import (
	"context"
	"testing"
	"time"
)

func TestValidateTokenRequiresKeyExpiryAndAudience(t *testing.T) {
	key := []byte("required-claims-key")
	claims := func() map[string]any {
		return map[string]any{
			"sub": "u", "aud": "client",
			"iss": "https://token.actions.githubusercontent.com",
			"exp": float64(time.Now().Add(time.Hour).Unix()),
		}
	}
	check := func(name string, configured []byte, token string) {
		p := NewGitHubOIDCProvider(OIDCConfig{ClientID: "client", SigningKeySecret: configured})
		if _, err := p.ValidateToken(context.Background(), token); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
	check("no signing key", nil, createTestJWT(claims(), nil))
	for _, claim := range []string{"exp", "aud"} {
		c := claims()
		delete(c, claim)
		check("missing "+claim, key, createTestJWT(c, key))
	}
}
