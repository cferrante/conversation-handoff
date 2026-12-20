// Command sample plays a short conversation against the running services and prints it.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/sample"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sample:", err)
		os.Exit(1)
	}
}

func run() error {
	c, err := config.Load(config.Sample, os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	if c.WebhookSecret == "" {
		return fmt.Errorf("WEBHOOK_SECRET is not set; it signs the messages the sample posts")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := pgxpool.New(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	r := &sample.Run{DB: db, APIURL: c.APIURL, ProviderURL: c.ProviderURL, Secret: []byte(c.WebhookSecret), Model: c.Model.Name, Out: os.Stdout}
	return r.Play(ctx)
}
