package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/config"
	"hitl-diag/mcp/mcp-server/internal/mcp"
)

type runtimeInfo struct {
	Mode           string
	ConfigPath     string
	EnvPath        string
	BindAddress    string
	MCPURL         string
	HealthURL      string
	StartedAt      time.Time
	ToolCount      int
	Protocol       string
	IndexPattern   string
	AuditPath      string
	DefaultESHosts []string
	EnabledTools   []string
}

func runHTTP(ctx context.Context, cfg config.Config, configPath string, envPath string, server *mcp.Server, log io.Writer) error {
	httpCfg := cfg.Transport.HTTP
	mux := http.NewServeMux()
	info := runtimeInfo{
		Mode:           "http",
		ConfigPath:     configPath,
		EnvPath:        envPath,
		ToolCount:      len(server.Definitions()),
		Protocol:       server.DefaultProtocolVersion(),
		IndexPattern:   cfg.ES.IndexPattern,
		AuditPath:      cfg.Audit.Path,
		DefaultESHosts: cfg.DefaultConnection().Hosts,
		EnabledTools:   enabledToolGroups(cfg),
		StartedAt:      time.Now(),
	}

	mux.HandleFunc(httpCfg.MCPPath, func(w http.ResponseWriter, r *http.Request) {
		handleMCPHTTP(w, r, cfg, server, info)
	})
	mux.HandleFunc(httpCfg.HealthPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":               "ok",
			"server_name":          cfg.Server.Name,
			"server_title":         cfg.Server.Title,
			"server_version":       cfg.Server.Version,
			"transport_mode":       "http",
			"protocol_version":     server.DefaultProtocolVersion(),
			"mcp_path":             httpCfg.MCPPath,
			"health_path":          httpCfg.HealthPath,
			"tool_count":           len(server.Definitions()),
			"index_pattern":        cfg.ES.IndexPattern,
			"audit_enabled":        cfg.Audit.Enabled,
			"audit_path":           cfg.Audit.Path,
			"default_es_hosts":     cfg.DefaultConnection().Hosts,
			"enabled_tool_groups":  info.EnabledTools,
			"prometheus_base_url":  cfg.DefaultPrometheusConnection().BaseURL,
			"workspace_id":         cfg.Workspace.WorkspaceID,
			"workspace_controller": cfg.Workspace.ControllerURL,
			"started_at":           info.StartedAt.Format(time.RFC3339Nano),
			"config_path":          configPath,
			"env_path":             envPath,
			"listen_host":          httpCfg.Host,
			"listen_port":          httpCfg.Port,
			"mcp_endpoint_url":     info.MCPURL,
			"health_endpoint_url":  info.HealthURL,
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":                cfg.Server.Name,
			"title":               cfg.Server.Title,
			"version":             cfg.Server.Version,
			"transport_mode":      "http",
			"protocol_version":    server.DefaultProtocolVersion(),
			"mcp_endpoint_url":    info.MCPURL,
			"health_endpoint_url": info.HealthURL,
		})
	})

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: time.Duration(httpCfg.ReadHeaderTimeoutSeconds) * time.Second,
		WriteTimeout:      time.Duration(httpCfg.WriteTimeoutSeconds) * time.Second,
		IdleTimeout:       time.Duration(httpCfg.IdleTimeoutSeconds) * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(httpCfg.Host, fmt.Sprintf("%d", httpCfg.Port)))
	if err != nil {
		return err
	}
	info.BindAddress = listener.Addr().String()
	info.MCPURL = endpointURL(httpCfg.Host, httpCfg.Port, httpCfg.MCPPath)
	info.HealthURL = endpointURL(httpCfg.Host, httpCfg.Port, httpCfg.HealthPath)
	printStartup(log, cfg, info)

	errCh := make(chan error, 1)
	go func() {
		if serveErr := httpServer.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Duration(httpCfg.ShutdownTimeoutSeconds)*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		return <-errCh
	case err := <-errCh:
		return err
	}
}

func handleMCPHTTP(w http.ResponseWriter, r *http.Request, cfg config.Config, server *mcp.Server, info runtimeInfo) {
	switch r.Method {
	case http.MethodPost:
	case http.MethodGet:
		w.Header().Set("Allow", "POST, GET, DELETE")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	case http.MethodDelete:
		w.Header().Set("Allow", "POST, GET, DELETE")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	default:
		w.Header().Set("Allow", "POST, GET, DELETE")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	if !originAllowed(r.Header.Get("Origin"), cfg.Transport.HTTP.AllowedOrigins) {
		http.Error(w, "origin is not allowed", http.StatusForbidden)
		return
	}

	protocolVersion := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
	if protocolVersion == "" {
		protocolVersion = strings.TrimSpace(r.Header.Get("Mcp-Protocol-Version"))
	}
	if err := server.ValidateProtocolVersion(protocolVersion); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if protocolVersion == "" {
		protocolVersion = server.DefaultProtocolVersion()
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(string(raw)) == "" {
		http.Error(w, "request body is required", http.StatusBadRequest)
		return
	}

	payload, hasResponse, err := server.Process(r.Context(), raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("MCP-Protocol-Version", protocolVersion)
	w.Header().Set("X-MCP-Server-Name", cfg.Server.Name)
	w.Header().Set("X-MCP-Server-Version", cfg.Server.Version)
	w.Header().Set("X-MCP-Endpoint", info.MCPURL)

	if !hasResponse {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func endpointURL(host string, port int, path string) string {
	displayHost := host
	if displayHost == "" || displayHost == "0.0.0.0" {
		displayHost = "127.0.0.1"
	}
	if displayHost == "::" {
		displayHost = "[::1]"
	}
	if strings.Contains(displayHost, ":") && !strings.HasPrefix(displayHost, "[") {
		displayHost = "[" + displayHost + "]"
	}
	return fmt.Sprintf("http://%s:%d%s", displayHost, port, path)
}

func originAllowed(origin string, allowed []string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	parsedOrigin, err := url.Parse(origin)
	if err != nil {
		return false
	}

	for _, item := range allowed {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "*" {
			return true
		}
		parsedAllowed, err := url.Parse(item)
		if err != nil {
			continue
		}
		if !strings.EqualFold(parsedAllowed.Scheme, parsedOrigin.Scheme) {
			continue
		}
		if !strings.EqualFold(parsedAllowed.Hostname(), parsedOrigin.Hostname()) {
			continue
		}
		if parsedAllowed.Port() != "" && parsedAllowed.Port() != parsedOrigin.Port() {
			continue
		}
		return true
	}
	return false
}

func printStartup(log io.Writer, cfg config.Config, info runtimeInfo) {
	if log == nil {
		return
	}

	_, _ = fmt.Fprintf(log, "[%s] startup\n", cfg.Server.Name)
	_, _ = fmt.Fprintf(log, "  name: %s\n", cfg.Server.Title)
	_, _ = fmt.Fprintf(log, "  version: %s\n", cfg.Server.Version)
	_, _ = fmt.Fprintf(log, "  mode: %s\n", info.Mode)
	_, _ = fmt.Fprintf(log, "  protocol: %s\n", info.Protocol)
	_, _ = fmt.Fprintf(log, "  pid: %d\n", os.Getpid())
	_, _ = fmt.Fprintf(log, "  config: %s\n", info.ConfigPath)
	if info.EnvPath != "" {
		_, _ = fmt.Fprintf(log, "  env: %s\n", info.EnvPath)
	}
	_, _ = fmt.Fprintf(log, "  timezone: %s\n", cfg.Server.Timezone)
	if info.BindAddress != "" {
		_, _ = fmt.Fprintf(log, "  bind: %s\n", info.BindAddress)
	}
	if info.MCPURL != "" {
		_, _ = fmt.Fprintf(log, "  mcp_endpoint: %s\n", info.MCPURL)
	}
	if info.HealthURL != "" {
		_, _ = fmt.Fprintf(log, "  health_endpoint: %s\n", info.HealthURL)
	}
	_, _ = fmt.Fprintf(log, "  tool_count: %d\n", info.ToolCount)
	if len(info.EnabledTools) > 0 {
		_, _ = fmt.Fprintf(log, "  enabled_tool_groups: %s\n", strings.Join(info.EnabledTools, ", "))
	}
	_, _ = fmt.Fprintf(log, "  index_pattern: %s\n", info.IndexPattern)
	_, _ = fmt.Fprintf(log, "  audit_log: %s\n", info.AuditPath)
	if len(info.DefaultESHosts) > 0 {
		_, _ = fmt.Fprintf(log, "  default_es_hosts: %s\n", strings.Join(info.DefaultESHosts, ", "))
	}
	if promURL := strings.TrimSpace(cfg.DefaultPrometheusConnection().BaseURL); promURL != "" {
		_, _ = fmt.Fprintf(log, "  prometheus_base_url: %s\n", promURL)
	}
	if cfg.Features.Workspace {
		_, _ = fmt.Fprintf(log, "  workspace_id: %s\n", cfg.Workspace.WorkspaceID)
		_, _ = fmt.Fprintf(log, "  workspace_controller: %s\n", cfg.Workspace.ControllerURL)
	}
}

func enabledToolGroups(cfg config.Config) []string {
	out := make([]string, 0, 2)
	if cfg.Features.ES {
		out = append(out, "es")
	}
	if cfg.Features.Prometheus {
		out = append(out, "prometheus")
	}
	if cfg.Features.Workspace {
		out = append(out, "workspace")
	}
	return out
}
