//go:build !windows

package bootapi

import "context"

type Launcher interface {
	Ensure(context.Context) error
	OAuthClient() (string, string, error)
}
type LocalAPI struct{}

func (LocalAPI) Ensure(context.Context) error         { return nil }
func (LocalAPI) OAuthClient() (string, string, error) { return "", "", nil }
