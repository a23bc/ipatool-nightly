package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGUIEncryptedSessionRequiresKeyAndExplicitDirectory(t *testing.T) {
	originalStdin := os.Stdin
	originalDir, originalMode, originalDependencies := guiStateDirectory, guiEncryptedSessionV1, dependencies
	defer func() {
		os.Stdin = originalStdin
		guiStateDirectory = originalDir
		guiEncryptedSessionV1 = originalMode
		dependencies = originalDependencies
	}()
	for _, key := range [][]byte{nil, []byte("invalid"), bytes.Repeat([]byte("A"), 43)} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		w.Write(key)
		w.Close()
		os.Stdin = r
		guiStateDirectory = filepath.Join(t.TempDir(), "independent")
		err = initGUIEncryptedSession()
		r.Close()
		if len(key) == 43 && err != nil {
			t.Fatal(err)
		}
		if len(key) != 43 && err == nil {
			t.Fatal("invalid key accepted")
		}
	}
	guiStateDirectory = ""
	if err := initGUIEncryptedSession(); err == nil {
		t.Fatal("missing directory accepted")
	}
}
