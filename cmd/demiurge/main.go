package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/daussho/demiurge/internal/config"
	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/httpapi"
	"github.com/daussho/demiurge/internal/opencode"
	"github.com/daussho/demiurge/internal/store"
	"github.com/daussho/demiurge/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	const usage = "Usage: demiurge serve | ui"
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "help")) {
		fmt.Println(usage)
		return nil
	}
	if len(args) != 1 {
		return errors.New(usage)
	}
	switch args[0] {
	case "serve":
		return serve(ctx)
	case "ui":
		command := "xdg-open"
		if runtime.GOOS == "darwin" {
			command = "open"
		}
		return exec.CommandContext(ctx, command, "http://"+config.Address).Run()
	default:
		return errors.New(usage)
	}
}

func serve(ctx context.Context) error {
	dir, err := config.DataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := store.Open(ctx, filepath.Join(dir, "demiurge.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	var code harness.Sessions
	instanceKey := os.Getenv("DEMI_OPENCODE_URL")
	if instanceKey != "" {
		code, err = opencode.New(instanceKey, os.Getenv("DEMI_OPENCODE_PASSWORD"))
		if err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr:              config.Address,
		Handler:           httpapi.NewWithHarness(db, config.Address, web.Handler(), code, instanceKey),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	stopped := make(chan error, 1)
	go func() {
		log.Printf("Demiurge: http://%s", config.Address)
		stopped <- server.ListenAndServe()
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		// Closing also releases long-lived SSE requests on shutdown.
		return server.Close()
	}
}
