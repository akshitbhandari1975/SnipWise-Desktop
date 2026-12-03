// Command snipwise-update-manifest creates the offline release signing key and
// signs an installer manifest. The private key never belongs in an app bundle.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/snipwise/agent/internal/update"
)

var versionPattern = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 2 && args[0] == "keygen" {
		return keygen(args[1])
	}
	if len(args) == 4 && args[0] == "sign" {
		return sign(args[1], args[2], args[3])
	}
	if len(args) == 4 && args[0] == "verify" {
		return verify(args[1], args[2], args[3])
	}
	return errors.New("usage: snipwise-update-manifest keygen PRIVATE_KEY_FILE | sign VERSION INSTALLER PRIVATE_KEY_FILE | verify VERSION INSTALLER PUBLIC_KEY_BASE64")
}

func keygen(path string) error {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintln(file, base64.StdEncoding.EncodeToString(privateKey))
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	fmt.Println("SNIPWISE_UPDATE_PUBLIC_KEY=" + base64.StdEncoding.EncodeToString(publicKey))
	return nil
}

func sign(version, installerPath, keyPath string) error {
	if !versionPattern.MatchString(version) {
		return errors.New("update: version must be major.minor.patch")
	}
	keyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	privateKey, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(keyBytes)))
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return errors.New("update: invalid Ed25519 private key")
	}
	name := "SnipWise-Setup-" + version + "-x64.exe"
	if filepath.Base(installerPath) != name {
		return fmt.Errorf("update: installer must be named %s", name)
	}
	file, err := os.Open(installerPath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	manifest := update.Manifest{Version: version, Channel: "beta", InstallerName: name, SHA256: hex.EncodeToString(hash.Sum(nil)), Size: info.Size()}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	manifestBytes = append(manifestBytes, '\n')
	signature := ed25519.Sign(privateKey, manifestBytes)
	dir := filepath.Dir(installerPath)
	manifestPath := filepath.Join(dir, "snipwise-update.json")
	signaturePath := manifestPath + ".sig"
	if err := writeNew(manifestPath, manifestBytes); err != nil {
		return err
	}
	if err := writeNew(signaturePath, []byte(base64.StdEncoding.EncodeToString(signature)+"\n")); err != nil {
		_ = os.Remove(manifestPath)
		return err
	}
	fmt.Println("Signed update manifest:", manifestPath)
	return nil
}

func writeNew(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return closeErr
	}
	return nil
}

func verify(version, installerPath, publicKeyBase64 string) error {
	publicKey, err := base64.StdEncoding.DecodeString(publicKeyBase64)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("update: invalid public key")
	}
	manifestPath := filepath.Join(filepath.Dir(installerPath), "snipwise-update.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	signatureBytes, err := os.ReadFile(manifestPath + ".sig")
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signatureBytes)))
	if err != nil || !ed25519.Verify(publicKey, manifestBytes, signature) {
		return errors.New("update: manifest signature invalid")
	}
	var manifest update.Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return err
	}
	if manifest.Version != version || manifest.Channel != "beta" || manifest.InstallerName != filepath.Base(installerPath) {
		return errors.New("update: manifest identity mismatch")
	}
	file, err := os.Open(installerPath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if info.Size() != manifest.Size || hex.EncodeToString(hash.Sum(nil)) != manifest.SHA256 {
		return errors.New("update: installer checksum or size mismatch")
	}
	fmt.Println("Update signature and installer verified:", version)
	return nil
}
