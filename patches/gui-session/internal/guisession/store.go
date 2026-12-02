// Package guisession implements the opt-in GUI session protocol. The GUI wraps
// a random account key with OS protection; only ciphertext is written here.
package guisession

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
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

	"github.com/byteness/keyring"
)

const header = "IPATOOL-GUI-SESSION\x01"
const maxFileSize = 8 << 20

type Store struct {
	dir  string
	aead cipher.AEAD
}

func Open(dir string, encoded []byte) (*Store, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("encrypted session directory must be absolute")
	}
	if len(encoded) != 43 {
		return nil, errors.New("invalid GUI session key")
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(string(encoded))
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid GUI session key")
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("cannot initialize GUI session encryption")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid encrypted session directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	for _, name := range []string{"account", "cookies"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return nil, errors.New("legacy plaintext session files found in encrypted directory; refusing automatic migration")
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	store := &Store{dir: dir, aead: aead}
	// Validate before login can overwrite an account encrypted with a lost key.
	if _, err := store.Get("account"); err != nil && !errors.Is(err, keyring.ErrKeyNotFound) {
		return nil, err
	}
	return store, nil
}

func (s *Store) load(name string) ([]byte, error) {
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return nil, errors.New("invalid encrypted session file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := s.aead.NonceSize()
	if len(data) < len(header)+n+s.aead.Overhead() || !bytes.HasPrefix(data, []byte(header)) {
		return nil, errors.New("invalid encrypted session format; refusing plaintext fallback")
	}
	value, err := s.aead.Open(nil, data[len(header):len(header)+n], data[len(header)+n:], []byte(header+name))
	if err != nil {
		return nil, errors.New("encrypted session authentication failed; check the key or restore a backup")
	}
	return value, nil
}

func (s *Store) save(name string, value []byte) error {
	if len(value) > maxFileSize-128 {
		return errors.New("encrypted session exceeds size limit")
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	data := append([]byte(header), nonce...)
	data = s.aead.Seal(data, nonce, value, []byte(header+name))
	f, err := os.CreateTemp(s.dir, ".encrypted-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, name))
}

func recordName(key string) string {
	if key == "account" {
		return "account.enc"
	}
	sum := sha256.Sum256([]byte(key))
	return "key-" + hex.EncodeToString(sum[:]) + ".enc"
}

func (s *Store) Get(key string) (keyring.Item, error) {
	data, err := s.load(recordName(key))
	if errors.Is(err, os.ErrNotExist) {
		return keyring.Item{}, keyring.ErrKeyNotFound
	}
	if err != nil {
		return keyring.Item{}, err
	}
	defer clear(data)
	var item keyring.Item
	if err := json.Unmarshal(data, &item); err != nil {
		return item, errors.New("invalid encrypted credential record")
	}
	if item.Key != key {
		return keyring.Item{}, errors.New("encrypted credential identity mismatch")
	}
	return item, nil
}

func (s *Store) Set(item keyring.Item) error {
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	defer clear(data)
	return s.save(recordName(item.Key), data)
}

func (s *Store) Remove(key string) error {
	if err := os.Remove(filepath.Join(s.dir, recordName(key))); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return keyring.ErrKeyNotFound
		}
		return err
	}
	if key == "account" {
		if err := os.Remove(filepath.Join(s.dir, "cookies.enc")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cannot remove encrypted cookies: %w", err)
		}
	}
	return nil
}
