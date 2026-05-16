package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"hitl-diag/mcp/mcp-server/internal/model"
)

type ServerConfig struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Version         string `json:"version"`
	ProtocolVersion string `json:"protocol_version"`
	Timezone        string `json:"timezone"`
}

type TransportConfig struct {
	Mode string              `json:"mode"`
	HTTP HTTPTransportConfig `json:"http"`
}

type HTTPTransportConfig struct {
	Host                     string   `json:"host"`
	Port                     int      `json:"port"`
	MCPPath                  string   `json:"mcp_path"`
	HealthPath               string   `json:"health_path"`
	AllowedOrigins           []string `json:"allowed_origins"`
	ReadHeaderTimeoutSeconds int      `json:"read_header_timeout_seconds"`
	WriteTimeoutSeconds      int      `json:"write_timeout_seconds"`
	IdleTimeoutSeconds       int      `json:"idle_timeout_seconds"`
	ShutdownTimeoutSeconds   int      `json:"shutdown_timeout_seconds"`
}

type FeatureConfig struct {
	ES         bool `json:"es_enabled"`
	Prometheus bool `json:"prometheus_enabled"`
	Workspace  bool `json:"workspace_enabled"`
}

type ConnectionTemplate struct {
	Hosts                 []string `json:"hosts"`
	Username              string   `json:"username,omitempty"`
	Password              string   `json:"password,omitempty"`
	PasswordEnv           string   `json:"password_env,omitempty"`
	APIKey                string   `json:"api_key,omitempty"`
	APIKeyEnv             string   `json:"api_key_env,omitempty"`
	BearerToken           string   `json:"bearer_token,omitempty"`
	BearerTokenEnv        string   `json:"bearer_token_env,omitempty"`
	SkipTLSVerify         bool     `json:"skip_tls_verify,omitempty"`
	RequestTimeoutSeconds int      `json:"request_timeout_seconds,omitempty"`
}

type ESConfig struct {
	IndexPattern      string             `json:"index_pattern"`
	DefaultConnection ConnectionTemplate `json:"default_connection"`
}

type PrometheusConnectionTemplate struct {
	BaseURL               string `json:"base_url"`
	Username              string `json:"username,omitempty"`
	Password              string `json:"password,omitempty"`
	PasswordEnv           string `json:"password_env,omitempty"`
	BearerToken           string `json:"bearer_token,omitempty"`
	BearerTokenEnv        string `json:"bearer_token_env,omitempty"`
	SkipTLSVerify         bool   `json:"skip_tls_verify,omitempty"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds,omitempty"`
}

type PrometheusLimits struct {
	DefaultRangeMinutes int `json:"default_range_minutes"`
	MaxRangeMinutes     int `json:"max_range_minutes"`
	DefaultStepSeconds  int `json:"default_step_seconds"`
	MinStepSeconds      int `json:"min_step_seconds"`
	MaxSeries           int `json:"max_series"`
	MaxPoints           int `json:"max_points"`
	MaxRawSeries        int `json:"max_raw_series"`
	MaxRawPoints        int `json:"max_raw_points"`
}

type PrometheusConfig struct {
	DefaultConnection PrometheusConnectionTemplate `json:"default_connection"`
	QueryLimits       PrometheusLimits             `json:"query_limits"`
}

type WorkspaceConfig struct {
	WorkspaceID           string `json:"workspace_id"`
	Namespace             string `json:"namespace"`
	Pod                   string `json:"pod"`
	Service               string `json:"service"`
	Runtime               string `json:"runtime"`
	ControllerURL         string `json:"controller_url"`
	WorkspaceRoot         string `json:"workspace_root"`
	Home                  string `json:"home"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
}

type QueryLimits struct {
	DefaultTimeRangeMinutes int `json:"default_time_range_minutes"`
	MaxTimeRangeMinutes     int `json:"max_time_range_minutes"`
	DefaultLimit            int `json:"default_limit"`
	MaxLimit                int `json:"max_limit"`
	DefaultContextLimit     int `json:"default_context_limit"`
	MaxContextLimit         int `json:"max_context_limit"`
	DefaultTopN             int `json:"default_top_n"`
	MaxTopN                 int `json:"max_top_n"`
	DefaultBucketTerms      int `json:"default_bucket_terms"`
	MaxBucketTerms          int `json:"max_bucket_terms"`
	ErrorPatternScanLimit   int `json:"error_pattern_scan_limit"`
	PageSize                int `json:"page_size"`
}

type RedactionConfig struct {
	Enabled  bool     `json:"enabled"`
	Patterns []string `json:"patterns"`
}

type AuditConfig struct {
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
}

type Config struct {
	Server      ServerConfig     `json:"server"`
	Transport   TransportConfig  `json:"transport"`
	Features    FeatureConfig    `json:"features"`
	ES          ESConfig         `json:"es"`
	Prometheus  PrometheusConfig `json:"prometheus"`
	Workspace   WorkspaceConfig  `json:"workspace"`
	QueryLimits QueryLimits      `json:"query_limits"`
	Redaction   RedactionConfig  `json:"redaction"`
	Audit       AuditConfig      `json:"audit"`
}

func Default() Config {
	return Config{
		Server: ServerConfig{
			Name:            "mcp-server",
			Title:           "AI DevOps MCP Server",
			Version:         "0.1.0",
			ProtocolVersion: "2025-06-18",
			Timezone:        "Asia/Shanghai",
		},
		Transport: TransportConfig{
			Mode: "http",
			HTTP: HTTPTransportConfig{
				Host:                     "127.0.0.1",
				Port:                     19080,
				MCPPath:                  "/mcp",
				HealthPath:               "/healthz",
				AllowedOrigins:           []string{"http://localhost", "https://localhost", "http://127.0.0.1", "https://127.0.0.1", "http://[::1]", "https://[::1]"},
				ReadHeaderTimeoutSeconds: 10,
				WriteTimeoutSeconds:      60,
				IdleTimeoutSeconds:       120,
				ShutdownTimeoutSeconds:   10,
			},
		},
		ES: ESConfig{
			IndexPattern: "*",
		},
		Features: FeatureConfig{
			ES:         true,
			Prometheus: false,
			Workspace:  false,
		},
		Prometheus: PrometheusConfig{
			QueryLimits: PrometheusLimits{
				DefaultRangeMinutes: 30,
				MaxRangeMinutes:     360,
				DefaultStepSeconds:  30,
				MinStepSeconds:      15,
				MaxSeries:           50,
				MaxPoints:           600,
				MaxRawSeries:        20,
				MaxRawPoints:        600,
			},
		},
		Workspace: WorkspaceConfig{
			WorkspaceID:           "uw-hzy",
			Namespace:             "agent-workspace",
			Pod:                   "uw-hzy-0",
			Service:               "uw-hzy-svc",
			Runtime:               "agent-workspace:v3",
			ControllerURL:         "http://127.0.0.1:18081",
			WorkspaceRoot:         "/workspace",
			Home:                  "/home/agent",
			RequestTimeoutSeconds: 30,
		},
		QueryLimits: QueryLimits{
			DefaultTimeRangeMinutes: 30,
			MaxTimeRangeMinutes:     120,
			DefaultLimit:            50,
			MaxLimit:                200,
			DefaultContextLimit:     100,
			MaxContextLimit:         300,
			DefaultTopN:             10,
			MaxTopN:                 30,
			DefaultBucketTerms:      10,
			MaxBucketTerms:          30,
			ErrorPatternScanLimit:   2000,
			PageSize:                200,
		},
		Redaction: RedactionConfig{
			Enabled: true,
		},
		Audit: AuditConfig{
			Enabled: true,
			Path:    filepath.Join("logs", "ai-tool-audit.jsonl"),
		},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	path = strings.TrimSpace(path)
	if path == "" {
		if err := cfg.Validate(); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := cfg.Validate(); err != nil {
				return Config{}, err
			}
			return cfg, nil
		}
		return Config{}, err
	}

	if err := json.Unmarshal(content, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Server.Name) == "" {
		return errors.New("server.name is required")
	}
	if strings.TrimSpace(c.Server.Version) == "" {
		return errors.New("server.version is required")
	}
	if strings.TrimSpace(c.Server.ProtocolVersion) == "" {
		return errors.New("server.protocol_version is required")
	}
	mode := strings.ToLower(strings.TrimSpace(c.Transport.Mode))
	if mode == "" {
		return errors.New("transport.mode is required")
	}
	if mode != "http" && mode != "stdio" {
		return errors.New("transport.mode only supports http or stdio")
	}
	if mode == "http" {
		if strings.TrimSpace(c.Transport.HTTP.Host) == "" {
			return errors.New("transport.http.host is required")
		}
		if c.Transport.HTTP.Port <= 0 || c.Transport.HTTP.Port > 65535 {
			return errors.New("transport.http.port must be between 1 and 65535")
		}
		if strings.TrimSpace(c.Transport.HTTP.MCPPath) == "" || !strings.HasPrefix(strings.TrimSpace(c.Transport.HTTP.MCPPath), "/") {
			return errors.New("transport.http.mcp_path must start with /")
		}
		if strings.TrimSpace(c.Transport.HTTP.HealthPath) == "" || !strings.HasPrefix(strings.TrimSpace(c.Transport.HTTP.HealthPath), "/") {
			return errors.New("transport.http.health_path must start with /")
		}
	}
	if c.QueryLimits.DefaultTimeRangeMinutes <= 0 || c.QueryLimits.MaxTimeRangeMinutes <= 0 {
		return errors.New("query_limits time range must be positive")
	}
	if c.QueryLimits.DefaultTimeRangeMinutes > c.QueryLimits.MaxTimeRangeMinutes {
		return errors.New("default_time_range_minutes cannot exceed max_time_range_minutes")
	}
	if c.QueryLimits.DefaultLimit <= 0 || c.QueryLimits.MaxLimit <= 0 || c.QueryLimits.DefaultLimit > c.QueryLimits.MaxLimit {
		return errors.New("query_limits limit values are invalid")
	}
	if c.QueryLimits.DefaultContextLimit <= 0 || c.QueryLimits.MaxContextLimit <= 0 || c.QueryLimits.DefaultContextLimit > c.QueryLimits.MaxContextLimit {
		return errors.New("query_limits context limit values are invalid")
	}
	if c.QueryLimits.DefaultTopN <= 0 || c.QueryLimits.MaxTopN <= 0 || c.QueryLimits.DefaultTopN > c.QueryLimits.MaxTopN {
		return errors.New("query_limits top_n values are invalid")
	}
	if c.QueryLimits.DefaultBucketTerms <= 0 || c.QueryLimits.MaxBucketTerms <= 0 || c.QueryLimits.DefaultBucketTerms > c.QueryLimits.MaxBucketTerms {
		return errors.New("query_limits bucket term values are invalid")
	}
	if c.QueryLimits.PageSize <= 0 {
		return errors.New("query_limits.page_size must be positive")
	}
	if c.Prometheus.QueryLimits.DefaultRangeMinutes <= 0 || c.Prometheus.QueryLimits.MaxRangeMinutes <= 0 {
		return errors.New("prometheus.query_limits range values must be positive")
	}
	if c.Prometheus.QueryLimits.DefaultRangeMinutes > c.Prometheus.QueryLimits.MaxRangeMinutes {
		return errors.New("prometheus.query_limits.default_range_minutes cannot exceed max_range_minutes")
	}
	if c.Prometheus.QueryLimits.DefaultStepSeconds <= 0 || c.Prometheus.QueryLimits.MinStepSeconds <= 0 {
		return errors.New("prometheus.query_limits step values must be positive")
	}
	if c.Prometheus.QueryLimits.MaxSeries <= 0 || c.Prometheus.QueryLimits.MaxPoints <= 0 || c.Prometheus.QueryLimits.MaxRawSeries <= 0 || c.Prometheus.QueryLimits.MaxRawPoints <= 0 {
		return errors.New("prometheus.query_limits series and points values must be positive")
	}
	if c.Workspace.RequestTimeoutSeconds <= 0 {
		return errors.New("workspace.request_timeout_seconds must be positive")
	}
	return nil
}

func (c *Config) ApplyCLIOverrides(mode, host string, port int) {
	if strings.TrimSpace(mode) != "" {
		c.Transport.Mode = strings.TrimSpace(mode)
	}
	if strings.TrimSpace(host) != "" {
		c.Transport.HTTP.Host = strings.TrimSpace(host)
	}
	if port > 0 {
		c.Transport.HTTP.Port = port
	}
}

func (c *Config) ApplyEnvOverrides() error {
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_ENABLE_ES")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse MCP_SERVER_ENABLE_ES: %w", err)
		}
		c.Features.ES = parsed
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_ENABLE_PROMETHEUS")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse MCP_SERVER_ENABLE_PROMETHEUS: %w", err)
		}
		c.Features.Prometheus = parsed
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_ENABLE_WORKSPACE")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse MCP_SERVER_ENABLE_WORKSPACE: %w", err)
		}
		c.Features.Workspace = parsed
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_TRANSPORT_MODE")); value != "" {
		c.Transport.Mode = value
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_HTTP_HOST")); value != "" {
		c.Transport.HTTP.Host = value
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_HTTP_PORT")); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse MCP_SERVER_HTTP_PORT: %w", err)
		}
		c.Transport.HTTP.Port = port
	}
	if value := strings.TrimSpace(os.Getenv("MCP_SERVER_ALLOWED_ORIGINS")); value != "" {
		c.Transport.HTTP.AllowedOrigins = splitList(value)
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_TRANSPORT_MODE")); value != "" {
		c.Transport.Mode = value
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_HTTP_HOST")); value != "" {
		c.Transport.HTTP.Host = value
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_HTTP_PORT")); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse ES_MCP_HTTP_PORT: %w", err)
		}
		c.Transport.HTTP.Port = port
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_ALLOWED_ORIGINS")); value != "" {
		c.Transport.HTTP.AllowedOrigins = splitList(value)
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_INDEX_PATTERN")); value != "" {
		c.ES.IndexPattern = value
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_HOSTS")); value != "" {
		c.ES.DefaultConnection.Hosts = splitList(value)
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_USERNAME")); value != "" {
		c.ES.DefaultConnection.Username = value
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_PASSWORD")); value != "" {
		c.ES.DefaultConnection.Password = value
		c.ES.DefaultConnection.PasswordEnv = ""
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_API_KEY")); value != "" {
		c.ES.DefaultConnection.APIKey = value
		c.ES.DefaultConnection.APIKeyEnv = ""
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_BEARER_TOKEN")); value != "" {
		c.ES.DefaultConnection.BearerToken = value
		c.ES.DefaultConnection.BearerTokenEnv = ""
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_SKIP_TLS_VERIFY")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse ES_MCP_SKIP_TLS_VERIFY: %w", err)
		}
		c.ES.DefaultConnection.SkipTLSVerify = parsed
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_REQUEST_TIMEOUT_SECONDS")); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse ES_MCP_REQUEST_TIMEOUT_SECONDS: %w", err)
		}
		c.ES.DefaultConnection.RequestTimeoutSeconds = seconds
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_AUDIT_PATH")); value != "" {
		c.Audit.Path = value
	}
	if value := strings.TrimSpace(os.Getenv("ES_MCP_AUDIT_ENABLED")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse ES_MCP_AUDIT_ENABLED: %w", err)
		}
		c.Audit.Enabled = parsed
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_BASE_URL")); value != "" {
		c.Prometheus.DefaultConnection.BaseURL = value
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_USERNAME")); value != "" {
		c.Prometheus.DefaultConnection.Username = value
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_PASSWORD")); value != "" {
		c.Prometheus.DefaultConnection.Password = value
		c.Prometheus.DefaultConnection.PasswordEnv = ""
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_BEARER_TOKEN")); value != "" {
		c.Prometheus.DefaultConnection.BearerToken = value
		c.Prometheus.DefaultConnection.BearerTokenEnv = ""
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_SKIP_TLS_VERIFY")); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse PROM_MCP_SKIP_TLS_VERIFY: %w", err)
		}
		c.Prometheus.DefaultConnection.SkipTLSVerify = parsed
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_REQUEST_TIMEOUT_SECONDS")); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PROM_MCP_REQUEST_TIMEOUT_SECONDS: %w", err)
		}
		c.Prometheus.DefaultConnection.RequestTimeoutSeconds = seconds
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_MAX_RANGE_MINUTES")); value != "" {
		minutes, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PROM_MCP_MAX_RANGE_MINUTES: %w", err)
		}
		c.Prometheus.QueryLimits.MaxRangeMinutes = minutes
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_MAX_SERIES")); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PROM_MCP_MAX_SERIES: %w", err)
		}
		c.Prometheus.QueryLimits.MaxSeries = count
	}
	if value := strings.TrimSpace(os.Getenv("PROM_MCP_MAX_POINTS")); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PROM_MCP_MAX_POINTS: %w", err)
		}
		c.Prometheus.QueryLimits.MaxPoints = count
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_ID")); value != "" {
		c.Workspace.WorkspaceID = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_NAMESPACE")); value != "" {
		c.Workspace.Namespace = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_POD")); value != "" {
		c.Workspace.Pod = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_SERVICE")); value != "" {
		c.Workspace.Service = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_RUNTIME")); value != "" {
		c.Workspace.Runtime = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_CONTROLLER_URL")); value != "" {
		c.Workspace.ControllerURL = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_ROOT")); value != "" {
		c.Workspace.WorkspaceRoot = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_HOME")); value != "" {
		c.Workspace.Home = value
	}
	if value := strings.TrimSpace(os.Getenv("WORKSPACE_REQUEST_TIMEOUT_SECONDS")); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse WORKSPACE_REQUEST_TIMEOUT_SECONDS: %w", err)
		}
		c.Workspace.RequestTimeoutSeconds = seconds
	}
	return nil
}

func LoadEnvFile(path string) (bool, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return false, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}

	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return false, fmt.Errorf("invalid env line %d: missing =", i+1)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return false, fmt.Errorf("invalid env line %d: empty key", i+1)
		}
		value = trimMatchingQuotes(strings.TrimSpace(value))
		if err := os.Setenv(key, value); err != nil {
			return false, fmt.Errorf("set env %s: %w", key, err)
		}
	}
	return true, nil
}

func (c Config) DefaultConnection() model.ConnectionConfig {
	template := c.ES.DefaultConnection

	password := template.Password
	if template.PasswordEnv != "" {
		if env := strings.TrimSpace(os.Getenv(template.PasswordEnv)); env != "" {
			password = env
		}
	}

	apiKey := template.APIKey
	if template.APIKeyEnv != "" {
		if env := strings.TrimSpace(os.Getenv(template.APIKeyEnv)); env != "" {
			apiKey = env
		}
	}

	bearer := template.BearerToken
	if template.BearerTokenEnv != "" {
		if env := strings.TrimSpace(os.Getenv(template.BearerTokenEnv)); env != "" {
			bearer = env
		}
	}

	return model.ConnectionConfig{
		Hosts:                 model.NormalizeHosts(template.Hosts),
		Username:              strings.TrimSpace(template.Username),
		Password:              strings.TrimSpace(password),
		APIKey:                strings.TrimSpace(apiKey),
		BearerToken:           strings.TrimSpace(bearer),
		SkipTLSVerify:         template.SkipTLSVerify,
		RequestTimeoutSeconds: template.RequestTimeoutSeconds,
	}
}

type PrometheusConnection struct {
	BaseURL               string
	Username              string
	Password              string
	BearerToken           string
	SkipTLSVerify         bool
	RequestTimeoutSeconds int
}

func (c Config) DefaultPrometheusConnection() PrometheusConnection {
	template := c.Prometheus.DefaultConnection

	password := template.Password
	if template.PasswordEnv != "" {
		if env := strings.TrimSpace(os.Getenv(template.PasswordEnv)); env != "" {
			password = env
		}
	}

	bearer := template.BearerToken
	if template.BearerTokenEnv != "" {
		if env := strings.TrimSpace(os.Getenv(template.BearerTokenEnv)); env != "" {
			bearer = env
		}
	}

	return PrometheusConnection{
		BaseURL:               strings.TrimRight(strings.TrimSpace(template.BaseURL), "/"),
		Username:              strings.TrimSpace(template.Username),
		Password:              strings.TrimSpace(password),
		BearerToken:           strings.TrimSpace(bearer),
		SkipTLSVerify:         template.SkipTLSVerify,
		RequestTimeoutSeconds: template.RequestTimeoutSeconds,
	}
}

func splitList(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func trimMatchingQuotes(value string) string {
	if len(value) < 2 {
		return value
	}
	if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
		return value[1 : len(value)-1]
	}
	return value
}
