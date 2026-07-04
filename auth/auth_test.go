package auth_test

import (
	"context"
	"testing"

	"github.com/QTTQ/nano-masterai/auth"
)

func TestStaticAuthenticatorAuthenticatesKnownCredential(t *testing.T) {
	authenticator := auth.NewStaticAuthenticator(map[string]auth.Identity{
		"token-1": {PlayerID: "hero-1"},
	})

	identity, err := authenticator.Authenticate(context.Background(), "token-1")
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	if identity.PlayerID != "hero-1" {
		t.Fatalf("expected player hero-1, got %s", identity.PlayerID)
	}

	if _, err := authenticator.Authenticate(context.Background(), "missing"); err == nil {
		t.Fatalf("expected missing credential to fail authentication")
	}
}
