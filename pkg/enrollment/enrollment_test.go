package enrollment

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/google/uuid"
)

func TestRecoveryKeyAuthorizesOnlyExactDevice(t *testing.T) {
	recoveryPub, recoveryPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	devicePub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	userID, deviceID := uuid.New(), uuid.New()
	message, err := SigningBytes(userID, deviceID, devicePub)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(recoveryPriv, message)
	if err := Verify(recoveryPub, userID, deviceID, devicePub, sig); err != nil {
		t.Fatal(err)
	}
	if Verify(recoveryPub, userID, uuid.New(), devicePub, sig) == nil || Verify(recoveryPub, uuid.New(), deviceID, devicePub, sig) == nil {
		t.Fatal("signature was valid for a different identity")
	}
}

func TestGoogleAccountLinkRequiresRecoverySignatureForExactSubject(t *testing.T) {
	recoveryPub, recoveryPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	message, err := GoogleLinkSigningBytes("google-subject-a")
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(recoveryPriv, message)
	if err := VerifyGoogleLink(recoveryPub, "google-subject-a", sig); err != nil {
		t.Fatal(err)
	}
	if VerifyGoogleLink(recoveryPub, "google-subject-b", sig) == nil {
		t.Fatal("recovery proof linked a different Google account")
	}
	deviceMessage, err := SigningBytes(uuid.New(), uuid.New(), recoveryPub)
	if err != nil {
		t.Fatal(err)
	}
	if VerifyGoogleLink(recoveryPub, "google-subject-a", ed25519.Sign(recoveryPriv, deviceMessage)) == nil {
		t.Fatal("device enrollment signature was accepted as a Google account link")
	}
}
