package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestGUIPoolSessionKeyFramingLeavesQueueInputOpen(t *testing.T) {
	originalStdin, originalDir, originalDependencies := os.Stdin, guiStateDirectory, dependencies
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		r.Close()
		w.Close()
		os.Stdin = originalStdin
		guiStateDirectory = originalDir
		dependencies = originalDependencies
	}()
	queue := []byte("{\"ids\":[\"one\"],\"revision\":1}\n")
	if _, err := w.Write(append(bytes.Repeat([]byte("A"), 43), queue...)); err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	guiStateDirectory = filepath.Join(t.TempDir(), "framed")
	if err := initGUIEncryptedSession(true); err != nil {
		t.Fatal(err)
	}
	remaining := make([]byte, len(queue))
	if _, err := io.ReadFull(r, remaining); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(remaining, queue) {
		t.Fatal("session key reader consumed queue data")
	}
}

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
		err = initGUIEncryptedSession(false)
		r.Close()
		if len(key) == 43 && err != nil {
			t.Fatal(err)
		}
		if len(key) != 43 && err == nil {
			t.Fatal("invalid key accepted")
		}
	}
	guiStateDirectory = ""
	if err := initGUIEncryptedSession(false); err == nil {
		t.Fatal("missing directory accepted")
	}
}
