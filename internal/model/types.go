package model

import (
	"fmt"
	"strings"
	"time"
)

type ConnectionConfig struct {
	Hosts                 []string `json:"hosts"`
	Username              string   `json:"username,omitempty"`
	Password              string   `json:"password,omitempty"`
	APIKey                string   `json:"api_key,omitempty"`
	BearerToken           string   `json:"bearer_token,omitempty"`
	SkipTLSVerify         bool     `json:"skip_tls_verify,omitempty"`
	RequestTimeoutSeconds int      `json:"request_timeout_seconds,omitempty"`
}

type LogEntry struct {
	Index      string    `json:"index,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	Service    string    `json:"service_name,omitempty"`
	Host       string    `json:"host_name,omitempty"`
	Level      string    `json:"level,omitempty"`
	Logger     string    `json:"logger,omitempty"`
	ThreadName string    `json:"thread_name,omitempty"`
	Message    string    `json:"message,omitempty"`
}

func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

func Lookup(source map[string]any, path string) any {
	if source == nil {
		return nil
	}

	current := any(source)
	for _, part := range strings.Split(path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current, ok = m[part]
		if !ok {
			return nil
		}
	}
	return current
}

func LookupString(source map[string]any, path string) string {
	value := Lookup(source, path)
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.6f", typed), "000000"), ".")
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func NormalizeHosts(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	seen := make(map[string]struct{}, len(hosts))
	for _, host := range hosts {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		out = append(out, host)
	}
	return out
}
