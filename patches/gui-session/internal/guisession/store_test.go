package guisession

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/byteness/keyring"
)

func openTest(t *testing.T) (*Store, []byte) {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	encoded := []byte(base64.RawURLEncoding.EncodeToString(key))
	store, err := Open(t.TempDir(), encoded)
	if err != nil {
		t.Fatal(err)
	}
	return store, encoded
}

func TestEncryptedCredentials(t *testing.T) {
	s, key := openTest(t)
	item := keyring.Item{Key: "account", Data: []byte(`{"password":"FAKE-TEST-PASSWORD","passwordToken":"FAKE-TEST-TOKEN"}`)}
	if _, err := s.Get(item.Key); !errors.Is(err, keyring.ErrKeyNotFound) {
		t.Fatalf("missing record: %v", err)
	}
	if err := s.Set(item); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(filepath.Join(s.dir, "account.enc"))
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.dir, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get(item.Key)
	if err != nil || !bytes.Equal(got.Data, item.Data) {
		t.Fatalf("roundtrip: %v", err)
	}
	if err := s.Set(item); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(filepath.Join(s.dir, "account.enc"))
	if bytes.Equal(first, second) {
		t.Fatal("nonce reused")
	}
	entries, _ := os.ReadDir(s.dir)
	if len(entries) != 1 {
		t.Fatal("unexpected temporary or plaintext files")
	}
	for _, entry := range entries {
		data, _ := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if bytes.Contains(data, []byte("FAKE-TEST")) || bytes.Contains(data, key) {
			t.Fatal("secret persisted in plaintext")
		}
		info, _ := entry.Info()
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("unsafe file permissions")
		}
	}
}

func TestEncryptedTamperingAndWrongKeysFailClosed(t *testing.T) {
	s, _ := openTest(t)
	if err := s.Set(keyring.Item{Key: "account", Data: []byte("fake-secret")}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, "account.enc")
	original, _ := os.ReadFile(file)
	wrong, _ := openTest(t)
	wrong.dir = s.dir
	if _, err := wrong.Get("account"); err == nil {
		t.Fatal("wrong account key accepted")
	}
	damaged := bytes.Clone(original)
	damaged[len(damaged)-1] ^= 1
	for _, data := range [][]byte{damaged, original[:10], []byte(`{"password":"plaintext"}`)} {
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get("account"); err == nil {
			t.Fatal("unauthenticated record accepted")
		}
		after, _ := os.ReadFile(file)
		if !bytes.Equal(data, after) {
			t.Fatal("corruption was overwritten")
		}
	}
	os.WriteFile(filepath.Join(s.dir, "cookies.enc"), original, 0600)
	if _, err := NewJar(s); err == nil {
		t.Fatal("credentials accepted as cookie ciphertext")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(s.dir, "cookies.enc"), file); err == nil {
		if _, err := s.Get("account"); err == nil {
			t.Fatal("symlink followed")
		}
	}
}

func TestEncryptedOpenRefusesOverwrite(t *testing.T) {
	s, key := openTest(t)
	if err := s.Set(keyring.Item{Key: "account", Data: []byte("FAKE-SECRET")}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dir, "account.enc")
	original, _ := os.ReadFile(file)
	_, wrongKey := openTest(t)
	if _, err := Open(s.dir, wrongKey); err == nil {
		t.Fatal("Open accepted an account encrypted with a different key")
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(original, after) {
		t.Fatal("opening with the wrong key changed the record")
	}
	for _, name := range []string{"account", "cookies"} {
		legacy := filepath.Join(s.dir, name)
		if err := os.WriteFile(legacy, []byte("FAKE-LEGACY"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(s.dir, key); err == nil {
			t.Fatalf("Open accepted legacy plaintext %s", name)
		}
		if data, _ := os.ReadFile(legacy); string(data) != "FAKE-LEGACY" {
			t.Fatal("Open changed the legacy record")
		}
		os.Remove(legacy)
	}
}

func TestEncryptedCookieScopeAndRevocation(t *testing.T) {
	s, key := openTest(t)
	jar, err := NewJar(s)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse("https://store.example.com/login")
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	jar.SetCookies(origin, []*http.Cookie{
		{Name: "host", Value: "FAKE-HOST-TOKEN", Path: "/", Expires: expires, Secure: true, HttpOnly: true},
		{Name: "domain", Value: "FAKE-DOMAIN-TOKEN", Domain: "example.com", Path: "/private", Expires: expires, Secure: true},
		{Name: "temporary", Value: "FAKE-SESSION-TOKEN", Path: "/"},
	})
	if err := jar.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, "cookies.enc"))
	if bytes.Contains(data, []byte("FAKE-")) {
		t.Fatal("plaintext cookie")
	}
	reopened, _ := Open(s.dir, key)
	loaded, err := NewJar(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if cookies := loaded.Cookies(origin); len(cookies) != 1 || cookies[0].Name != "host" {
		t.Fatalf("host roundtrip: %v", cookies)
	}
	for _, address := range []string{"https://sub.store.example.com/", "https://other.example.com/", "http://store.example.com/"} {
		u, _ := url.Parse(address)
		if len(loaded.Cookies(u)) != 0 {
			t.Fatalf("host-only/secure cookie leaked to %s", address)
		}
	}
	domainURL, _ := url.Parse("https://other.example.com/private/test")
	if cookies := loaded.Cookies(domainURL); len(cookies) != 1 || cookies[0].Name != "domain" {
		t.Fatalf("domain/path scope: %v", cookies)
	}
	all := loaded.AllCookies()
	if len(all) != 2 {
		t.Fatal("session-only cookie persisted")
	}
	for _, c := range all {
		if c.Name == "host" && (!c.HttpOnly || !c.Expires.Equal(expires)) {
			t.Fatal("cookie attributes lost")
		}
	}
	loaded.SetCookies(origin, []*http.Cookie{{Name: "host", Path: "/", MaxAge: -1}})
	if err := loaded.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := NewJar(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Cookies(origin)) != 0 {
		t.Fatal("deleted cookie restored")
	}
	if err := s.Set(keyring.Item{Key: "account", Data: []byte("fake-password")}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(keyring.Item{Key: "../../kbsync", Data: []byte("fake-cache")}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("account"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"account.enc", "cookies.enc"} {
		if _, err := os.Stat(filepath.Join(s.dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("revoked session retained")
		}
	}
	if err := s.Remove("../../kbsync"); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedInvalidKeyAndSaveFailure(t *testing.T) {
	for _, key := range [][]byte{nil, []byte("bad"), bytes.Repeat([]byte("!"), 43), bytes.Repeat([]byte("A"), 129)} {
		if _, err := Open(t.TempDir(), key); err == nil {
			t.Fatal("invalid key accepted")
		}
	}
	if _, err := Open("relative", bytes.Repeat([]byte("A"), 43)); err == nil {
		t.Fatal("relative state directory accepted")
	}
	s, _ := openTest(t)
	if err := os.Remove(s.dir); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(keyring.Item{Key: "account", Data: []byte("fake")}); err == nil {
		t.Fatal("save failure hidden")
	}
}
