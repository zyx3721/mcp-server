package prometheus

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/config"
)

type Client struct{}

type APIResponse struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	Error  string          `json:"error,omitempty"`
}

type QueryData struct {
	ResultType string   `json:"resultType"`
	Result     []Series `json:"result"`
}

type Series struct {
	Metric map[string]string `json:"metric"`
	Value  Sample            `json:"value,omitempty"`
	Values []Sample          `json:"values,omitempty"`
}

type Sample struct {
	Timestamp float64
	Value     string
}

type AlertsData struct {
	Alerts []Alert `json:"alerts"`
}

type Alert struct {
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	State       string            `json:"state"`
	ActiveAt    string            `json:"activeAt"`
	Value       string            `json:"value"`
}

func New() *Client {
	return &Client{}
}

func (c *Client) Query(ctx context.Context, conn config.PrometheusConnection, query string, at time.Time) (*QueryData, error) {
	values := url.Values{}
	values.Set("query", query)
	if !at.IsZero() {
		values.Set("time", formatUnix(at))
	}
	var data QueryData
	if err := c.do(ctx, conn, "/api/v1/query", values, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

func (c *Client) QueryRange(ctx context.Context, conn config.PrometheusConnection, query string, start, end time.Time, step time.Duration) (*QueryData, error) {
	values := url.Values{}
	values.Set("query", query)
	values.Set("start", formatUnix(start))
	values.Set("end", formatUnix(end))
	values.Set("step", fmt.Sprintf("%.0f", step.Seconds()))
	var data QueryData
	if err := c.do(ctx, conn, "/api/v1/query_range", values, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

func (c *Client) LabelValues(ctx context.Context, conn config.PrometheusConnection, label string, matches []string, start, end time.Time) ([]string, error) {
	path := "/api/v1/label/" + url.PathEscape(label) + "/values"
	values := url.Values{}
	for _, match := range matches {
		if strings.TrimSpace(match) != "" {
			values.Add("match[]", strings.TrimSpace(match))
		}
	}
	if !start.IsZero() {
		values.Set("start", formatUnix(start))
	}
	if !end.IsZero() {
		values.Set("end", formatUnix(end))
	}
	var out []string
	if err := c.do(ctx, conn, path, values, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Alerts(ctx context.Context, conn config.PrometheusConnection) ([]Alert, error) {
	var data AlertsData
	if err := c.do(ctx, conn, "/api/v1/alerts", nil, &data); err != nil {
		return nil, err
	}
	return data.Alerts, nil
}

func (c *Client) do(ctx context.Context, conn config.PrometheusConnection, path string, values url.Values, out any) error {
	if strings.TrimSpace(conn.BaseURL) == "" {
		return fmt.Errorf("prometheus base_url is required")
	}
	endpoint := strings.TrimRight(conn.BaseURL, "/") + path
	if len(values) > 0 {
		endpoint += "?" + values.Encode()
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	applyAuth(request, conn)

	response, err := httpClient(conn).Do(request)
	if err != nil {
		return fmt.Errorf("query prometheus %s: %w", path, err)
	}
	defer response.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read prometheus response %s: %w", path, err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("prometheus %s failed: http %d: %s", path, response.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var api APIResponse
	if err := json.Unmarshal(bodyBytes, &api); err != nil {
		return fmt.Errorf("decode prometheus response %s: %w", path, err)
	}
	if api.Status != "success" {
		if api.Error != "" {
			return fmt.Errorf("prometheus %s failed: %s", path, api.Error)
		}
		return fmt.Errorf("prometheus %s failed: status=%s", path, api.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(api.Data, out); err != nil {
		return fmt.Errorf("decode prometheus data %s: %w", path, err)
	}
	return nil
}

func httpClient(conn config.PrometheusConnection) *http.Client {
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

func applyAuth(request *http.Request, conn config.PrometheusConnection) {
	switch {
	case strings.TrimSpace(conn.BearerToken) != "":
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(conn.BearerToken))
	case strings.TrimSpace(conn.Username) != "":
		request.SetBasicAuth(strings.TrimSpace(conn.Username), conn.Password)
	}
}

func formatUnix(t time.Time) string {
	return fmt.Sprintf("%.3f", float64(t.UnixNano())/1e9)
}

func (s *Sample) UnmarshalJSON(raw []byte) error {
	var pair []any
	if err := json.Unmarshal(raw, &pair); err != nil {
		return err
	}
	if len(pair) != 2 {
		return fmt.Errorf("sample must have timestamp and value")
	}
	switch ts := pair[0].(type) {
	case float64:
		s.Timestamp = ts
	default:
		return fmt.Errorf("sample timestamp must be number")
	}
	switch value := pair[1].(type) {
	case string:
		s.Value = value
	default:
		return fmt.Errorf("sample value must be string")
	}
	return nil
}
