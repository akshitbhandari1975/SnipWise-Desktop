//go:build windows && !snipwise_release

// Package bootapi starts the bundled local control-plane process from the
// existing interactive agent startup path. It never creates a Windows service.
package bootapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Launcher interface {
	Ensure(context.Context) error
	OAuthClient() (string, string, error)
}
type LocalAPI struct{}

type config struct {
	DatabaseProtected           string `json:"databaseProtected"`
	GoogleClientID              string `json:"googleClientId"`
	GoogleClientSecret          string `json:"googleClientSecret"` // legacy profile format
	GoogleClientSecretProtected string `json:"googleClientSecretProtected"`
}

func configPath() (string, error) {
	base := os.Getenv("APPDATA")
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "SnipWise-Test", "launcher-config.json"), nil
}
func readConfig() (config, error) {
	var value config
	path, err := configPath()
	if err != nil {
		return value, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, err
	}
	return value, nil
}
func (LocalAPI) OAuthClient() (string, string, error) {
	value, err := readConfig()
	if err != nil {
		return "", "", err
	}
	if value.GoogleClientSecretProtected != "" {
		secret, err := decryptProfile(value.GoogleClientSecretProtected)
		return value.GoogleClientID, secret, err
	}
	return value.GoogleClientID, value.GoogleClientSecret, nil
}

func decryptProfile(encoded string) (string, error) {
	wire, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(wire) == 0 {
		return "", errors.New("invalid local API credential")
	}
	in := windows.DataBlob{Size: uint32(len(wire)), Data: &wire[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", fmt.Errorf("unlock local API credential: %w", err)
	}
	defer func() {
		if _, err := windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))); err != nil {
			slog.Warn("could not release local API credential buffer", slog.Any("err", err))
		}
	}()
	runtime.KeepAlive(wire)
	if out.Data == nil || out.Size == 0 {
		return "", errors.New("empty local API credential")
	}
	plain := unsafe.Slice(out.Data, int(out.Size))
	value := string(plain)
	for i := range plain {
		plain[i] = 0
	}
	return value, nil
}

func decryptDatabase(encoded string) (string, error) {
	value, err := decryptProfile(encoded)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(value, "postgres://") && !strings.HasPrefix(value, "postgresql://") {
		return "", errors.New("invalid local API connection string")
	}
	return value, nil
}

func apiReady(ctx context.Context) (bool, error) {
	client := http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/version", nil)
	if err != nil {
		return false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	var version struct {
		Version string `json:"version"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&version) != nil || version.Version != "0.2.2-test" {
		return false, errors.New("port 8080 is in use by another API")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/readyz", nil)
	if err != nil {
		return false, err
	}
	ready, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		// It is running; starting another copy would only fight for the port.
		return false, errors.New("local account API is running but not ready")
	}
	return true, nil
}

func (LocalAPI) Ensure(ctx context.Context) error {
	ready, err := apiReady(ctx)
	if err != nil || ready {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	apiPath := filepath.Join(filepath.Dir(executable), "SnipWise-API.exe")
	if _, err := os.Stat(apiPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	config, err := readConfig()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	databaseURL, err := decryptDatabase(config.DatabaseProtected)
	if err != nil {
		return err
	}
	logPath, err := configPath()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(filepath.Dir(logPath), "api.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(apiPath)
	cmd.Dir = filepath.Dir(apiPath)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "SNIPWISE_DATABASE_URL=") && !strings.HasPrefix(entry, "SNIPWISE_ADDR=") && !strings.HasPrefix(entry, "SNIPWISE_BETA_MAX_DEVICES=") && !strings.HasPrefix(entry, "SNIPWISE_GOOGLE_CLIENT_ID=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "SNIPWISE_DATABASE_URL="+databaseURL, "SNIPWISE_ADDR=127.0.0.1:8080", "SNIPWISE_BETA_MAX_DEVICES=2", "SNIPWISE_GOOGLE_CLIENT_ID="+config.GoogleClientID)
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("release local API process handle: %w", err)
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("local account API did not become ready")
		case <-ticker.C:
			ready, err := apiReady(ctx)
			if err != nil {
				return err
			}
			if ready {
				return nil
			}
		}
	}
}
