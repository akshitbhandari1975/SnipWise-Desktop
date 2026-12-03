package sync

import (
	"context"
	"errors"
)

// ErrNotFound is returned when an object does not exist.
var ErrNotFound = errors.New("sync: object not found")

// ObjectStore transports opaque encrypted objects directly between a device
// and its chosen storage provider. It never receives plaintext or keys.
type ObjectStore interface {
	Get(context.Context, string) ([]byte, error)
	Put(context.Context, string, []byte) error
}
