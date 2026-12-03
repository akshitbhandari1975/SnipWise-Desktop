package identity

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/api/idtoken"
)

// GoogleIdentity is the verified identity assertion used by the control plane.
// Subject is the stable key; email is only a display and contact address.
type GoogleIdentity struct {
	Subject string
	Email   string
}

type GoogleVerifier interface {
	Verify(context.Context, string) (GoogleIdentity, error)
}

type GoogleTokenVerifier struct{ ClientID string }

func (v GoogleTokenVerifier) Verify(ctx context.Context, raw string) (GoogleIdentity, error) {
	if v.ClientID == "" || raw == "" || len(raw) > 8192 {
		return GoogleIdentity{}, errors.New("invalid Google sign-in token")
	}
	payload, err := idtoken.Validate(ctx, raw, v.ClientID)
	if err != nil {
		return GoogleIdentity{}, errors.New("invalid Google sign-in token")
	}
	if payload.Issuer != "https://accounts.google.com" && payload.Issuer != "accounts.google.com" {
		return GoogleIdentity{}, errors.New("invalid Google token issuer")
	}
	email, ok := payload.Claims["email"].(string)
	if !ok || payload.Claims["email_verified"] != true {
		return GoogleIdentity{}, errors.New("google email is not verified")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if payload.Subject == "" || len(payload.Subject) > 255 || email == "" {
		return GoogleIdentity{}, errors.New("google identity is incomplete")
	}
	return GoogleIdentity{Subject: payload.Subject, Email: email}, nil
}
