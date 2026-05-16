package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"hitl-diag/mcp/mcp-server/internal/app"
	"hitl-diag/mcp/mcp-server/internal/config"
)

func main() {
	var configPath string
	var envPath string
	var transportMode string
	var listenHost string
	var listenPort int
	flag.StringVar(&configPath, "config", "config.json", "path to JSON config file")
	flag.StringVar(&envPath, "env", "/etc/mcp/mcp-server.env", "path to env file with server-side MCP credentials and feature flags")
	flag.StringVar(&transportMode, "mode", "", "transport mode override: http or stdio")
	flag.StringVar(&listenHost, "host", "", "http listen host override")
	flag.IntVar(&listenPort, "port", 0, "http listen port override")
	flag.Parse()

	if _, err := config.LoadEnvFile(envPath); err != nil {
		fmt.Fprintf(os.Stderr, "load env failed: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}
	if err := cfg.ApplyEnvOverrides(); err != nil {
		fmt.Fprintf(os.Stderr, "apply env failed: %v\n", err)
		os.Exit(1)
	}
	cfg.ApplyCLIOverrides(transportMode, listenHost, listenPort)
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "validate config failed: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, cfg, app.RunOptions{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Log:        os.Stderr,
		ConfigPath: configPath,
		EnvPath:    envPath,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "server exited with error: %v\n", err)
		os.Exit(1)
	}
}
