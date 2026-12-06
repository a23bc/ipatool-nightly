package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/spf13/cobra"
)

type versionMetadataPoolUpdate struct {
	IDs      []string `json:"ids"`
	Revision int64    `json:"revision"`
	err      error
}

// One account lease and one process serve a replaceable viewport queue.
func getVersionMetadataPoolCmd() *cobra.Command {
	var appID int64
	var bundleID, platformValue string
	var concurrency int
	cmd := &cobra.Command{
		Use:   "get-version-metadata-pool",
		Short: "Continuously resolves a JSON-line queue of version metadata from stdin",
		RunE: func(cmd *cobra.Command, args []string) error {
			if appID == 0 && bundleID == "" {
				return errors.New("either the app ID or the bundle identifier must be specified")
			}
			if concurrency < 1 || concurrency > maxVersionMetadataBatchConcurrency {
				return errors.New("concurrency must be between 1 and 8")
			}
			platform, err := appstore.ParsePlatform(platformValue)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			info, err := dependencies.AppStore.AccountInfo()
			if err != nil {
				return err
			}
			app := appstore.App{ID: appID}
			if bundleID != "" {
				lookup, err := dependencies.AppStore.Lookup(appstore.LookupInput{Account: info.Account, BundleID: bundleID, Platform: platform})
				if err != nil {
					return err
				}
				app = lookup.App
			}
			input := cmd.InOrStdin()
			if closer, ok := input.(io.Closer); ok {
				defer closer.Close()
			}
			updates := make(chan versionMetadataPoolUpdate, 1)
			go readVersionMetadataPoolUpdates(ctx, input, updates)
			return runVersionMetadataPool(ctx, dependencies.AppStore, info.Account, app, platform, concurrency, updates, emitVersionMetadataBatchItem,
				func(active, queued []string) {
					dependencies.Logger.Log().Strs("metadataActive", active).Strs("metadataQueued", queued).Bool("success", true).Send()
				})
		},
	}
	cmd.Flags().Int64VarP(&appID, "app-id", "i", 0, "ID of the target app")
	cmd.Flags().StringVarP(&bundleID, "bundle-identifier", "b", "", "Bundle identifier of the target app")
	cmd.Flags().StringVar(&platformValue, "platform", "", "Platform to retrieve metadata for")
	cmd.Flags().IntVar(&concurrency, "concurrency", 8, "Maximum concurrent metadata requests (1-8)")
	return cmd
}

func readVersionMetadataPoolUpdates(ctx context.Context, input io.Reader, updates chan<- versionMetadataPoolUpdate) {
	defer close(updates)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 1024), 16*1024)
	send := func(update versionMetadataPoolUpdate) bool {
		select {
		case updates <- update:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for scanner.Scan() {
		var update versionMetadataPoolUpdate
		if err := json.Unmarshal(scanner.Bytes(), &update); err != nil {
			send(versionMetadataPoolUpdate{err: errors.New("invalid metadata queue JSON")})
			return
		}
		seen := make(map[string]bool)
		valid := update.Revision > 0 && len(update.IDs) <= maxVersionMetadataBatchSize
		for i, id := range update.IDs {
			id = strings.TrimSpace(id)
			if id == "" || len(id) > 128 || seen[id] {
				valid = false
			}
			seen[id] = true
			update.IDs[i] = id
		}
		if !valid {
			send(versionMetadataPoolUpdate{err: errors.New("invalid metadata queue")})
			return
		}
		if !send(update) {
			return
		}
	}
	if scanner.Err() != nil {
		send(versionMetadataPoolUpdate{err: errors.New("cannot read metadata queue pipe")})
	}
}

func runVersionMetadataPool(
	parent context.Context, store appstore.AppStore, account appstore.Account, app appstore.App, platform appstore.Platform,
	concurrency int, updates <-chan versionMetadataPoolUpdate,
	onItem func(versionMetadataBatchItem), onState func([]string, []string),
) error {
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	active := make(map[string]context.CancelFunc)
	retired := make(map[string]bool)
	finished := make(map[string]bool)
	expired := make(map[string]bool)
	results := make(chan versionMetadataBatchItem, concurrency)
	var order, queue []string
	desired := make(map[string]bool)
	var revision int64
	refreshed := false
	rebuild := func() {
		queue = nil
		for _, id := range order {
			if active[id] == nil && !finished[id] {
				queue = append(queue, id)
			}
		}
	}
	emit := func(item versionMetadataBatchItem) {
		if desired[item.externalVersionID] {
			finished[item.externalVersionID] = true
			onItem(item)
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Refresh only after every request using the old token has settled.
		if len(expired) > 0 && len(active) == 0 {
			login, err := store.Login(appstore.LoginInput{Email: account.Email, Password: account.Password})
			if ctx.Err() != nil {
				return ctx.Err()
			}
			refreshed = true
			if err == nil {
				account = login.Account
			} else {
				for id := range expired {
					emit(versionMetadataBatchItem{externalVersionID: id, err: fmt.Errorf("refresh expired password token: %w", err)})
				}
			}
			clear(expired)
			rebuild()
		}
		for len(expired) == 0 && len(active) < concurrency && len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			requestCtx, stop := context.WithTimeout(ctx, 90*time.Second)
			active[id] = stop
			currentAccount := account
			wg.Add(1)
			go func() {
				defer wg.Done()
				metadata, err := store.GetVersionMetadata(appstore.GetVersionMetadataInput{Context: requestCtx, Account: currentAccount, App: app, VersionID: id, Platform: platform})
				results <- versionMetadataBatchItem{externalVersionID: id, metadata: metadata, err: err}
			}()
		}
		ids := make([]string, 0, len(active))
		for id := range active {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		onState(ids, append([]string{}, queue...))
		if updates == nil && len(active) == 0 && len(queue) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case update, open := <-updates:
			if !open {
				updates = nil
				continue
			}
			if update.err != nil {
				return update.err
			}
			if update.Revision <= revision {
				continue
			}
			revision, order = update.Revision, update.IDs
			desired = make(map[string]bool, len(order))
			for _, id := range order {
				desired[id] = true
			}
			for id, stop := range active {
				if !desired[id] {
					retired[id] = true
					stop()
				}
			}
			for id := range expired {
				if !desired[id] {
					delete(expired, id)
				}
			}
			rebuild()
		case item := <-results:
			id := item.externalVersionID
			active[id]()
			delete(active, id)
			if desired[id] && !retired[id] {
				if errors.Is(item.err, appstore.ErrPasswordTokenExpired) && !refreshed {
					expired[id] = true
				} else {
					emit(item)
				}
			}
			delete(retired, id)
			rebuild()
		}
	}
}
