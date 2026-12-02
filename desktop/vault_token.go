package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Where the vault's bearer token lives.
//
// Chosen: a file of its own, mode 0600, in the app's config directory (made
// 0700), beside but apart from desktop.json, replaced atomically (temp file in
// the same directory, then rename). It is plaintext at rest, protected by file
// permissions only: another process of the same user can read it, as it could
// read ~/.ssh keys or the Claude credentials file.
//
// Not chosen: the macOS Keychain through `security add-generic-password -w
// <token>`, which puts the token in the process argument list (visible to
// other local users through ps) while it runs; the only argv-free route is
// `security -i` with the command on stdin, whose quoting rules for a
// password with arbitrary characters could not be verified here, and Keychain
// ACL prompts differ per signing identity. Security.framework through purego
// would work without cgo but is a lot of unsafe plumbing for one secret. The
// tokenStore seam keeps a Keychain backend a drop-in later.
type tokenStore interface {
	// Get returns "" and no error when nothing is saved.
	Get() (string, error)
	Set(token string) error
	Delete() error
}

type fileTokenStore struct{ path string }

func (s *fileTokenStore) Get() (string, error) {
	b, err := os.ReadFile(s.path) // #nosec G304 -- the app's own token file
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (s *fileTokenStore) Set(token string) (err error) {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // the dir may predate this
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vault-token-*") // 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err = tmp.WriteString(token + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func (s *fileTokenStore) Delete() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
