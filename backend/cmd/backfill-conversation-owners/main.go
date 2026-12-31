// Command backfill-conversation-owners records who owns the conversations
// opened before MCF-14, one organization at a time. Without -apply it only
// counts. Running it again changes nothing that is already recorded.
// -owner-rule on|off then switches the AI over to those owners (MCF-15).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/config"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
)

func run() error {
	org := flag.String("org", "", "organization uuid (required)")
	apply := flag.Bool("apply", false, "write the owners; without it only counts are printed")
	batch := flag.Int64("batch", 500, "ids per batch")
	pause := flag.Duration("pause", 50*time.Millisecond, "wait between batches")
	rule := flag.String("owner-rule", "", "on or off: switch the organization's owner rule (MCF-15) instead of backfilling")
	flag.Parse()
	if *rule != "" && *rule != "on" && *rule != "off" {
		return errors.New("-owner-rule must be on or off")
	}
	id, err := uuid.Parse(*org)
	if err != nil {
		return errors.New("-org must be an organization uuid")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := database.NewPostgresPool(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := database.NewQueries(pool)
	organization, err := q.GetOrganizationByUUID(ctx, id)
	if err != nil {
		return fmt.Errorf("organization: %w", err)
	}
	store := repository.New(pool, q)
	if *rule != "" {
		if err := store.SetOwnerRule(ctx, organization.ID, *rule == "on"); err != nil {
			return err
		}
		fmt.Printf("owner_rule=%s\n", *rule)
		return nil
	}
	res, err := store.BackfillOwners(ctx, organization.ID, repository.OwnerBackfill{Apply: *apply, Batch: *batch, Pause: *pause})
	fmt.Printf("applied=%t human=%d ai=%d none=%d written=%d\n", *apply, res.Human, res.AI, res.None, res.Written)
	return err
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
