package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/daussho/demiurge/internal/config"
	"github.com/daussho/demiurge/internal/decision"
	"github.com/daussho/demiurge/internal/harness"
	"github.com/daussho/demiurge/internal/httpapi"
	"github.com/daussho/demiurge/internal/opencode"
	"github.com/daussho/demiurge/internal/store"
	"github.com/daussho/demiurge/internal/updater"
	"github.com/daussho/demiurge/web"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	const usage = "usage: demiurge serve | ui | update | version | sync-skill [--force] | task | workspace | harness"
	if len(args) == 0 {
		return showHelp(os.Stdout, nil)
	}
	if args[0] == "help" {
		return showHelp(os.Stdout, args[1:])
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return showHelp(os.Stdout, nil)
	}
	if len(args) > 1 && (args[len(args)-1] == "--help" || args[len(args)-1] == "-h") {
		return showHelp(os.Stdout, args[:len(args)-1])
	}
	if args[0] == "task" || args[0] == "workspace" || args[0] == "harness" {
		return agentCLI(ctx, args)
	}
	if args[0] == "sync-skill" {
		return runSyncSkill(args[1:])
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
	case "version":
		_, err := fmt.Fprintf(os.Stdout, "demiurge %s\n", version)
		return err
	case "update":
		executable, err := os.Executable()
		if err != nil {
			return fmt.Errorf("locate installed Demiurge binary: %w", err)
		}
		result, err := updater.New().Update(ctx, version, executable)
		if err != nil {
			return err
		}
		if !result.Updated {
			_, err = fmt.Fprintf(os.Stdout, "Demiurge %s is already up to date.\n", version)
			return err
		}
		_, err = fmt.Fprintf(os.Stdout, "Updated Demiurge from %s to %s. Restart any running daemon to use the new version.\n", version, result.Version)
		return err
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
	listener, err := net.Listen("tcp", config.Address)
	if err != nil {
		return err
	}
	defer func() { _ = listener.Close() }()
	settings, err := config.Load(dir)
	if err != nil {
		return err
	}
	credential, err := config.AgentCredential(dir)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, filepath.Join(dir, "demiurge.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var code harness.Sessions
	instanceKey := settings.OpenCode.URL
	var owned *opencode.OwnedServer
	if instanceKey != "" {
		code, owned, err = opencode.ConnectOrStart(ctx, instanceKey, os.Getenv("DEMI_OPENCODE_PASSWORD"), settings.OpenCode.SpawnIfMissing)
		if err != nil {
			return err
		}
		defer owned.Close()
	}
	var adapters []harness.Adapter
	if code != nil {
		adapters = append(adapters, harness.Adapter{Type: "opencode", InstanceKey: instanceKey, Client: code})
	}
	var decisionEvaluator decision.Evaluator
	var decisionDebounce time.Duration
	if settings.Decision.Enabled {
		apiKey := ""
		if settings.Decision.APIKeyEnv != "" {
			apiKey = os.Getenv(settings.Decision.APIKeyEnv)
		}
		decisionClient, err := decision.NewEvaluator(decision.ProviderConfig{
			Provider:     settings.Decision.Provider,
			BaseURL:      settings.Decision.BaseURL,
			Model:        settings.Decision.Model,
			APIKey:       apiKey,
			MaxTokens:    settings.Decision.MaxTokens,
			ThinkingMode: settings.Decision.ThinkingMode,
		})
		if err != nil {
			return err
		}
		decisionEvaluator = decisionClient
		decisionDebounce = time.Duration(settings.Decision.DebounceSeconds) * time.Second
	}
	server := &http.Server{
		Addr: config.Address,
		Handler: httpapi.New(httpapi.Options{
			Store: db, Authority: config.Address, SPA: web.Handler(),
			Adapters: adapters, AgentCredential: credential, MonitorContext: ctx,
			DecisionEvaluator: decisionEvaluator, DecisionDebounce: decisionDebounce,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	stopped := make(chan error, 1)
	go func() {
		log.Printf("Demiurge: http://%s", config.Address)
		stopped <- server.Serve(listener)
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		// Closing also releases long-lived SSE requests on shutdown.
		return server.Close()
	}
}
