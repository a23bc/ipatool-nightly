package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/majd/ipatool/v2/pkg/log"
)

type batchTestStore struct {
	appstore.AppStore
	active           atomic.Int32
	maxActive        atomic.Int32
	calls            atomic.Int32
	loginCalls       atomic.Int32
	accountCalls     atomic.Int32
	refreshFirst     atomic.Bool
	loginWhileActive atomic.Bool
	entered          chan struct{}
	enteredIDs       chan string
	release          <-chan struct{}
	releaseByID      map[string]<-chan struct{}
	errorsByID       map[string]error
	loginError       error
}

func (s *batchTestStore) AccountInfo() (appstore.AccountInfoOutput, error) {
	s.accountCalls.Add(1)
	return appstore.AccountInfoOutput{Account: appstore.Account{Email: "user@example.com", Password: "secret"}}, nil
}

func (s *batchTestStore) Login(input appstore.LoginInput) (appstore.LoginOutput, error) {
	s.loginCalls.Add(1)
	if s.active.Load() != 0 {
		s.loginWhileActive.Store(true)
	}
	if s.loginError != nil {
		return appstore.LoginOutput{}, s.loginError
	}
	return appstore.LoginOutput{Account: appstore.Account{Email: input.Email, Password: input.Password, PasswordToken: "refreshed"}}, nil
}

func (s *batchTestStore) GetVersionMetadata(input appstore.GetVersionMetadataInput) (appstore.GetVersionMetadataOutput, error) {
	current := s.active.Add(1)
	defer s.active.Add(-1)
	for old := s.maxActive.Load(); current > old; old = s.maxActive.Load() {
		if s.maxActive.CompareAndSwap(old, current) {
			break
		}
	}
	s.calls.Add(1)
	if s.entered != nil {
		s.entered <- struct{}{}
	}
	if s.enteredIDs != nil {
		s.enteredIDs <- input.VersionID
	}
	release := s.release
	if specific := s.releaseByID[input.VersionID]; specific != nil {
		release = specific
	}
	if release != nil {
		select {
		case <-release:
		case <-input.Context.Done():
			return appstore.GetVersionMetadataOutput{}, input.Context.Err()
		}
	} else {
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.errorsByID[input.VersionID]; err != nil {
		return appstore.GetVersionMetadataOutput{}, err
	}
	if input.Account.PasswordToken != "refreshed" && s.refreshFirst.Load() {
		return appstore.GetVersionMetadataOutput{}, appstore.ErrPasswordTokenExpired
	}
	return appstore.GetVersionMetadataOutput{DisplayVersion: "version-" + input.VersionID}, nil
}

func TestFetchVersionMetadataBatchUsesRequestedConcurrencyAndPreservesOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	release := make(chan struct{})
	store := &batchTestStore{entered: make(chan struct{}, 16), release: release}
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}
	done := make(chan []versionMetadataBatchItem, 1)
	go func() {
		done <- fetchVersionMetadataBatch(ctx, store, appstore.Account{}, appstore.App{}, "", ids, 8, nil)
	}()
	for range 8 {
		select {
		case <-store.entered:
		case <-ctx.Done():
			t.Fatal("eight requests never became active together")
		}
	}
	if got := store.maxActive.Load(); got != 8 {
		t.Fatalf("max concurrent requests = %d, want 8", got)
	}
	close(release)
	results := <-done
	for i, result := range results {
		if result.externalVersionID != ids[i] || result.metadata.DisplayVersion != "version-"+ids[i] || result.err != nil {
			t.Fatalf("result[%d] = %#v", i, result)
		}
	}
}

func TestVersionMetadataBatchRefreshesExpiredTokenOnce(t *testing.T) {
	store := &batchTestStore{}
	store.refreshFirst.Store(true)
	var output bytes.Buffer
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: &output})}
	t.Cleanup(func() { dependencies = previous })

	cmd := getVersionMetadataBatchCmd()
	cmd.SetArgs([]string{"-i", "42", "--external-version-id", "one", "--external-version-id", "two", "--external-version-id", "three", "--concurrency", "3"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := store.accountCalls.Load(); got != 1 {
		t.Fatalf("account reads = %d, want 1", got)
	}
	if got := store.loginCalls.Load(); got != 1 {
		t.Fatalf("login refreshes = %d, want 1", got)
	}
	if store.loginWhileActive.Load() {
		t.Fatal("login refreshed while metadata requests were still active")
	}
	if got := store.calls.Load(); got != 6 {
		t.Fatalf("metadata calls = %d, want 6 (three initial plus three retries)", got)
	}
	if got := store.maxActive.Load(); got != 3 {
		t.Fatalf("max concurrent requests = %d, want 3", got)
	}
	decoder := json.NewDecoder(&output)
	for range 3 {
		var item batchTestEvent
		if err := decoder.Decode(&item); err != nil {
			t.Fatal(err)
		}
		if item.ItemError != "" || item.DisplayVersion == "" {
			t.Fatalf("provisional token error reached the stream: %+v", item)
		}
	}
	var extra batchTestEvent
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("extra event after refresh: %+v, %v", extra, err)
	}
}

type batchTestEvent struct {
	ExternalVersionID string `json:"externalVersionID"`
	DisplayVersion    string `json:"displayVersion"`
	ItemError         string `json:"itemError"`
}

type batchTestWriter struct {
	events chan batchTestEvent
}

func (w batchTestWriter) Write(data []byte) (int, error) {
	var event batchTestEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return 0, err
	}
	w.events <- event
	return len(data), nil
}

func TestVersionMetadataBatchStreamsFastItemBeforeSlowItemFinishes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	releaseSlow := make(chan struct{})
	store := &batchTestStore{releaseByID: map[string]<-chan struct{}{"slow": releaseSlow}}
	writer := batchTestWriter{events: make(chan batchTestEvent, 2)}
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: writer})}
	cmd := getVersionMetadataBatchCmd()
	cmd.SetArgs([]string{"-i", "42", "--external-version-id", "slow", "--external-version-id", "fast", "--concurrency", "2"})
	done := make(chan struct{})
	var runError error
	go func() { runError = cmd.ExecuteContext(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; dependencies = previous })

	select {
	case event := <-writer.events:
		if event.ExternalVersionID != "fast" || event.DisplayVersion != "version-fast" {
			t.Fatalf("first streamed event = %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("fast item was held until the slow item completed")
	}
	select {
	case <-done:
		t.Fatal("batch exited while the slow item was still blocked")
	default:
	}
	close(releaseSlow)
	select {
	case <-done:
		if runError != nil {
			t.Fatal(runError)
		}
	case <-ctx.Done():
		t.Fatal("batch did not finish after releasing the slow item")
	}
	if event := <-writer.events; event.ExternalVersionID != "slow" {
		t.Fatalf("second streamed event = %+v", event)
	}
}

func TestVersionMetadataBatchEmitsFinalErrorOnceWhenRefreshFails(t *testing.T) {
	store := &batchTestStore{loginError: errors.New("refresh denied")}
	store.refreshFirst.Store(true)
	var output bytes.Buffer
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: &output})}
	t.Cleanup(func() { dependencies = previous })
	cmd := getVersionMetadataBatchCmd()
	cmd.SetArgs([]string{"-i", "42", "--external-version-id", "one", "--external-version-id", "two"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	seen := make(map[string]bool)
	for range 2 {
		var item batchTestEvent
		if err := decoder.Decode(&item); err != nil {
			t.Fatal(err)
		}
		if seen[item.ExternalVersionID] || item.ItemError != "refresh expired password token: refresh denied" {
			t.Fatalf("final error event = %+v", item)
		}
		seen[item.ExternalVersionID] = true
	}
	var extra batchTestEvent
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("unexpected provisional event: %+v, %v", extra, err)
	}
}

func TestVersionMetadataBatchPreservesSuccessAlongsideItemError(t *testing.T) {
	store := &batchTestStore{errorsByID: map[string]error{"bad": errors.New("version unavailable")}}
	var output bytes.Buffer
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: &output})}
	t.Cleanup(func() { dependencies = previous })
	cmd := getVersionMetadataBatchCmd()
	cmd.SetArgs([]string{"-i", "42", "--external-version-id", "good", "--external-version-id", "bad"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	var item struct {
		ExternalVersionID string `json:"externalVersionID"`
		DisplayVersion    string `json:"displayVersion"`
		ItemError         string `json:"itemError"`
	}
	seen := make(map[string]string)
	for range 2 {
		if err := decoder.Decode(&item); err != nil {
			t.Fatal(err)
		}
		if item.ExternalVersionID == "good" && (item.DisplayVersion != "version-good" || item.ItemError != "") {
			t.Fatalf("successful result = %+v", item)
		}
		seen[item.ExternalVersionID] = item.ItemError
		item.ExternalVersionID, item.DisplayVersion, item.ItemError = "", "", ""
	}
	if len(seen) != 2 || seen["bad"] != "version unavailable" {
		t.Fatalf("results = %+v", seen)
	}
}

func TestFetchVersionMetadataBatchHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &batchTestStore{entered: make(chan struct{}, 8), release: make(chan struct{})}
	done := make(chan []versionMetadataBatchItem, 1)
	go func() {
		done <- fetchVersionMetadataBatch(ctx, store, appstore.Account{}, appstore.App{}, "", []string{"a", "b", "c", "d"}, 2, nil)
	}()
	defer cancel()
	for range 2 {
		select {
		case <-store.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("metadata workers did not start")
		}
	}
	cancel()
	select {
	case results := <-done:
		for i, result := range results {
			if !errors.Is(result.err, context.Canceled) {
				t.Fatalf("result[%d].err = %v", i, result.err)
			}
		}
		if got := store.calls.Load(); got != 2 {
			t.Fatalf("metadata calls = %d, want 2", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("metadata workers did not stop")
	}
}

func TestVersionMetadataBatchRejectsDuplicateIDsBeforeReadingAccount(t *testing.T) {
	store := &batchTestStore{}
	previous := dependencies
	dependencies = Dependencies{AppStore: store, Logger: log.NewLogger(log.Args{Writer: io.Discard})}
	t.Cleanup(func() { dependencies = previous })

	cmd := getVersionMetadataBatchCmd()
	cmd.SetArgs([]string{"-i", "42", "--external-version-id", "same", "--external-version-id", "same"})
	err := cmd.Execute()
	if err == nil || err.Error() != "duplicate external version identifier \"same\"" {
		t.Fatalf("error = %v, want duplicate identifier error", err)
	}
	if got := store.accountCalls.Load(); got != 0 {
		t.Fatalf("account reads = %d, want 0", got)
	}
}
