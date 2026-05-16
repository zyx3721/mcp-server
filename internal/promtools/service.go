package promtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"hitl-diag/mcp/mcp-server/internal/audit"
	"hitl-diag/mcp/mcp-server/internal/config"
	"hitl-diag/mcp/mcp-server/internal/mcp"
	"hitl-diag/mcp/mcp-server/internal/prometheus"
	"hitl-diag/mcp/mcp-server/internal/redact"
)

type Service struct {
	cfg      config.Config
	client   *prometheus.Client
	redactor *redact.Redactor
	auditor  *audit.Auditor
	now      func() time.Time
	counter  atomic.Uint64
}

type ToolError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *ToolError) Error() string {
	return e.Message
}

type connectionInput struct {
	BaseURL               string `json:"base_url"`
	Username              string `json:"username"`
	Password              string `json:"password"`
	BearerToken           string `json:"bearer_token"`
	SkipTLSVerify         bool   `json:"skip_tls_verify"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
}

type profileInput struct {
	Connection *connectionInput `json:"connection"`
	TimeRange  string           `json:"time_range"`
}

type metricSearchInput struct {
	Connection *connectionInput `json:"connection"`
	Keyword    string           `json:"keyword"`
	Limit      int              `json:"limit"`
}

type labelValuesInput struct {
	Connection *connectionInput `json:"connection"`
	Label      string           `json:"label"`
	Match      []string         `json:"match"`
	TimeRange  string           `json:"time_range"`
	StartTime  string           `json:"start_time"`
	EndTime    string           `json:"end_time"`
	Limit      int              `json:"limit"`
}

type queryInput struct {
	Connection *connectionInput `json:"connection"`
	Query      string           `json:"query"`
	StartTime  string           `json:"start_time"`
	EndTime    string           `json:"end_time"`
	TimeRange  string           `json:"time_range"`
	Step       string           `json:"step"`
	GroupBy    []string         `json:"group_by"`
	MaxSeries  int              `json:"max_series"`
	MaxPoints  int              `json:"max_points"`
}

type instantInput struct {
	Connection *connectionInput `json:"connection"`
	Query      string           `json:"query"`
	Time       string           `json:"time"`
	Limit      int              `json:"limit"`
}

type alertsInput struct {
	Connection *connectionInput `json:"connection"`
	State      string           `json:"state"`
	Limit      int              `json:"limit"`
}

func NewService(cfg config.Config, client *prometheus.Client, redactor *redact.Redactor, auditor *audit.Auditor) *Service {
	nowFn := time.Now
	if location, err := time.LoadLocation(cfg.Server.Timezone); err == nil {
		nowFn = func() time.Time {
			return time.Now().In(location)
		}
	}
	return &Service{cfg: cfg, client: client, redactor: redactor, auditor: auditor, now: nowFn}
}

func (s *Service) Definitions() []mcp.ToolDefinition {
	return []mcp.ToolDefinition{
		{
			Name:        "prom_profile",
			Title:       "Prometheus Profile",
			Description: "Detect metric ecosystem and recommended labels before AI chooses PromQL.",
			InputSchema: schema(map[string]any{
				"properties": map[string]any{
					"time_range": stringSchema("Relative time range such as 30m, default 30m"),
				},
			}),
		},
		{
			Name:        "prom_metric_search",
			Title:       "Prometheus Metric Search",
			Description: "Search metric names by keyword so AI does not guess metric names.",
			InputSchema: schema(map[string]any{
				"properties": map[string]any{
					"keyword": stringSchema("Metric keyword, for example redis/mysql/kafka/jvm/cpu"),
					"limit":   intSchema("Maximum metrics to return, default 50"),
				},
				"required": []string{"keyword"},
			}),
		},
		{
			Name:        "prom_label_values",
			Title:       "Prometheus Label Values",
			Description: "List values for a label such as ident, instance, job, service, or namespace.",
			InputSchema: schema(map[string]any{
				"properties": map[string]any{
					"label":      stringSchema("Label name"),
					"match":      arraySchema("Optional Prometheus match[] selectors"),
					"time_range": stringSchema("Relative time range such as 30m"),
					"start_time": stringSchema("RFC3339 start time"),
					"end_time":   stringSchema("RFC3339 end time"),
					"limit":      intSchema("Maximum values to return, default 100"),
				},
				"required": []string{"label"},
			}),
		},
		{
			Name:        "prom_estimate_query",
			Title:       "Prometheus Estimate Query",
			Description: "Estimate series and points before running a range query.",
			InputSchema: querySchema(false),
		},
		{
			Name:        "prom_query_summary",
			Title:       "Prometheus Query Summary",
			Description: "Run query_range and return min/max/avg/p95/last/trend summaries instead of raw points.",
			InputSchema: querySchema(false),
		},
		{
			Name:        "prom_query_raw",
			Title:       "Prometheus Query Raw",
			Description: "Run query_range and return truncated raw series. Use only when summary is insufficient.",
			InputSchema: querySchema(true),
		},
		{
			Name:        "prom_instant_query",
			Title:       "Prometheus Instant Query",
			Description: "Run an instant query for current state or latest values.",
			InputSchema: schema(map[string]any{
				"properties": map[string]any{
					"query": stringSchema("PromQL instant query"),
					"time":  stringSchema("RFC3339 time or now"),
					"limit": intSchema("Maximum series to return, default 50"),
				},
				"required": []string{"query"},
			}),
		},
		{
			Name:        "prom_alerts",
			Title:       "Prometheus Alerts",
			Description: "Return current Prometheus alerts, optionally filtered by state.",
			InputSchema: schema(map[string]any{
				"properties": map[string]any{
					"state": stringSchema("Alert state, for example firing or pending"),
					"limit": intSchema("Maximum alerts to return, default 100"),
				},
			}),
		},
	}
}

func (s *Service) Execute(ctx context.Context, name string, args map[string]any) (map[string]any, bool, error) {
	if args == nil {
		args = map[string]any{}
	}
	queryID := s.newQueryID(name)
	started := s.now()
	redactedRequest := asMap(s.redactor.Any(args))

	var result map[string]any
	var err error
	switch name {
	case "prom_profile":
		result, err = s.handleProfile(ctx, queryID, args)
	case "prom_metric_search":
		result, err = s.handleMetricSearch(ctx, queryID, args)
	case "prom_label_values":
		result, err = s.handleLabelValues(ctx, queryID, args)
	case "prom_estimate_query":
		result, err = s.handleEstimate(ctx, queryID, args)
	case "prom_query_summary":
		result, err = s.handleSummary(ctx, queryID, args)
	case "prom_query_raw":
		result, err = s.handleRaw(ctx, queryID, args)
	case "prom_instant_query":
		result, err = s.handleInstant(ctx, queryID, args)
	case "prom_alerts":
		result, err = s.handleAlerts(ctx, queryID, args)
	default:
		return nil, false, mcp.ErrUnknownTool
	}

	var toolErr *ToolError
	if err != nil && errors.As(err, &toolErr) {
		result = s.errorPayload(name, queryID, toolErr)
		s.audit(name, queryID, started, redactedRequest, auditMeta(result), toolErr.Message, true)
		return result, true, nil
	}
	if err != nil {
		s.audit(name, queryID, started, redactedRequest, map[string]any{"status": "panic"}, err.Error(), true)
		return nil, false, err
	}
	redactedResult := asMap(s.redactor.Any(result))
	s.audit(name, queryID, started, redactedRequest, auditMeta(redactedResult), stringValue(redactedResult["summary"]), false)
	return redactedResult, false, nil
}

func (s *Service) handleProfile(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input profileInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	start, end, _, err := s.resolveRange(input.TimeRange, "", "", "")
	if err != nil {
		return nil, err
	}
	metrics, err := s.client.LabelValues(ctx, conn, "__name__", nil, start, end)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	set := make(map[string]bool, len(metrics))
	for _, metric := range metrics {
		set[metric] = true
	}
	categraf := anyMetric(set, "cpu_usage_idle", "mem_used_percent", "disk_used_percent")
	node := anyMetric(set, "node_cpu_seconds_total", "node_memory_MemAvailable_bytes")
	redis := anyPrefix(set, "redis_")
	mysql := anyPrefix(set, "mysql_")
	kafka := anyPrefix(set, "kafka_") || anyPrefix(set, "kafka_server_")
	jvm := anyPrefix(set, "jvm_") || anyPrefix(set, "process_jvm_")
	process := anyMetric(set, "process_cpu_seconds_total", "namedprocess_namegroup_cpu_seconds_total") || anyPrefix(set, "process_")

	hostMetrics := "unknown"
	hostLabel := "instance"
	if categraf {
		hostMetrics = "categraf"
		hostLabel = "ident"
	} else if node {
		hostMetrics = "node_exporter"
	}

	data := map[string]any{
		"ecosystem": map[string]any{
			"host_metrics":             hostMetrics,
			"host_identity_label":      hostLabel,
			"node_exporter_detected":   node,
			"categraf_detected":        categraf,
			"redis_exporter_detected":  redis,
			"mysql_exporter_detected":  mysql,
			"kafka_exporter_detected":  kafka,
			"jvm_metrics_detected":     jvm,
			"process_metrics_detected": process,
			"metric_count":             len(metrics),
		},
		"recommended_labels": map[string]string{
			"host":   hostLabel,
			"target": "instance",
			"job":    "job",
		},
	}
	return s.okPayload("prom_profile", queryID, "", start, end, 0, data, "Prometheus 指标生态画像已生成。", "low", nil, false), nil
}

func (s *Service) handleMetricSearch(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input metricSearchInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))
	if len(keyword) < 2 {
		return nil, invalid("INVALID_ARGUMENT", "keyword must contain at least 2 characters")
	}
	limit := positiveOrDefault(input.Limit, 50)
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	metrics, err := s.client.LabelValues(ctx, conn, "__name__", nil, time.Time{}, time.Time{})
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	matched := make([]string, 0)
	for _, metric := range metrics {
		if strings.Contains(strings.ToLower(metric), keyword) {
			matched = append(matched, metric)
		}
	}
	sort.Strings(matched)
	truncated := len(matched) > limit
	if truncated {
		matched = matched[:limit]
	}
	data := map[string]any{"keyword": input.Keyword, "metrics": matched, "returned": len(matched)}
	return s.okPayload("prom_metric_search", queryID, "", time.Time{}, time.Time{}, 0, data, fmt.Sprintf("找到 %d 个匹配指标。", len(matched)), "low", nil, truncated), nil
}

func (s *Service) handleLabelValues(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input labelValuesInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	label := strings.TrimSpace(input.Label)
	if label == "" {
		return nil, invalid("INVALID_ARGUMENT", "label is required")
	}
	start, end, _, err := s.resolveRange(input.TimeRange, input.StartTime, input.EndTime, "")
	if err != nil {
		return nil, err
	}
	limit := positiveOrDefault(input.Limit, 100)
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	values, err := s.client.LabelValues(ctx, conn, label, input.Match, start, end)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	sort.Strings(values)
	truncated := len(values) > limit
	if truncated {
		values = values[:limit]
	}
	data := map[string]any{"label": label, "values": values, "returned": len(values)}
	return s.okPayload("prom_label_values", queryID, "", start, end, 0, data, fmt.Sprintf("标签 %s 返回 %d 个值。", label, len(values)), "low", nil, truncated), nil
}

func (s *Service) handleEstimate(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input queryInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, invalid("INVALID_ARGUMENT", "query is required")
	}
	start, end, step, err := s.resolveRange(input.TimeRange, input.StartTime, input.EndTime, input.Step)
	if err != nil {
		return nil, err
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	instant, err := s.client.Query(ctx, conn, query, end)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	series := len(instant.Result)
	points := estimatePoints(series, start, end, step)
	risk, allowed, suggestion := s.risk(series, points, end.Sub(start))
	data := map[string]any{
		"series_count_estimate": series,
		"points_estimate":       points,
		"risk":                  risk,
		"allowed":               allowed,
		"suggestion":            suggestion,
	}
	return s.okPayload("prom_estimate_query", queryID, query, start, end, step, data, suggestion, risk, nil, false), nil
}

func (s *Service) handleSummary(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input queryInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, invalid("INVALID_ARGUMENT", "query is required")
	}
	start, end, step, err := s.resolveRange(input.TimeRange, input.StartTime, input.EndTime, input.Step)
	if err != nil {
		return nil, err
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	response, err := s.client.QueryRange(ctx, conn, query, start, end, step)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	series := summarizeSeries(response.Result)
	points := countPoints(response.Result)
	risk, _, suggestion := s.risk(len(response.Result), points, end.Sub(start))
	data := map[string]any{
		"series_count": len(response.Result),
		"summary":      series,
		"risk":         risk,
		"suggestion":   suggestion,
	}
	truncated := len(response.Result) > s.cfg.Prometheus.QueryLimits.MaxSeries || points > s.cfg.Prometheus.QueryLimits.MaxPoints
	return s.okPayload("prom_query_summary", queryID, query, start, end, step, data, fmt.Sprintf("已返回 %d 条时间序列摘要。", len(series)), risk, nil, truncated), nil
}

func (s *Service) handleRaw(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input queryInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, invalid("INVALID_ARGUMENT", "query is required")
	}
	start, end, step, err := s.resolveRange(input.TimeRange, input.StartTime, input.EndTime, input.Step)
	if err != nil {
		return nil, err
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	response, err := s.client.QueryRange(ctx, conn, query, start, end, step)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	maxSeries := positiveOrDefault(input.MaxSeries, s.cfg.Prometheus.QueryLimits.MaxRawSeries)
	maxPoints := positiveOrDefault(input.MaxPoints, s.cfg.Prometheus.QueryLimits.MaxRawPoints)
	out, truncated := truncateRaw(response.Result, maxSeries, maxPoints)
	data := map[string]any{
		"series_count": len(response.Result),
		"series":       out,
	}
	risk, _, suggestion := s.risk(len(response.Result), countPoints(response.Result), end.Sub(start))
	warnings := []string{"raw 查询仅用于验证趋势点位，默认应优先使用 prom_query_summary。"}
	if truncated {
		warnings = append(warnings, "结果已按 max_series/max_points 截断。")
	}
	return s.okPayload("prom_query_raw", queryID, query, start, end, step, data, suggestion, risk, warnings, truncated), nil
}

func (s *Service) handleInstant(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input instantInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, invalid("INVALID_ARGUMENT", "query is required")
	}
	at, err := parseInstant(input.Time, s.now())
	if err != nil {
		return nil, invalid("TIME_INVALID", err.Error())
	}
	limit := positiveOrDefault(input.Limit, s.cfg.Prometheus.QueryLimits.MaxSeries)
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	response, err := s.client.Query(ctx, conn, query, at)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	values := instantValues(response.Result, limit)
	truncated := len(response.Result) > limit
	data := map[string]any{"series_count": len(response.Result), "result": values}
	return s.okPayload("prom_instant_query", queryID, query, at, at, 0, data, fmt.Sprintf("瞬时查询返回 %d 条序列。", len(values)), "low", nil, truncated), nil
}

func (s *Service) handleAlerts(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input alertsInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	state := strings.ToLower(strings.TrimSpace(input.State))
	limit := positiveOrDefault(input.Limit, 100)
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	alerts, err := s.client.Alerts(ctx, conn)
	if err != nil {
		return nil, retryable("PROM_QUERY_FAILED", err.Error())
	}
	out := make([]map[string]any, 0, len(alerts))
	for _, alert := range alerts {
		if state != "" && strings.ToLower(alert.State) != state {
			continue
		}
		item := map[string]any{
			"state":       alert.State,
			"labels":      alert.Labels,
			"annotations": alert.Annotations,
			"active_at":   alert.ActiveAt,
			"value":       alert.Value,
		}
		if alert.Labels != nil {
			item["alertname"] = alert.Labels["alertname"]
			item["severity"] = alert.Labels["severity"]
			item["instance"] = alert.Labels["instance"]
		}
		out = append(out, item)
	}
	truncated := len(out) > limit
	if truncated {
		out = out[:limit]
	}
	data := map[string]any{"alerts": out, "returned": len(out)}
	return s.okPayload("prom_alerts", queryID, "", time.Time{}, time.Time{}, 0, data, fmt.Sprintf("当前返回 %d 条告警。", len(out)), "low", nil, truncated), nil
}

func (s *Service) connection(override *connectionInput) (config.PrometheusConnection, error) {
	conn := s.cfg.DefaultPrometheusConnection()
	if override != nil {
		if strings.TrimSpace(override.BaseURL) != "" {
			conn.BaseURL = strings.TrimRight(strings.TrimSpace(override.BaseURL), "/")
		}
		if strings.TrimSpace(override.Username) != "" {
			conn.Username = strings.TrimSpace(override.Username)
		}
		if strings.TrimSpace(override.Password) != "" {
			conn.Password = strings.TrimSpace(override.Password)
		}
		if strings.TrimSpace(override.BearerToken) != "" {
			conn.BearerToken = strings.TrimSpace(override.BearerToken)
		}
		if override.RequestTimeoutSeconds > 0 {
			conn.RequestTimeoutSeconds = override.RequestTimeoutSeconds
		}
		conn.SkipTLSVerify = override.SkipTLSVerify || conn.SkipTLSVerify
	}
	if strings.TrimSpace(conn.BaseURL) == "" {
		return config.PrometheusConnection{}, invalid("MISSING_CONNECTION", "prometheus base_url is required")
	}
	if conn.RequestTimeoutSeconds <= 0 {
		conn.RequestTimeoutSeconds = 8
	}
	return conn, nil
}

func (s *Service) resolveRange(relative, startText, endText, stepText string) (time.Time, time.Time, time.Duration, error) {
	end := s.now()
	if strings.TrimSpace(endText) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(endText))
		if err != nil {
			return time.Time{}, time.Time{}, 0, invalid("TIME_INVALID", "end_time must be RFC3339")
		}
		end = parsed
	}
	duration := time.Duration(s.cfg.Prometheus.QueryLimits.DefaultRangeMinutes) * time.Minute
	if strings.TrimSpace(relative) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(relative))
		if err != nil {
			return time.Time{}, time.Time{}, 0, invalid("TIME_INVALID", "time_range must be a duration such as 30m")
		}
		duration = parsed
	}
	start := end.Add(-duration)
	if strings.TrimSpace(startText) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(startText))
		if err != nil {
			return time.Time{}, time.Time{}, 0, invalid("TIME_INVALID", "start_time must be RFC3339")
		}
		start = parsed
	}
	if !start.Before(end) {
		return time.Time{}, time.Time{}, 0, invalid("TIME_INVALID", "start_time must be before end_time")
	}
	if end.Sub(start) > time.Duration(s.cfg.Prometheus.QueryLimits.MaxRangeMinutes)*time.Minute {
		return time.Time{}, time.Time{}, 0, invalid("TIME_RANGE_TOO_LARGE", fmt.Sprintf("range exceeds max_range_minutes=%d", s.cfg.Prometheus.QueryLimits.MaxRangeMinutes))
	}
	step := time.Duration(s.cfg.Prometheus.QueryLimits.DefaultStepSeconds) * time.Second
	if strings.TrimSpace(stepText) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(stepText))
		if err != nil {
			return time.Time{}, time.Time{}, 0, invalid("INVALID_STEP", "step must be a duration such as 30s")
		}
		step = parsed
	}
	minStep := time.Duration(s.cfg.Prometheus.QueryLimits.MinStepSeconds) * time.Second
	if step < minStep {
		step = minStep
	}
	return start, end, step, nil
}

func (s *Service) risk(series, points int, duration time.Duration) (string, bool, string) {
	limits := s.cfg.Prometheus.QueryLimits
	switch {
	case duration > time.Duration(limits.MaxRangeMinutes)*time.Minute:
		return "blocked", false, "查询时间范围超过上限，请缩短范围。"
	case series > limits.MaxSeries || points > limits.MaxPoints:
		return "high", true, "查询规模较大，建议增加 sum by(...) 聚合、增大 step 或缩短时间范围。"
	case series > 20 || points > 300:
		return "medium", true, "可以执行 summary 查询，不建议 raw 返回全部点。"
	default:
		return "low", true, "可以执行 summary 查询。"
	}
}

func (s *Service) okPayload(tool, queryID, query string, start, end time.Time, step time.Duration, data any, summary, risk string, warnings []string, truncated bool) map[string]any {
	payload := map[string]any{
		"status":    "ok",
		"tool":      tool,
		"query_id":  queryID,
		"data":      data,
		"summary":   summary,
		"risk":      risk,
		"warnings":  warnings,
		"truncated": truncated,
	}
	if query != "" {
		payload["query"] = query
	}
	if !start.IsZero() || !end.IsZero() {
		timeRange := map[string]any{
			"start": formatTime(start),
			"end":   formatTime(end),
		}
		if step > 0 {
			timeRange["step"] = step.String()
		}
		payload["time_range"] = timeRange
	}
	return payload
}

func (s *Service) errorPayload(tool, queryID string, err *ToolError) map[string]any {
	return map[string]any{
		"status":     "error",
		"tool":       tool,
		"query_id":   queryID,
		"error_code": err.Code,
		"message":    err.Message,
		"retryable":  err.Retryable,
	}
}

func (s *Service) newQueryID(name string) string {
	id := s.counter.Add(1)
	return fmt.Sprintf("%s-%s-%06d", name, s.now().Format("20060102-150405.000"), id)
}

func (s *Service) audit(tool, queryID string, started time.Time, request, meta map[string]any, message string, isError bool) {
	if s.auditor == nil || !s.auditor.Enabled() {
		return
	}
	status := "ok"
	if isError {
		status = "error"
	}
	_ = s.auditor.Write(audit.Record{
		Tool:         tool,
		QueryID:      queryID,
		DurationMS:   int64(s.now().Sub(started) / time.Millisecond),
		Status:       status,
		Message:      message,
		Request:      request,
		ResponseMeta: meta,
	})
}

func summarizeSeries(series []prometheus.Series) []map[string]any {
	out := make([]map[string]any, 0, len(series))
	for _, item := range series {
		values := numericValues(item.Values)
		if len(values) == 0 {
			out = append(out, map[string]any{"labels": item.Metric, "points": 0})
			continue
		}
		out = append(out, map[string]any{
			"labels": item.Metric,
			"points": len(values),
			"min":    round(min(values)),
			"max":    round(max(values)),
			"avg":    round(avg(values)),
			"p95":    round(percentile(values, 0.95)),
			"last":   round(values[len(values)-1]),
			"trend":  trend(values),
		})
	}
	return out
}

func truncateRaw(series []prometheus.Series, maxSeries, maxPoints int) ([]map[string]any, bool) {
	truncated := false
	if len(series) > maxSeries {
		series = series[:maxSeries]
		truncated = true
	}
	out := make([]map[string]any, 0, len(series))
	for _, item := range series {
		values := item.Values
		if len(values) > maxPoints {
			values = values[:maxPoints]
			truncated = true
		}
		outValues := make([]map[string]any, 0, len(values))
		for _, value := range values {
			outValues = append(outValues, map[string]any{
				"timestamp": time.Unix(0, int64(value.Timestamp*1e9)).Format(time.RFC3339Nano),
				"value":     value.Value,
			})
		}
		out = append(out, map[string]any{"labels": item.Metric, "values": outValues})
	}
	return out, truncated
}

func instantValues(series []prometheus.Series, limit int) []map[string]any {
	if len(series) > limit {
		series = series[:limit]
	}
	out := make([]map[string]any, 0, len(series))
	for _, item := range series {
		out = append(out, map[string]any{
			"labels": item.Metric,
			"value":  item.Value.Value,
			"time":   time.Unix(0, int64(item.Value.Timestamp*1e9)).Format(time.RFC3339Nano),
		})
	}
	return out
}

func countPoints(series []prometheus.Series) int {
	total := 0
	for _, item := range series {
		total += len(item.Values)
	}
	return total
}

func estimatePoints(series int, start, end time.Time, step time.Duration) int {
	if series <= 0 || step <= 0 {
		return 0
	}
	pointsPerSeries := int(math.Ceil(end.Sub(start).Seconds()/step.Seconds())) + 1
	return series * pointsPerSeries
}

func numericValues(samples []prometheus.Sample) []float64 {
	out := make([]float64, 0, len(samples))
	for _, sample := range samples {
		value, err := strconv.ParseFloat(sample.Value, 64)
		if err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
			out = append(out, value)
		}
	}
	return out
}

func min(values []float64) float64 {
	out := values[0]
	for _, value := range values[1:] {
		if value < out {
			out = value
		}
	}
	return out
}

func max(values []float64) float64 {
	out := values[0]
	for _, value := range values[1:] {
		if value > out {
			out = value
		}
	}
	return out
}

func avg(values []float64) float64 {
	sum := 0.0
	for _, value := range values {
		sum += value
	}
	return sum / float64(len(values))
}

func percentile(values []float64, p float64) float64 {
	copied := append([]float64(nil), values...)
	sort.Float64s(copied)
	index := int(math.Ceil(p*float64(len(copied)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(copied) {
		index = len(copied) - 1
	}
	return copied[index]
}

func trend(values []float64) string {
	if len(values) < 3 {
		return "unknown"
	}
	first := avg(values[:maxInt(1, len(values)/3)])
	last := avg(values[len(values)-maxInt(1, len(values)/3):])
	if first == 0 {
		if last > 0 {
			return "up"
		}
		return "stable"
	}
	change := (last - first) / math.Abs(first)
	switch {
	case change > 0.15:
		return "up"
	case change < -0.15:
		return "down"
	default:
		return "stable"
	}
}

func anyMetric(set map[string]bool, names ...string) bool {
	for _, name := range names {
		if set[name] {
			return true
		}
	}
	return false
}

func anyPrefix(set map[string]bool, prefix string) bool {
	for name := range set {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func parseInstant(value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "now") {
		return now, nil
	}
	return time.Parse(time.RFC3339, value)
}

func invalid(code, message string) error {
	return &ToolError{Code: code, Message: message}
}

func retryable(code, message string) error {
	return &ToolError{Code: code, Message: message, Retryable: true}
}

func decode(raw map[string]any, out any) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, out)
}

func asMap(value any) map[string]any {
	if mapped, ok := value.(map[string]any); ok {
		return mapped
	}
	return map[string]any{}
}

func auditMeta(result map[string]any) map[string]any {
	return map[string]any{
		"status":    result["status"],
		"summary":   result["summary"],
		"truncated": result["truncated"],
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

func positiveOrDefault(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func round(value float64) float64 {
	return math.Round(value*1000) / 1000
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func schema(base map[string]any) map[string]any {
	base["type"] = "object"
	properties, _ := base["properties"].(map[string]any)
	if properties == nil {
		properties = map[string]any{}
		base["properties"] = properties
	}
	properties["connection"] = map[string]any{
		"type":        "object",
		"description": "Optional debug-only Prometheus connection override. Production AI calls should omit it.",
		"properties": map[string]any{
			"base_url":                stringSchema("Prometheus or VictoriaMetrics base URL"),
			"username":                stringSchema("Basic Auth username"),
			"password":                stringSchema("Basic Auth password"),
			"bearer_token":            stringSchema("Bearer token"),
			"skip_tls_verify":         map[string]any{"type": "boolean"},
			"request_timeout_seconds": intSchema("Request timeout in seconds"),
		},
	}
	return base
}

func querySchema(raw bool) map[string]any {
	properties := map[string]any{
		"query":      stringSchema("PromQL query"),
		"start_time": stringSchema("RFC3339 start time"),
		"end_time":   stringSchema("RFC3339 end time"),
		"time_range": stringSchema("Relative time range such as 30m; used when start_time/end_time are omitted"),
		"step":       stringSchema("Range query step such as 30s"),
		"group_by":   arraySchema("Optional grouping labels for AI explanation"),
	}
	if raw {
		properties["max_series"] = intSchema("Raw series cap, default max_raw_series")
		properties["max_points"] = intSchema("Raw points per series cap, default max_raw_points")
	}
	return schema(map[string]any{
		"properties": properties,
		"required":   []string{"query"},
	})
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intSchema(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func arraySchema(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "string"},
	}
}
