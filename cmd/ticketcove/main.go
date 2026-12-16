// TicketCove shows the tickets of several Jira and ServiceNow instances on
// one board, with per-instance menu bar indicators, changelog tracking and
// Atlassian Cloud live status.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/diver80/ticketcove/internal/app"
	"github.com/diver80/ticketcove/internal/source"
)

var version = "0.1.0-dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("ticketcove", version)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := source.DefaultStore()
	if err == nil {
		jqaPath := source.DefaultQuickAccessConfigPath()
		// TICKETCOVE_CONFIG points at an isolated settings file; skip auto-migration.
		if p := os.Getenv("TICKETCOVE_CONFIG"); p != "" {
			store.Path = p
			jqaPath = ""
		}
		err = app.Run(ctx, store, jqaPath)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ticketcove:", err)
		os.Exit(1)
	}
}
