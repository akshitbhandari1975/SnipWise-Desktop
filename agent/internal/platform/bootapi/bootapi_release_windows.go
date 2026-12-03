//go:build windows && snipwise_release

package bootapi

import (
	"context"
	"errors"
)

// The public binary has no code path that reads a local test API credential
// or starts a database-connected child process.
type LocalAPI struct{}

func (LocalAPI) Ensure(context.Context) error {
	return errors.New("local test API is unavailable in release builds")
}
func (LocalAPI) OAuthClient() (string, string, error) {
	return "", "", errors.New("local test OAuth is unavailable in release builds")
}
