package sync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// PutBlob encrypts an asset separately from ops. The returned reference is a
// content address over plaintext and is valid only inside this vault.
func (v Vault) PutBlob(ctx context.Context, data []byte) (string, error) {
	if err := v.validate(); err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("sync: empty blob")
	}
	digest := sha256.Sum256(data)
	ref := "sha256:" + hex.EncodeToString(digest[:])
	key := v.blobKey(ref)
	if existing, err := v.Store.Get(ctx, key); err == nil {
		if _, err := v.decryptBlob(existing, ref); err != nil {
			return "", err
		}
		return ref, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	aead, err := chacha20poly1305.NewX(v.Key[:])
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	wire, err := json.Marshal(envelope{Version: 1, Nonce: nonce, Ciphertext: aead.Seal(nil, nonce, data, []byte(v.prefix()+"/"+ref))})
	if err != nil {
		return "", err
	}
	if err := v.Store.Put(ctx, key, wire); err != nil {
		return "", err
	}
	return ref, nil
}

func (v Vault) GetBlob(ctx context.Context, ref string) ([]byte, error) {
	if err := v.validate(); err != nil {
		return nil, err
	}
	key := v.blobKey(ref)
	if key == "" {
		return nil, errors.New("sync: invalid blob reference")
	}
	wire, err := v.Store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return v.decryptBlob(wire, ref)
}

func (v Vault) blobKey(ref string) string {
	if !strings.HasPrefix(ref, "sha256:") || len(ref) != 71 {
		return ""
	}
	if _, err := hex.DecodeString(ref[7:]); err != nil {
		return ""
	}
	return v.prefix() + "/blobs/" + ref[7:] + ".bin"
}

func (v Vault) decryptBlob(wire []byte, ref string) ([]byte, error) {
	var env envelope
	if err := json.Unmarshal(wire, &env); err != nil || env.Version != 1 {
		return nil, errors.New("sync: invalid blob envelope")
	}
	aead, err := chacha20poly1305.NewX(v.Key[:])
	if err != nil {
		return nil, err
	}
	if len(env.Nonce) != aead.NonceSize() {
		return nil, errors.New("sync: invalid blob nonce")
	}
	plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, []byte(v.prefix()+"/"+ref))
	if err != nil {
		return nil, fmt.Errorf("sync: decrypt blob: %w", err)
	}
	digest := sha256.Sum256(plain)
	if "sha256:"+hex.EncodeToString(digest[:]) != ref {
		return nil, errors.New("sync: blob content hash mismatch")
	}
	return plain, nil
}
