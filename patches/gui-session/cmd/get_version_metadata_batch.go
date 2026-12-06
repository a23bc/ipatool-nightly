package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/spf13/cobra"
)

const (
	maxVersionMetadataBatchSize        = 64
	maxVersionMetadataBatchConcurrency = 8
)

type versionMetadataBatchItem struct {
	externalVersionID string
	metadata          appstore.GetVersionMetadataOutput
	err               error
}

// getVersionMetadataBatchCmd loads the account and app once, then resolves IDs
// concurrently through one AppStore client and one cookie jar. If any request
// detects an expired password token, all requests finish before one login
// refresh; only the expired IDs are retried with the refreshed account.
func getVersionMetadataBatchCmd() *cobra.Command {
	var (
		appID              int64
		bundleID           string
		externalVersionIDs []string
		platformValue      string
		concurrency        int
	)

	cmd := &cobra.Command{
		Use:   "get-version-metadata-batch",
		Short: "Retrieves metadata for multiple versions of an app concurrently",
		RunE: func(cmd *cobra.Command, args []string) error {
			if appID == 0 && bundleID == "" {
				return errors.New("either the app ID or the bundle identifier must be specified")
			}
			if len(externalVersionIDs) == 0 || len(externalVersionIDs) > maxVersionMetadataBatchSize {
				return fmt.Errorf("provide between 1 and %d external version identifiers", maxVersionMetadataBatchSize)
			}
			if concurrency < 1 || concurrency > maxVersionMetadataBatchConcurrency {
				return fmt.Errorf("concurrency must be between 1 and %d", maxVersionMetadataBatchConcurrency)
			}

			seen := make(map[string]struct{}, len(externalVersionIDs))
			for i, id := range externalVersionIDs {
				id = strings.TrimSpace(id)
				if id == "" {
					return errors.New("external version identifiers must not be empty")
				}
				if _, exists := seen[id]; exists {
					return fmt.Errorf("duplicate external version identifier %q", id)
				}
				seen[id] = struct{}{}
				externalVersionIDs[i] = id
			}

			platform, err := appstore.ParsePlatform(platformValue)
			if err != nil {
				return err
			}
			if err := cmd.Context().Err(); err != nil {
				return err
			}

			accountInfo, err := dependencies.AppStore.AccountInfo()
			if err != nil {
				return err
			}
			account := accountInfo.Account

			app := appstore.App{ID: appID}
			if bundleID != "" {
				lookup, err := dependencies.AppStore.Lookup(appstore.LookupInput{
					Account: account, BundleID: bundleID, Platform: platform,
				})
				if err != nil {
					return err
				}
				app = lookup.App
			}

			results := fetchVersionMetadataBatch(
				cmd.Context(), dependencies.AppStore, account, app, platform, externalVersionIDs, concurrency,
				func(result versionMetadataBatchItem) {
					// Token expiry is provisional until the one shared refresh finishes.
					if !errors.Is(result.err, appstore.ErrPasswordTokenExpired) {
						emitVersionMetadataBatchItem(result)
					}
				},
			)
			if err := cmd.Context().Err(); err != nil {
				return err
			}

			expired := make([]int, 0)
			for i, result := range results {
				if errors.Is(result.err, appstore.ErrPasswordTokenExpired) {
					expired = append(expired, i)
				}
			}
			if len(expired) > 0 {
				login, err := dependencies.AppStore.Login(appstore.LoginInput{Email: account.Email, Password: account.Password})
				if ctxErr := cmd.Context().Err(); ctxErr != nil {
					return ctxErr
				}
				if err != nil {
					for _, i := range expired {
						results[i].err = fmt.Errorf("refresh expired password token: %w", err)
						emitVersionMetadataBatchItem(results[i])
					}
				} else {
					ids := make([]string, len(expired))
					for j, i := range expired {
						ids[j] = externalVersionIDs[i]
					}
					fetchVersionMetadataBatch(
						cmd.Context(), dependencies.AppStore, login.Account, app, platform, ids, concurrency, emitVersionMetadataBatchItem,
					)
				}
			}

			if err := cmd.Context().Err(); err != nil {
				return err
			}
			return nil
		},
	}

	cmd.Flags().Int64VarP(&appID, "app-id", "i", 0, "ID of the target app")
	cmd.Flags().StringVarP(&bundleID, "bundle-identifier", "b", "", "Bundle identifier of the target app (overrides the app ID)")
	cmd.Flags().StringArrayVar(&externalVersionIDs, "external-version-id", nil, "External version identifier to retrieve; may be repeated (required)")
	cmd.Flags().StringVar(&platformValue, "platform", "", "Platform to retrieve metadata for")
	cmd.Flags().IntVar(&concurrency, "concurrency", 8, "Maximum concurrent metadata requests (1-8)")
	_ = cmd.MarkFlagRequired("external-version-id")

	return cmd
}

func emitVersionMetadataBatchItem(result versionMetadataBatchItem) {
	event := dependencies.Logger.Log().Str("externalVersionID", result.externalVersionID)
	if result.err != nil {
		event.Str("itemError", result.err.Error()).Bool("success", true).Send()
		return
	}
	event.
		Str("displayVersion", result.metadata.DisplayVersion).
		Time("releaseDate", result.metadata.ReleaseDate).
		Bool("success", true).
		Send()
}

func fetchVersionMetadataBatch(
	ctx context.Context,
	store appstore.AppStore,
	account appstore.Account,
	app appstore.App,
	platform appstore.Platform,
	ids []string,
	concurrency int,
	onResult func(versionMetadataBatchItem),
) []versionMetadataBatchItem {
	results := make([]versionMetadataBatchItem, len(ids))
	jobs := make(chan int, len(ids))
	for i, id := range ids {
		results[i].externalVersionID = id
		jobs <- i
	}
	close(jobs)

	workers := min(concurrency, len(ids))
	completed := make(chan int, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range jobs {
				if err := ctx.Err(); err != nil {
					results[i].err = err
				} else {
					results[i].metadata, results[i].err = store.GetVersionMetadata(appstore.GetVersionMetadataInput{
						Context: ctx, Account: account, App: app, VersionID: results[i].externalVersionID, Platform: platform,
					})
				}
				completed <- i
			}
		}()
	}
	// Serialize output in completion order; a slow version cannot hold back
	// already resolved rows, and concurrent workers never share the log writer.
	for range ids {
		i := <-completed
		if onResult != nil && ctx.Err() == nil {
			onResult(results[i])
		}
	}
	wg.Wait()
	return results
}
