package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/majd/ipatool/v2/internal/guisession"
	"github.com/majd/ipatool/v2/pkg/keychain"
)

var guiEncryptedSessionV1 bool
var guiStateDirectory string

// This opt-in protocol never opens Keychain, migrates legacy files or writes
// plaintext. stdin is a dedicated one-shot key pipe, not an interactive prompt.
func initGUIEncryptedSession() error {
	if !filepath.IsAbs(guiStateDirectory) {
		return fmt.Errorf("encrypted GUI session requires an absolute --gui-state-dir")
	}
	encoded, err := io.ReadAll(io.LimitReader(os.Stdin, 129))
	if err != nil {
		return fmt.Errorf("cannot read GUI session key pipe")
	}
	defer clear(encoded)
	store, err := guisession.Open(guiStateDirectory, encoded)
	if err != nil {
		return err
	}
	jar, err := guisession.NewJar(store)
	if err != nil {
		return err
	}
	dependencies.CookieJar = jar
	dependencies.Keychain = keychain.New(keychain.Args{Keyring: store, Label: KeychainServiceName})
	return nil
}
