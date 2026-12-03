// Package secrets isolates OS credential storage from agent domain code.
package secrets

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const service = "SnipWise Test"

var ErrNotFound = errors.New("secret not found")

type Store interface {
	Get(name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

type Keyring struct{}

func (Keyring) Get(name string) (string, error) {
	value, err := keyring.Get(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return value, err
}
func (Keyring) Set(name, value string) error { return keyring.Set(service, name, value) }
func (Keyring) Delete(name string) error {
	err := keyring.Delete(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
