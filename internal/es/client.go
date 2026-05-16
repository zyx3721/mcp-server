package es

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/model"
)

type SearchResponse struct {
	Took         int                        `json:"took"`
	TimedOut     bool                       `json:"timed_out"`
	Hits         SearchHits                 `json:"hits"`
	Aggregations map[string]json.RawMessage `json:"aggregations"`
}

type SearchHits struct {
	Total struct {
		Value    int    `json:"value"`
		Relation string `json:"relation"`
	} `json:"total"`
	Hits []SearchHit `json:"hits"`
}

type SearchHit struct {
	Index  string         `json:"_index"`
	ID     string         `json:"_id"`
	Sort   []any          `json:"sort"`
	Source map[string]any `json:"_source"`
}

type IndexInfo struct {
	Health    string `json:"health,omitempty"`
	Status    string `json:"status,omitempty"`
	Index     string `json:"index"`
	UUID      string `json:"uuid,omitempty"`
	Pri       string `json:"pri,omitempty"`
	Rep       string `json:"rep,omitempty"`
	DocsCount string `json:"docs.count,omitempty"`
	StoreSize string `json:"store.size,omitempty"`
}

type Client struct{}

func New() *Client {
	return &Client{}
}

func (c *Client) Search(ctx context.Context, conn model.ConnectionConfig, index string, body any) (*SearchResponse, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	index = normalizeIndex(index)
	var lastErr error
	for _, host := range model.NormalizeHosts(conn.Hosts) {
		resp, err := c.searchHost(ctx, host, conn, index, payload)
		if err == nil {
			return resp, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no elasticsearch hosts configured")
	}
	return nil, lastErr
}

func (c *Client) RawSearch(ctx context.Context, conn model.ConnectionConfig, index string, body any) (map[string]any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	index = normalizeIndex(index)
	var lastErr error
	for _, host := range model.NormalizeHosts(conn.Hosts) {
		resp, err := c.rawSearchHost(ctx, host, conn, index, payload)
		if err == nil {
			return resp, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no elasticsearch hosts configured")
	}
	return nil, lastErr
}

func (c *Client) ListIndices(ctx context.Context, conn model.ConnectionConfig, pattern string) ([]IndexInfo, error) {
	pattern = normalizeIndex(pattern)
	var lastErr error
	for _, host := range model.NormalizeHosts(conn.Hosts) {
		indices, err := c.listIndicesHost(ctx, host, conn, pattern)
		if err == nil {
			return indices, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no elasticsearch hosts configured")
	}
	return nil, lastErr
}

func (c *Client) searchHost(ctx context.Context, host string, conn model.ConnectionConfig, index string, payload []byte) (*SearchResponse, error) {
	decoded, err := c.rawSearchHost(ctx, host, conn, index, payload)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(decoded)
	if err != nil {
		return nil, err
	}
	var response SearchResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("decode response from %s: %w", host, err)
	}
	return &response, nil
}

func (c *Client) rawSearchHost(ctx context.Context, host string, conn model.ConnectionConfig, index string, payload []byte) (map[string]any, error) {
	host = strings.TrimRight(host, "/")
	requestURL := host + "/" + escapeIndexPath(index) + "/_search"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	applyAuth(request, conn)

	response, err := httpClient(conn).Do(request)
	if err != nil {
		return nil, fmt.Errorf("query host %s index %s: %w", host, index, err)
	}
	defer response.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", host, err)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("query host %s index %s failed: %s", host, index, strings.TrimSpace(string(bodyBytes)))
	}

	var decoded map[string]any
	if err := json.Unmarshal(bodyBytes, &decoded); err != nil {
		return nil, fmt.Errorf("decode response from %s: %w", host, err)
	}
	return decoded, nil
}

func (c *Client) listIndicesHost(ctx context.Context, host string, conn model.ConnectionConfig, pattern string) ([]IndexInfo, error) {
	host = strings.TrimRight(host, "/")
	requestURL := host + "/_cat/indices/" + escapeIndexPath(pattern) + "?format=json&h=health,status,index,uuid,pri,rep,docs.count,store.size&s=index"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	applyAuth(request, conn)

	response, err := httpClient(conn).Do(request)
	if err != nil {
		return nil, fmt.Errorf("list indices host %s pattern %s: %w", host, pattern, err)
	}
	defer response.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", host, err)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("list indices host %s pattern %s failed: %s", host, pattern, strings.TrimSpace(string(bodyBytes)))
	}

	var decoded []IndexInfo
	if err := json.Unmarshal(bodyBytes, &decoded); err != nil {
		return nil, fmt.Errorf("decode response from %s: %w", host, err)
	}
	return decoded, nil
}

func httpClient(conn model.ConnectionConfig) *http.Client {
	timeout := 8 * time.Second
	if conn.RequestTimeoutSeconds > 0 {
		timeout = time.Duration(conn.RequestTimeoutSeconds) * time.Second
	}

	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: conn.SkipTLSVerify},
		},
	}
}

func applyAuth(request *http.Request, conn model.ConnectionConfig) {
	switch {
	case strings.TrimSpace(conn.APIKey) != "":
		request.Header.Set("Authorization", "ApiKey "+strings.TrimSpace(conn.APIKey))
	case strings.TrimSpace(conn.BearerToken) != "":
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(conn.BearerToken))
	case strings.TrimSpace(conn.Username) != "":
		request.SetBasicAuth(strings.TrimSpace(conn.Username), conn.Password)
	}
}

func normalizeIndex(index string) string {
	index = strings.TrimSpace(index)
	if index == "" {
		return "*"
	}
	return index
}

func escapeIndexPath(index string) string {
	escaped := url.PathEscape(normalizeIndex(index))
	escaped = strings.ReplaceAll(escaped, "%2A", "*")
	escaped = strings.ReplaceAll(escaped, "%2C", ",")
	return escaped
}
