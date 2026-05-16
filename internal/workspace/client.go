package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/config"
)

type Client struct{}

func New() *Client {
	return &Client{}
}

func (c *Client) Get(ctx context.Context, cfg config.WorkspaceConfig, path string, timeoutSeconds int) (map[string]any, error) {
	return c.do(ctx, cfg, http.MethodGet, path, nil, timeoutSeconds)
}

func (c *Client) Post(ctx context.Context, cfg config.WorkspaceConfig, path string, payload map[string]any, timeoutSeconds int) (map[string]any, error) {
	return c.do(ctx, cfg, http.MethodPost, path, payload, timeoutSeconds)
}

func (c *Client) do(ctx context.Context, cfg config.WorkspaceConfig, method, path string, payload map[string]any, timeoutSeconds int) (map[string]any, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.ControllerURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("workspace controller_url is required")
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}

	request, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	if timeoutSeconds <= 0 {
		timeoutSeconds = cfg.RequestTimeoutSeconds
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}

	response, err := (&http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second}).Do(request)
	if err != nil {
		return nil, fmt.Errorf("workspace controller %s %s: %w", method, path, err)
	}
	defer response.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read workspace controller response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("workspace controller %s %s failed: http %d: %s", method, path, response.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var decoded map[string]any
	if strings.TrimSpace(string(bodyBytes)) == "" {
		return map[string]any{"ok": true}, nil
	}
	if err := json.Unmarshal(bodyBytes, &decoded); err != nil {
		return nil, fmt.Errorf("decode workspace controller response: %w", err)
	}
	return decoded, nil
}
