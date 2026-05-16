package app

import (
	"context"
	"io"
	"time"

	"hitl-diag/mcp/mcp-server/internal/audit"
	"hitl-diag/mcp/mcp-server/internal/config"
	"hitl-diag/mcp/mcp-server/internal/es"
	"hitl-diag/mcp/mcp-server/internal/mcp"
	"hitl-diag/mcp/mcp-server/internal/prometheus"
	"hitl-diag/mcp/mcp-server/internal/promtools"
	"hitl-diag/mcp/mcp-server/internal/redact"
	"hitl-diag/mcp/mcp-server/internal/tools"
	"hitl-diag/mcp/mcp-server/internal/workspace"
	"hitl-diag/mcp/mcp-server/internal/workspacetools"
)

type RunOptions struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Log        io.Writer
	ConfigPath string
	EnvPath    string
}

func Run(ctx context.Context, cfg config.Config, opts RunOptions) error {
	redactor, err := redact.New(cfg.Redaction.Enabled, cfg.Redaction.Patterns)
	if err != nil {
		return err
	}

	auditor := audit.New(cfg.Audit.Enabled, cfg.Audit.Path)
	providers := make([]mcp.ToolProvider, 0, 2)
	if cfg.Features.ES {
		esClient := es.New()
		providers = append(providers, tools.NewService(cfg, esClient, redactor, auditor))
	}
	if cfg.Features.Prometheus {
		promClient := prometheus.New()
		providers = append(providers, promtools.NewService(cfg, promClient, redactor, auditor))
	}
	if cfg.Features.Workspace {
		workspaceClient := workspace.New()
		providers = append(providers, workspacetools.NewService(cfg, workspaceClient, redactor, auditor))
	}
	server := mcp.New(cfg, mcp.NewCompositeProvider(providers...))

	switch cfg.Transport.Mode {
	case "stdio":
		printStartup(opts.Log, cfg, runtimeInfo{
			Mode:           "stdio",
			ConfigPath:     opts.ConfigPath,
			EnvPath:        opts.EnvPath,
			ToolCount:      len(server.Definitions()),
			Protocol:       server.DefaultProtocolVersion(),
			IndexPattern:   cfg.ES.IndexPattern,
			AuditPath:      cfg.Audit.Path,
			DefaultESHosts: cfg.DefaultConnection().Hosts,
			EnabledTools:   enabledToolGroups(cfg),
			StartedAt:      time.Now(),
		})
		return server.ServeStdio(ctx, opts.Stdin, opts.Stdout)
	case "http":
		return runHTTP(ctx, cfg, opts.ConfigPath, opts.EnvPath, server, opts.Log)
	default:
		return server.ServeStdio(ctx, opts.Stdin, opts.Stdout)
	}
}
