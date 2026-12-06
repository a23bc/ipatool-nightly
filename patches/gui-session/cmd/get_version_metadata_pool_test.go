package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/majd/ipatool/v2/pkg/log"
)

func poolEntered(t *testing.T, store *batchTestStore) string {
	t.Helper()
	select {
	case id := <-store.enteredIDs:
		return id
	case <-time.After(3 * time.Second):
		t.Fatal("next metadata request did not start")
		return ""
	}
}

func TestVersionMetadataPoolRefillsBeforeTheFirstEightFinishAndAcceptsMoreWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	releaseB, releaseC := make(chan struct{}), make(chan struct{})
	store := &batchTestStore{enteredIDs: make(chan string, 20), release: make(chan struct{}), releaseByID: map[string]<-chan struct{}{"b": releaseB, "c": releaseC}}
	updates := make(chan versionMetadataPoolUpdate, 2)
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	updates <- versionMetadataPoolUpdate{IDs: ids, Revision: 1}
	done := make(chan error, 1)
	go func() {
		done <- runVersionMetadataPool(ctx, store, appstore.Account{}, appstore.App{}, "", 8, updates, func(versionMetadataBatchItem) {}, func([]string, []string) {})
	}()
	t.Cleanup(func() { cancel(); <-done })
	for range 8 {
		if id := poolEntered(t, store); id == "i" {
			t.Fatal("ninth request exceeded the concurrency limit")
		}
	}
	close(releaseB)
	if id := poolEntered(t, store); id != "i" {
		t.Fatalf("refill = %s, want i", id)
	}
	if store.active.Load() != 8 {
		t.Fatalf("active = %d, want 8 while a remains blocked", store.active.Load())
	}
	updates <- versionMetadataPoolUpdate{IDs: append(append([]string{}, ids...), "j"), Revision: 2}
	close(releaseC)
	if id := poolEntered(t, store); id != "j" {
		t.Fatalf("dynamic refill = %s, want j", id)
	}
	if store.maxActive.Load() != 8 {
		t.Fatalf("max active = %d, want 8", store.maxActive.Load())
	}
}

func TestVersionMetadataPoolReplacesTheQueueAndKeepsOverlappingRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	releaseB := make(chan struct{})
	store := &batchTestStore{enteredIDs: make(chan string, 20), release: make(chan struct{}), releaseByID: map[string]<-chan struct{}{"b": releaseB}}
	updates := make(chan versionMetadataPoolUpdate, 2)
	updates <- versionMetadataPoolUpdate{IDs: []string{"a", "b", "offscreen"}, Revision: 1}
	emitted := make(chan versionMetadataBatchItem, 20)
	done := make(chan error, 1)
	go func() {
		done <- runVersionMetadataPool(ctx, store, appstore.Account{}, appstore.App{}, "", 2, updates, func(item versionMetadataBatchItem) { emitted <- item }, func([]string, []string) {})
	}()
	t.Cleanup(func() { cancel(); <-done })
	poolEntered(t, store)
	poolEntered(t, store)
	updates <- versionMetadataPoolUpdate{IDs: []string{"b", "new-first", "new-second"}, Revision: 2}
	if id := poolEntered(t, store); id != "new-first" {
		t.Fatalf("new viewport started %s", id)
	}
	close(releaseB)
	if id := poolEntered(t, store); id != "new-second" {
		t.Fatalf("refill started %s", id)
	}
	select {
	case item := <-emitted:
		if item.externalVersionID != "b" || item.err != nil {
			t.Fatalf("overlapping request was restarted or failed: %+v", item)
		}
	case <-ctx.Done():
		t.Fatal("overlapping request did not finish")
	}
	if store.maxActive.Load() > 2 {
		t.Fatal("replacement exceeded concurrency limit")
	}
}

func TestVersionMetadataPoolRefreshesOnceAndDrainsOnInputClose(t *testing.T) {
	store := &batchTestStore{}
	store.refreshFirst.Store(true)
	var output bytes.Buffer
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: &output})}
	t.Cleanup(func() { dependencies = previous })
	cmd := getVersionMetadataPoolCmd()
	cmd.SetArgs([]string{"-i", "42", "--concurrency", "2"})
	cmd.SetIn(strings.NewReader("{\"ids\":[\"one\",\"two\",\"three\"],\"revision\":1}\n"))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if store.accountCalls.Load() != 1 || store.loginCalls.Load() != 1 || store.loginWhileActive.Load() {
		t.Fatal("account read or shared refresh was not serialized")
	}
	decoder := json.NewDecoder(&output)
	seen := make(map[string]bool)
	for {
		var item batchTestEvent
		if err := decoder.Decode(&item); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if item.ExternalVersionID == "" {
			continue
		}
		if seen[item.ExternalVersionID] || item.ItemError != "" || item.DisplayVersion == "" {
			t.Fatalf("invalid final item: %+v", item)
		}
		seen[item.ExternalVersionID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("resolved %d items", len(seen))
	}
}

func TestVersionMetadataPoolRejectsInvalidQueueInput(t *testing.T) {
	for _, input := range []string{"not-json\n", `{"ids":["same","same"],"revision":1}`, `{"ids":[""],"revision":1}`, `{"ids":["one"],"revision":0}`} {
		t.Run(input, func(t *testing.T) {
			updates := make(chan versionMetadataPoolUpdate, 2)
			readVersionMetadataPoolUpdates(context.Background(), strings.NewReader(input), updates)
			if update := <-updates; update.err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
}
