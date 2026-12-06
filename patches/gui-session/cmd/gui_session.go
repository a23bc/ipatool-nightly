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
// plaintext. stdin starts with the key, followed only in the pool by queue data.
func initGUIEncryptedSession(streamInput bool) error {
	if !filepath.IsAbs(guiStateDirectory) {
		return fmt.Errorf("encrypted GUI session requires an absolute --gui-state-dir")
	}
	var encoded []byte
	var err error
	if streamInput {
		// Exactly 43 key bytes, then JSON lines; never consume queue bytes.
		encoded = make([]byte, 43)
		_, err = io.ReadFull(os.Stdin, encoded)
	} else {
		encoded, err = io.ReadAll(io.LimitReader(os.Stdin, 129))
	}
	defer clear(encoded)
	if err != nil {
		return fmt.Errorf("cannot read GUI session key pipe")
	}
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
