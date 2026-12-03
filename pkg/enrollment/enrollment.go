// Package enrollment defines the device authorization message shared by the
// desktop agent and the Go control plane. No private key crosses the API.
package enrollment

import (
	"crypto/ed25519"
	"errors"

	"github.com/google/uuid"
)

const domain = "snipwise-device-enrollment-v1\x00"
const googleLinkDomain = "snipwise-google-account-link-v1\x00"

// GoogleLinkSigningBytes binds a recovery-key proof to Google's stable subject.
// An email address is never sufficient to link an existing SnipWise vault.
func GoogleLinkSigningBytes(subject string) ([]byte, error) {
	if len(subject) == 0 || len(subject) > 255 {
		return nil, errors.New("enrollment: invalid Google subject")
	}
	return []byte(googleLinkDomain + subject), nil
}

func VerifyGoogleLink(recoveryPublicKey ed25519.PublicKey, subject string, signature []byte) error {
	message, err := GoogleLinkSigningBytes(subject)
	if err != nil {
		return err
	}
	if len(recoveryPublicKey) != ed25519.PublicKeySize || len(signature) != ed25519.SignatureSize || !ed25519.Verify(recoveryPublicKey, message, signature) {
		return errors.New("enrollment: invalid Google account link proof")
	}
	return nil
}

func SigningBytes(userID, deviceID uuid.UUID, devicePublicKey ed25519.PublicKey) ([]byte, error) {
	if userID == uuid.Nil || deviceID == uuid.Nil || len(devicePublicKey) != ed25519.PublicKeySize {
		return nil, errors.New("enrollment: invalid user or device identity")
	}
	b := make([]byte, 0, len(domain)+16+16+ed25519.PublicKeySize)
	b = append(b, domain...)
	b = append(b, userID[:]...)
	b = append(b, deviceID[:]...)
	b = append(b, devicePublicKey...)
	return b, nil
}

func Verify(recoveryPublicKey ed25519.PublicKey, userID, deviceID uuid.UUID, devicePublicKey ed25519.PublicKey, signature []byte) error {
	message, err := SigningBytes(userID, deviceID, devicePublicKey)
	if err != nil {
		return err
	}
	if len(recoveryPublicKey) != ed25519.PublicKeySize || len(signature) != ed25519.SignatureSize || !ed25519.Verify(recoveryPublicKey, message, signature) {
		return errors.New("enrollment: invalid recovery-key signature")
	}
	return nil
}
