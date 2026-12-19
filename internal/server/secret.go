package server

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// secretBytes is the size of the key that TokenFor uses.
const secretBytes = 32

// secretName is the file name of the key in the directory of Secret.
const secretName = "secret"

const (
	secretDirMode = 0o700
	// secretOthers are the mode bits that let other users at the key.
	secretOthers = 0o077
)

// SecretDir returns the directory of the key, or "" when the user has none.
func SecretDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}

	return filepath.Join(dir, "sherry")
}

// Secret returns the random key in dir that only the user can read. It
// makes the key on first use, and again when the stored key has a wrong size
// or other users could read it.
func Secret(dir string) ([]byte, error) {
	if dir == "" {
		return nil, fmt.Errorf("secret: %w", os.ErrNotExist)
	}

	if err := os.MkdirAll(dir, secretDirMode); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}

	path := filepath.Join(dir, secretName)

	_, err := os.Lstat(path)
	if err == nil {
		if key, ok := readSecret(path); ok {
			return key, nil
		}

		err = os.Remove(path)
	}

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("secret: %w", err)
	}

	return makeSecret(dir, path)
}

func readSecret(path string) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&secretOthers != 0 {
		return nil, false
	}

	key, err := os.ReadFile(path) //nolint:gosec // The path is the key of the user.

	return key, err == nil && len(key) == secretBytes
}

// makeSecret writes a new key. The link publishes the complete file or
// fails, so two sherry processes that start together share one key.
func makeSecret(dir, path string) ([]byte, error) {
	key := make([]byte, secretBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}

	file, err := os.CreateTemp(dir, secretName+"-*")
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}

	defer func() { _ = os.Remove(file.Name()) }()

	_, writeErr := file.Write(key)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}

	if err := os.Link(file.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("secret: %w", err)
	}

	stored, ok := readSecret(path)
	if !ok {
		return nil, fmt.Errorf("secret: %s: %w", path, os.ErrInvalid)
	}

	return stored, nil
}
