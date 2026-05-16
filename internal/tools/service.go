package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"hitl-diag/mcp/mcp-server/internal/audit"
	"hitl-diag/mcp/mcp-server/internal/config"
	"hitl-diag/mcp/mcp-server/internal/es"
	"hitl-diag/mcp/mcp-server/internal/fingerprint"
	"hitl-diag/mcp/mcp-server/internal/mcp"
	"hitl-diag/mcp/mcp-server/internal/model"
	"hitl-diag/mcp/mcp-server/internal/redact"
	"hitl-diag/mcp/mcp-server/internal/validate"
)

type Service struct {
	cfg      config.Config
	es       *es.Client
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

type searchLogsInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	Service    string                  `json:"service_name"`
	Host       string                  `json:"host_name"`
	Level      string                  `json:"level"`
	Keyword    string                  `json:"keyword"`
	Logger     string                  `json:"logger"`
	Thread     string                  `json:"thread_name"`
	Limit      int                     `json:"limit"`
}

type errorPatternsInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	Service    string                  `json:"service_name"`
	Host       string                  `json:"host_name"`
	Levels     []string                `json:"levels"`
	TopN       int                     `json:"top_n"`
}

type timelineInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	Service    string                  `json:"service_name"`
	Host       string                  `json:"host_name"`
	Interval   string                  `json:"interval"`
	GroupBy    string                  `json:"group_by"`
}

type contextInput struct {
	Connection    *model.ConnectionConfig `json:"connection"`
	Index         string                  `json:"index"`
	Service       string                  `json:"service_name"`
	Host          string                  `json:"host_name"`
	CenterTime    string                  `json:"center_time"`
	BeforeSeconds int                     `json:"before_seconds"`
	AfterSeconds  int                     `json:"after_seconds"`
	Limit         int                     `json:"limit"`
	Thread        string                  `json:"thread_name"`
}

type serviceSummaryInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	Levels     []string                `json:"levels"`
	TopN       int                     `json:"top_n"`
}

type keywordDistributionInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	Service    string                  `json:"service_name"`
	Host       string                  `json:"host_name"`
	Keyword    string                  `json:"keyword"`
	GroupBy    string                  `json:"group_by"`
	TopN       int                     `json:"top_n"`
}

type ingestHealthInput struct {
	Connection    *model.ConnectionConfig `json:"connection"`
	Index         string                  `json:"index"`
	Service       string                  `json:"service_name"`
	Host          string                  `json:"host_name"`
	MaxLagMinutes int                     `json:"max_lag_minutes"`
}

type listDimensionsInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	StartTime  string                  `json:"start_time"`
	EndTime    string                  `json:"end_time"`
	TopN       int                     `json:"top_n"`
}

type listIndicesInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Pattern    string                  `json:"pattern"`
	Limit      int                     `json:"limit"`
}

type rawSearchInput struct {
	Connection *model.ConnectionConfig `json:"connection"`
	Index      string                  `json:"index"`
	Body       map[string]any          `json:"body"`
	Size       int                     `json:"size"`
}

type topHitsAgg struct {
	Hits struct {
		Hits []es.SearchHit `json:"hits"`
	} `json:"hits"`
}

type metricAgg struct {
	Value         float64 `json:"value"`
	ValueAsString string  `json:"value_as_string"`
}

func NewService(cfg config.Config, esClient *es.Client, redactor *redact.Redactor, auditor *audit.Auditor) *Service {
	nowFn := time.Now
	if location, err := time.LoadLocation(cfg.Server.Timezone); err == nil {
		nowFn = func() time.Time {
			return time.Now().In(location)
		}
	}

	return &Service{
		cfg:      cfg,
		es:       esClient,
		redactor: redactor,
		auditor:  auditor,
		now:      nowFn,
	}
}

func (s *Service) Definitions() []mcp.ToolDefinition {
	return []mcp.ToolDefinition{
		{
			Name:        "es_list_indices",
			Title:       "List ES Indices",
			Description: "List Elasticsearch indices by wildcard pattern so AI can discover the correct index before querying.",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pattern": stringSchema("Index wildcard pattern, for example *, logs-*, service-*"),
					"limit":   intSchema("Maximum indices to return, default 50, max 200"),
				},
			}),
		},
		{
			Name:        "es_search",
			Title:       "Generic ES Search",
			Description: "Run a read-only Elasticsearch _search request against an AI-selected index or wildcard.",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"body": map[string]any{
						"type":        "object",
						"description": "Elasticsearch _search request body. Only read-only _search is executed.",
					},
					"size": intSchema("Optional size override. The server clamps it to max_limit."),
				},
				"required": []string{"body"},
			}),
		},
		{
			Name:        "efk_search_logs",
			Title:       "Search Logs",
			Description: "按受控条件查询原始日志，支持服务、主机、级别、关键字、logger、thread 精准筛选。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time":   stringSchema("RFC3339 开始时间"),
					"end_time":     stringSchema("RFC3339 结束时间"),
					"service_name": stringSchema("服务名"),
					"host_name":    stringSchema("主机名"),
					"level":        stringSchema("日志级别 DEBUG/INFO/WARN/ERROR/FATAL"),
					"keyword":      stringSchema("日志关键字，至少 3 个字符"),
					"logger":       stringSchema("logger 名称"),
					"thread_name":  stringSchema("线程名"),
					"limit":        intSchema("返回条数，默认 50，最大 200"),
				},
				"required": []string{"start_time", "end_time"},
			}),
		},
		{
			Name:        "efk_error_patterns",
			Title:       "Error Patterns",
			Description: "聚合 ERROR/WARN 日志，提取错误模式、样本消息、关联 logger 与线程。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time":   stringSchema("RFC3339 开始时间"),
					"end_time":     stringSchema("RFC3339 结束时间"),
					"service_name": stringSchema("服务名"),
					"host_name":    stringSchema("主机名"),
					"levels": map[string]any{
						"type":        "array",
						"description": "日志级别列表，默认 ERROR/WARN",
						"items":       map[string]any{"type": "string"},
					},
					"top_n": intSchema("返回 Top N 模式，默认 10，最大 30"),
				},
				"required": []string{"start_time", "end_time"},
			}),
		},
		{
			Name:        "efk_log_timeline",
			Title:       "Log Timeline",
			Description: "查看时间窗口内的日志趋势，支持 log.level、service.name、host.name 分组。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time":   stringSchema("RFC3339 开始时间"),
					"end_time":     stringSchema("RFC3339 结束时间"),
					"service_name": stringSchema("服务名"),
					"host_name":    stringSchema("主机名"),
					"interval":     stringSchema("聚合间隔，支持 1m/5m/15m/30m/1h"),
					"group_by":     stringSchema("分组字段，支持 log.level/service.name/host.name"),
				},
				"required": []string{"start_time", "end_time"},
			}),
		},
		{
			Name:        "efk_service_error_summary",
			Title:       "Service Error Summary",
			Description: "按服务聚合异常日志，适合从全局入口快速定位异常服务。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time": stringSchema("RFC3339 开始时间"),
					"end_time":   stringSchema("RFC3339 结束时间"),
					"levels": map[string]any{
						"type":        "array",
						"description": "日志级别列表，默认 ERROR/WARN",
						"items":       map[string]any{"type": "string"},
					},
					"top_n": intSchema("返回 Top N 服务，默认 10，最大 30"),
				},
				"required": []string{"start_time", "end_time"},
			}),
		},
		{
			Name:        "efk_log_context",
			Title:       "Log Context",
			Description: "根据中心时间回看前后上下文，可按线程名缩小范围。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service_name":   stringSchema("服务名"),
					"host_name":      stringSchema("主机名"),
					"center_time":    stringSchema("中心时间 RFC3339/RFC3339Nano"),
					"before_seconds": intSchema("向前回看秒数"),
					"after_seconds":  intSchema("向后回看秒数"),
					"limit":          intSchema("返回条数，默认 100，最大 300"),
					"thread_name":    stringSchema("线程名"),
				},
				"required": []string{"center_time"},
			}),
		},
		{
			Name:        "efk_list_dimensions",
			Title:       "List Dimensions",
			Description: "列出最近时间窗口内常见的服务、主机、级别和事件集。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time": stringSchema("RFC3339 开始时间，留空时取最近默认窗口"),
					"end_time":   stringSchema("RFC3339 结束时间，留空时取当前时间"),
					"top_n":      intSchema("每个维度返回条数，默认 10，最大 30"),
				},
			}),
		},
		{
			Name:        "efk_keyword_distribution",
			Title:       "Keyword Distribution",
			Description: "统计关键字在哪些服务、主机或 logger 中最集中。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"start_time":   stringSchema("RFC3339 开始时间"),
					"end_time":     stringSchema("RFC3339 结束时间"),
					"service_name": stringSchema("服务名"),
					"host_name":    stringSchema("主机名"),
					"keyword":      stringSchema("关键字，至少 3 个字符"),
					"group_by":     stringSchema("分组字段，支持 service.name/host.name/log.logger"),
					"top_n":        intSchema("返回 Top N，默认 10，最大 30"),
				},
				"required": []string{"start_time", "end_time", "keyword"},
			}),
		},
		{
			Name:        "efk_ingest_health",
			Title:       "Ingest Health",
			Description: "检查指定服务或主机的最新日志时间，判断采集是否滞后。",
			InputSchema: schemaWithConnection(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"service_name":    stringSchema("服务名"),
					"host_name":       stringSchema("主机名"),
					"max_lag_minutes": intSchema("最大允许延迟分钟数，默认 5"),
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

	var (
		result  map[string]any
		isError bool
		err     error
	)

	switch name {
	case "es_list_indices":
		result, err = s.handleListIndices(ctx, queryID, args)
	case "es_search":
		result, err = s.handleRawSearch(ctx, queryID, args)
	case "efk_search_logs":
		result, err = s.handleSearchLogs(ctx, queryID, args)
	case "efk_error_patterns":
		result, err = s.handleErrorPatterns(ctx, queryID, args)
	case "efk_log_timeline":
		result, err = s.handleTimeline(ctx, queryID, args)
	case "efk_service_error_summary":
		result, err = s.handleServiceSummary(ctx, queryID, args)
	case "efk_log_context":
		result, err = s.handleLogContext(ctx, queryID, args)
	case "efk_list_dimensions":
		result, err = s.handleListDimensions(ctx, queryID, args)
	case "efk_keyword_distribution":
		result, err = s.handleKeywordDistribution(ctx, queryID, args)
	case "efk_ingest_health":
		result, err = s.handleIngestHealth(ctx, queryID, args)
	default:
		return nil, false, mcp.ErrUnknownTool
	}

	var toolErr *ToolError
	if err != nil && errors.As(err, &toolErr) {
		result = s.errorPayload(name, queryID, toolErr)
		isError = true
		err = nil
	}
	if err != nil {
		s.audit(name, queryID, started, redactedRequest, map[string]any{"status": "panic"}, err.Error(), false)
		return nil, false, err
	}

	if result == nil {
		result = s.errorPayload(name, queryID, &ToolError{
			Code:      "EMPTY_RESULT",
			Message:   "tool produced no result",
			Retryable: false,
		})
		isError = true
	}

	redactedResult := asMap(s.redactor.Any(result))
	s.audit(name, queryID, started, redactedRequest, auditMeta(redactedResult), stringValue(redactedResult["message"]), isError)
	return redactedResult, isError, nil
}

func (s *Service) handleListIndices(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input listIndicesInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	limit, err := validate.Limit(input.Limit, s.cfg.QueryLimits.DefaultLimit, s.cfg.QueryLimits.MaxLimit)
	if err != nil {
		return nil, invalid("LIMIT_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	pattern := s.resolveIndex(input.Pattern)
	indices, err := s.es.ListIndices(ctx, conn, pattern)
	if err != nil {
		return nil, retryable("ES_LIST_INDICES_FAILED", err.Error())
	}
	truncated := len(indices) > limit
	if truncated {
		indices = indices[:limit]
	}

	items := make([]map[string]any, 0, len(indices))
	for _, item := range indices {
		items = append(items, map[string]any{
			"index":      item.Index,
			"health":     item.Health,
			"status":     item.Status,
			"uuid":       item.UUID,
			"pri":        item.Pri,
			"rep":        item.Rep,
			"docs_count": item.DocsCount,
			"store_size": item.StoreSize,
		})
	}

	return map[string]any{
		"status":    "ok",
		"tool":      "es_list_indices",
		"query_id":  queryID,
		"index":     pattern,
		"data":      map[string]any{"indices": items, "returned": len(items)},
		"summary":   fmt.Sprintf("Found %d indices for pattern %q.", len(items), pattern),
		"warnings":  nil,
		"truncated": truncated,
	}, nil
}

func (s *Service) handleRawSearch(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input rawSearchInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	if input.Body == nil {
		return nil, invalid("INVALID_ARGUMENT", "body is required")
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)
	body := cloneMap(input.Body)

	size := input.Size
	if size <= 0 {
		if bodySize, ok := intFromAny(body["size"]); ok {
			size = bodySize
		}
	}
	if size <= 0 {
		size = s.cfg.QueryLimits.DefaultLimit
	}
	if size > s.cfg.QueryLimits.MaxLimit {
		size = s.cfg.QueryLimits.MaxLimit
	}
	body["size"] = size

	response, err := s.es.RawSearch(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	return map[string]any{
		"status":    "ok",
		"tool":      "es_search",
		"query_id":  queryID,
		"index":     index,
		"data":      response,
		"summary":   fmt.Sprintf("Executed _search on index %q with size %d.", index, size),
		"warnings":  nil,
		"truncated": false,
	}, nil
}

func (s *Service) handleSearchLogs(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input searchLogsInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	limit, err := validate.Limit(input.Limit, s.cfg.QueryLimits.DefaultLimit, s.cfg.QueryLimits.MaxLimit)
	if err != nil {
		return nil, invalid("LIMIT_TOO_LARGE", err.Error())
	}
	levels, err := validate.SingleLevel(input.Level)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	keyword, err := validate.Keyword(input.Keyword)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)
	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, levels, keyword, input.Logger, input.Thread)
	filterMeta["index"] = index
	body := map[string]any{
		"track_total_hits": true,
		"size":             limit,
		"sort": []any{
			map[string]any{"@timestamp": map[string]any{"order": "desc"}},
			map[string]any{"_id": map[string]any{"order": "desc"}},
		},
		"_source": []string{
			"@timestamp",
			"service.name",
			"host.name",
			"log.level",
			"log.logger",
			"thread.name",
			"message",
			"event.original",
		},
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	logs := make([]map[string]any, 0, len(response.Hits.Hits))
	for _, hit := range response.Hits.Hits {
		logs = append(logs, logToMap(hitToLogEntry(hit)))
	}

	data := map[string]any{
		"index":      index,
		"total_hits": response.Hits.Total.Value,
		"returned":   len(logs),
		"logs":       logs,
		"truncated":  response.Hits.Total.Value > len(logs),
	}
	return s.okPayload("efk_search_logs", queryID, start, end, filterMeta, data,
		fmt.Sprintf("命中 %d 条日志，本次返回 %d 条。", response.Hits.Total.Value, len(logs)),
		nil,
		response.Hits.Total.Value > len(logs),
	), nil
}

func (s *Service) handleErrorPatterns(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input errorPatternsInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	levels, err := validate.Levels(input.Levels)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	if len(levels) == 0 {
		levels = []string{"ERROR", "WARN"}
	}
	topN, err := validate.Limit(input.TopN, s.cfg.QueryLimits.DefaultTopN, s.cfg.QueryLimits.MaxTopN)
	if err != nil {
		return nil, invalid("TOP_N_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, levels, "", "", "")
	filterMeta["index"] = index
	entries, totalHits, truncated, err := s.scanLogs(ctx, conn, index, filters, s.cfg.QueryLimits.ErrorPatternScanLimit)
	if err != nil {
		return nil, err
	}

	grouped := fingerprint.Group(entries, topN)
	patterns := make([]map[string]any, 0, len(grouped))
	for idx, item := range grouped {
		patterns = append(patterns, map[string]any{
			"rank":            idx + 1,
			"pattern":         item.Pattern,
			"count":           item.Count,
			"first_seen":      model.FormatTime(item.FirstSeen),
			"last_seen":       model.FormatTime(item.LastSeen),
			"sample_message":  item.SampleMessage,
			"related_loggers": item.RelatedLoggers,
			"related_threads": item.RelatedThreads,
		})
	}

	warnings := make([]string, 0, 1)
	if truncated {
		warnings = append(warnings, fmt.Sprintf("错误模式分析只扫描了前 %d 条日志样本，结果可能被截断。", s.cfg.QueryLimits.ErrorPatternScanLimit))
	}

	data := map[string]any{
		"service_name":     strings.TrimSpace(input.Service),
		"total_error_logs": totalHits,
		"scanned_logs":     len(entries),
		"patterns":         patterns,
	}
	return s.okPayload("efk_error_patterns", queryID, start, end, filterMeta, data,
		fmt.Sprintf("共扫描 %d 条异常日志，识别出 %d 类错误模式。", len(entries), len(patterns)),
		warnings,
		truncated,
	), nil
}

func (s *Service) handleTimeline(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input timelineInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	interval, err := validate.Interval(input.Interval)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	groupBy, err := validate.TimelineGroup(input.GroupBy)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, nil, "", "", "")
	filterMeta["index"] = index
	body := map[string]any{
		"size": 0,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
		"aggs": map[string]any{
			"timeline": map[string]any{
				"date_histogram": map[string]any{
					"field":          "@timestamp",
					"fixed_interval": interval,
					"min_doc_count":  0,
					"format":         "strict_date_optional_time",
					"extended_bounds": map[string]any{
						"min": model.FormatTime(start),
						"max": model.FormatTime(end),
					},
				},
				"aggs": map[string]any{
					"groups": map[string]any{
						"terms": map[string]any{
							"field": groupBy,
							"size":  s.cfg.QueryLimits.MaxBucketTerms,
						},
					},
				},
			},
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	var agg struct {
		Buckets []struct {
			KeyAsString string `json:"key_as_string"`
			DocCount    int    `json:"doc_count"`
			Groups      struct {
				Buckets []struct {
					Key      any `json:"key"`
					DocCount int `json:"doc_count"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"buckets"`
	}
	if err := json.Unmarshal(response.Aggregations["timeline"], &agg); err != nil {
		return nil, retryable("AGGREGATION_PARSE_FAILED", err.Error())
	}

	series := make([]map[string]any, 0, len(agg.Buckets))
	errorCounts := make([]int, 0, len(agg.Buckets))
	maxErrorCount := 0
	spikeStart := ""
	for _, bucket := range agg.Buckets {
		item := map[string]any{
			"timestamp": bucket.KeyAsString,
		}
		errorCount := 0
		if groupBy == "log.level" {
			for _, group := range bucket.Groups.Buckets {
				key := bucketKey(group.Key)
				item[key] = group.DocCount
				if key == "ERROR" {
					errorCount = group.DocCount
				}
			}
		} else {
			item["count"] = bucket.DocCount
		}
		if errorCount > maxErrorCount {
			maxErrorCount = errorCount
			spikeStart = bucket.KeyAsString
		}
		errorCounts = append(errorCounts, errorCount)
		series = append(series, item)
	}

	errorSpike := false
	if len(errorCounts) > 0 {
		total := 0
		for _, count := range errorCounts {
			total += count
		}
		avg := float64(total) / float64(len(errorCounts))
		errorSpike = maxErrorCount >= 10 && float64(maxErrorCount) >= avg*3
	}

	summary := map[string]any{
		"error_spike":                errorSpike,
		"max_error_count_per_bucket": maxErrorCount,
	}
	if spikeStart != "" {
		summary["spike_start"] = spikeStart
	}

	data := map[string]any{
		"interval": interval,
		"group_by": groupBy,
		"series":   series,
		"summary":  summary,
	}
	return s.okPayload("efk_log_timeline", queryID, start, end, filterMeta, data,
		fmt.Sprintf("共生成 %d 个时间桶。", len(series)),
		nil,
		false,
	), nil
}

func (s *Service) handleServiceSummary(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input serviceSummaryInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	levels, err := validate.Levels(input.Levels)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	if len(levels) == 0 {
		levels = []string{"ERROR", "WARN"}
	}
	topN, err := validate.Limit(input.TopN, s.cfg.QueryLimits.DefaultTopN, s.cfg.QueryLimits.MaxTopN)
	if err != nil {
		return nil, invalid("TOP_N_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, "", "", levels, "", "", "")
	filterMeta["index"] = index
	body := map[string]any{
		"size": 0,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
		"aggs": map[string]any{
			"services": map[string]any{
				"terms": map[string]any{
					"field": "service.name",
					"size":  topN,
				},
				"aggs": map[string]any{
					"error_docs": map[string]any{
						"filter": map[string]any{
							"term": map[string]any{"log.level": "ERROR"},
						},
						"aggs": map[string]any{
							"sample": map[string]any{
								"top_hits": map[string]any{
									"size": 20,
									"sort": []any{
										map[string]any{"@timestamp": map[string]any{"order": "desc"}},
									},
									"_source": []string{"@timestamp", "service.name", "host.name", "log.level", "log.logger", "thread.name", "message", "event.original"},
								},
							},
						},
					},
					"warn_docs": map[string]any{
						"filter": map[string]any{
							"term": map[string]any{"log.level": "WARN"},
						},
						"aggs": map[string]any{
							"sample": map[string]any{
								"top_hits": map[string]any{
									"size": 20,
									"sort": []any{
										map[string]any{"@timestamp": map[string]any{"order": "desc"}},
									},
									"_source": []string{"@timestamp", "service.name", "host.name", "log.level", "log.logger", "thread.name", "message", "event.original"},
								},
							},
						},
					},
					"first_seen": map[string]any{
						"min": map[string]any{
							"field":  "@timestamp",
							"format": "strict_date_optional_time",
						},
					},
					"last_seen": map[string]any{
						"max": map[string]any{
							"field":  "@timestamp",
							"format": "strict_date_optional_time",
						},
					},
				},
			},
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	var agg struct {
		Buckets []struct {
			Key       string `json:"key"`
			DocCount  int    `json:"doc_count"`
			ErrorDocs struct {
				DocCount int        `json:"doc_count"`
				Sample   topHitsAgg `json:"sample"`
			} `json:"error_docs"`
			WarnDocs struct {
				DocCount int        `json:"doc_count"`
				Sample   topHitsAgg `json:"sample"`
			} `json:"warn_docs"`
			FirstSeen metricAgg `json:"first_seen"`
			LastSeen  metricAgg `json:"last_seen"`
		} `json:"buckets"`
	}
	if err := json.Unmarshal(response.Aggregations["services"], &agg); err != nil {
		return nil, retryable("AGGREGATION_PARSE_FAILED", err.Error())
	}

	services := make([]map[string]any, 0, len(agg.Buckets))
	for _, bucket := range agg.Buckets {
		sampleHits := append([]es.SearchHit{}, bucket.ErrorDocs.Sample.Hits.Hits...)
		sampleHits = append(sampleHits, bucket.WarnDocs.Sample.Hits.Hits...)
		sampleLogs := make([]model.LogEntry, 0, len(sampleHits))
		for _, hit := range sampleHits {
			sampleLogs = append(sampleLogs, hitToLogEntry(hit))
		}
		topPattern := ""
		if grouped := fingerprint.Group(sampleLogs, 1); len(grouped) > 0 {
			topPattern = grouped[0].Pattern
		}

		entry := map[string]any{
			"service_name": bucket.Key,
			"error_count":  bucket.ErrorDocs.DocCount,
			"warn_count":   bucket.WarnDocs.DocCount,
			"top_pattern":  topPattern,
		}
		if bucket.FirstSeen.ValueAsString != "" {
			entry["first_seen"] = bucket.FirstSeen.ValueAsString
		}
		if bucket.LastSeen.ValueAsString != "" {
			entry["last_seen"] = bucket.LastSeen.ValueAsString
		}
		services = append(services, entry)
	}

	data := map[string]any{
		"services": services,
	}
	return s.okPayload("efk_service_error_summary", queryID, start, end, filterMeta, data,
		fmt.Sprintf("共识别 %d 个异常服务。", len(services)),
		nil,
		false,
	), nil
}

func (s *Service) handleLogContext(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input contextInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	center, err := validate.ParseCenterTime(input.CenterTime)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	beforeSeconds := input.BeforeSeconds
	if beforeSeconds <= 0 {
		beforeSeconds = 30
	}
	afterSeconds := input.AfterSeconds
	if afterSeconds <= 0 {
		afterSeconds = 30
	}
	start := center.Add(-time.Duration(beforeSeconds) * time.Second)
	end := center.Add(time.Duration(afterSeconds) * time.Second)
	if end.Sub(start) > time.Duration(s.cfg.QueryLimits.MaxTimeRangeMinutes)*time.Minute {
		return nil, invalid("TIME_RANGE_TOO_LARGE", "context query window exceeds configured maximum")
	}
	limit, err := validate.Limit(input.Limit, s.cfg.QueryLimits.DefaultContextLimit, s.cfg.QueryLimits.MaxContextLimit)
	if err != nil {
		return nil, invalid("LIMIT_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, nil, "", "", input.Thread)
	filterMeta["index"] = index
	body := map[string]any{
		"track_total_hits": true,
		"size":             limit,
		"sort": []any{
			map[string]any{"@timestamp": map[string]any{"order": "asc"}},
			map[string]any{"_id": map[string]any{"order": "asc"}},
		},
		"_source": []string{"@timestamp", "service.name", "host.name", "log.level", "log.logger", "thread.name", "message", "event.original"},
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	logs := make([]map[string]any, 0, len(response.Hits.Hits))
	for _, hit := range response.Hits.Hits {
		logs = append(logs, logToMap(hitToLogEntry(hit)))
	}
	data := map[string]any{
		"center_time": input.CenterTime,
		"returned":    len(logs),
		"logs":        logs,
	}
	return s.okPayload("efk_log_context", queryID, start, end, filterMeta, data,
		fmt.Sprintf("已返回中心时间前后 %d 秒窗口内的 %d 条日志。", beforeSeconds+afterSeconds, len(logs)),
		nil,
		response.Hits.Total.Value > len(logs),
	), nil
}

func (s *Service) handleListDimensions(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input listDimensionsInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}

	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	topN, err := validate.Limit(input.TopN, s.cfg.QueryLimits.DefaultBucketTerms, s.cfg.QueryLimits.MaxBucketTerms)
	if err != nil {
		return nil, invalid("TOP_N_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, "", "", nil, "", "", "")
	filterMeta["index"] = index
	body := map[string]any{
		"size": 0,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
		"aggs": map[string]any{
			"services": termsAgg("service.name", topN),
			"hosts":    termsAgg("host.name", topN),
			"levels":   termsAgg("log.level", topN),
			"datasets": termsAgg("event.dataset", topN),
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}

	data := map[string]any{
		"service_names":  extractBuckets(response.Aggregations["services"]),
		"host_names":     extractBuckets(response.Aggregations["hosts"]),
		"log_levels":     extractBuckets(response.Aggregations["levels"]),
		"event_datasets": extractBuckets(response.Aggregations["datasets"]),
	}
	return s.okPayload("efk_list_dimensions", queryID, start, end, filterMeta, data,
		"已返回最近时间窗口内的常见维度值。",
		nil,
		false,
	), nil
}

func (s *Service) handleKeywordDistribution(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input keywordDistributionInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	start, end, err := validate.ParseTimeRange(input.StartTime, input.EndTime, s.now(), s.cfg.QueryLimits)
	if err != nil {
		return nil, invalid("TIME_RANGE_INVALID", err.Error())
	}
	keyword, err := validate.Keyword(input.Keyword)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	groupBy, err := validate.KeywordGroup(input.GroupBy)
	if err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	topN, err := validate.Limit(input.TopN, s.cfg.QueryLimits.DefaultTopN, s.cfg.QueryLimits.MaxTopN)
	if err != nil {
		return nil, invalid("TOP_N_TOO_LARGE", err.Error())
	}
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)

	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, nil, keyword, "", "")
	filterMeta["index"] = index
	body := map[string]any{
		"size": 0,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
		"aggs": map[string]any{
			"distribution": termsAgg(groupBy, topN),
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}
	data := map[string]any{
		"keyword":  keyword,
		"group_by": groupBy,
		"buckets":  extractBuckets(response.Aggregations["distribution"]),
	}
	return s.okPayload("efk_keyword_distribution", queryID, start, end, filterMeta, data,
		fmt.Sprintf("关键字 %q 的分布统计已生成。", keyword),
		nil,
		false,
	), nil
}

func (s *Service) handleIngestHealth(ctx context.Context, queryID string, raw map[string]any) (map[string]any, error) {
	var input ingestHealthInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	maxLag := input.MaxLagMinutes
	if maxLag <= 0 {
		maxLag = 5
	}
	now := s.now()
	start := now.Add(-time.Duration(s.cfg.QueryLimits.DefaultTimeRangeMinutes) * time.Minute)
	end := now
	conn, err := s.connection(input.Connection)
	if err != nil {
		return nil, err
	}
	index := s.resolveIndex(input.Index)
	filters, filterMeta := buildFilters(start, end, input.Service, input.Host, nil, "", "", "")
	filterMeta["index"] = index
	body := map[string]any{
		"size": 1,
		"sort": []any{
			map[string]any{"@timestamp": map[string]any{"order": "desc"}},
			map[string]any{"_id": map[string]any{"order": "desc"}},
		},
		"_source": []string{"@timestamp", "service.name", "host.name"},
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filters,
			},
		},
	}

	response, err := s.es.Search(ctx, conn, index, body)
	if err != nil {
		return nil, retryable("ES_QUERY_FAILED", err.Error())
	}
	status := "warning"
	suggestion := "日志可能未继续写入，建议检查 Fluent Bit、采集路径和 ES 写入状态。"
	data := map[string]any{
		"index":        index,
		"service_name": strings.TrimSpace(input.Service),
		"host_name":    strings.TrimSpace(input.Host),
		"now":          model.FormatTime(now),
	}
	if len(response.Hits.Hits) > 0 {
		entry := hitToLogEntry(response.Hits.Hits[0])
		lag := int(now.Sub(entry.Timestamp).Seconds())
		status = "ok"
		if lag > maxLag*60 {
			status = "warning"
		}
		data["latest_log_time"] = model.FormatTime(entry.Timestamp)
		data["lag_seconds"] = lag
		data["status"] = status
		if status != "ok" {
			data["suggestion"] = suggestion
		}
	} else {
		data["latest_log_time"] = ""
		data["lag_seconds"] = -1
		data["status"] = "warning"
		data["suggestion"] = suggestion
	}

	summary := "日志采集正常。"
	warnings := []string(nil)
	truncated := false
	if status != "ok" {
		summary = "日志采集存在延迟或没有命中最近日志。"
		warnings = []string{suggestion}
	}
	return s.okPayload("efk_ingest_health", queryID, start, end, filterMeta, data, summary, warnings, truncated), nil
}

func (s *Service) scanLogs(ctx context.Context, conn model.ConnectionConfig, index string, filters []any, maxDocs int) ([]model.LogEntry, int, bool, error) {
	pageSize := s.cfg.QueryLimits.PageSize
	if pageSize > maxDocs {
		pageSize = maxDocs
	}

	entries := make([]model.LogEntry, 0, min(maxDocs, pageSize))
	searchAfter := []any(nil)
	totalHits := 0

	for len(entries) < maxDocs {
		size := min(pageSize, maxDocs-len(entries))
		body := map[string]any{
			"track_total_hits": true,
			"size":             size,
			"sort": []any{
				map[string]any{"@timestamp": map[string]any{"order": "asc"}},
				map[string]any{"_id": map[string]any{"order": "asc"}},
			},
			"_source": []string{"@timestamp", "service.name", "host.name", "log.level", "log.logger", "thread.name", "message", "event.original"},
			"query": map[string]any{
				"bool": map[string]any{
					"filter": filters,
				},
			},
		}
		if len(searchAfter) > 0 {
			body["search_after"] = searchAfter
		}

		response, err := s.es.Search(ctx, conn, index, body)
		if err != nil {
			return nil, 0, false, retryable("ES_QUERY_FAILED", err.Error())
		}
		totalHits = response.Hits.Total.Value
		if len(response.Hits.Hits) == 0 {
			break
		}

		for _, hit := range response.Hits.Hits {
			entries = append(entries, hitToLogEntry(hit))
		}
		searchAfter = response.Hits.Hits[len(response.Hits.Hits)-1].Sort
		if len(response.Hits.Hits) < size {
			break
		}
	}
	return entries, totalHits, totalHits > len(entries), nil
}

func (s *Service) connection(override *model.ConnectionConfig) (model.ConnectionConfig, error) {
	conn := s.cfg.DefaultConnection()
	if override != nil {
		if len(override.Hosts) > 0 {
			conn.Hosts = model.NormalizeHosts(override.Hosts)
		}
		if strings.TrimSpace(override.Username) != "" {
			conn.Username = strings.TrimSpace(override.Username)
		}
		if strings.TrimSpace(override.Password) != "" {
			conn.Password = strings.TrimSpace(override.Password)
		}
		if strings.TrimSpace(override.APIKey) != "" {
			conn.APIKey = strings.TrimSpace(override.APIKey)
		}
		if strings.TrimSpace(override.BearerToken) != "" {
			conn.BearerToken = strings.TrimSpace(override.BearerToken)
		}
		if override.RequestTimeoutSeconds > 0 {
			conn.RequestTimeoutSeconds = override.RequestTimeoutSeconds
		}
		conn.SkipTLSVerify = override.SkipTLSVerify || conn.SkipTLSVerify
	}

	conn.Hosts = model.NormalizeHosts(conn.Hosts)
	if len(conn.Hosts) == 0 {
		return model.ConnectionConfig{}, invalid("MISSING_CONNECTION", "elasticsearch hosts are required")
	}
	if conn.RequestTimeoutSeconds <= 0 {
		conn.RequestTimeoutSeconds = 8
	}
	return conn, nil
}

func (s *Service) resolveIndex(index string) string {
	index = strings.TrimSpace(index)
	if index != "" {
		return index
	}
	index = strings.TrimSpace(s.cfg.ES.IndexPattern)
	if index != "" {
		return index
	}
	return "*"
}

func (s *Service) okPayload(tool, queryID string, start, end time.Time, filters map[string]any, data any, summary string, warnings []string, truncated bool) map[string]any {
	return map[string]any{
		"status":   "ok",
		"tool":     tool,
		"query_id": queryID,
		"time_range": map[string]any{
			"start": model.FormatTime(start),
			"end":   model.FormatTime(end),
		},
		"filters":   filters,
		"data":      data,
		"summary":   summary,
		"warnings":  warnings,
		"truncated": truncated,
	}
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

func (s *Service) audit(tool, queryID string, started time.Time, request map[string]any, responseMeta map[string]any, message string, isError bool) {
	if s.auditor == nil || !s.auditor.Enabled() {
		return
	}
	status := "ok"
	errorCode := ""
	if isError {
		status = "error"
		errorCode = stringValue(responseMeta["error_code"])
	}
	_ = s.auditor.Write(audit.Record{
		Tool:       tool,
		QueryID:    queryID,
		DurationMS: time.Since(started).Milliseconds(),
		Status:     status,
		ErrorCode:  errorCode,
		Retryable:  boolValue(responseMeta["retryable"]),
		Message:    message,
		Request:    request,
		ResponseMeta: map[string]any{
			"summary":   responseMeta["summary"],
			"returned":  responseMeta["returned"],
			"truncated": responseMeta["truncated"],
			"status":    responseMeta["status"],
		},
	})
}

func buildFilters(start, end time.Time, service, host string, levels []string, keyword, logger, thread string) ([]any, map[string]any) {
	filters := []any{
		map[string]any{
			"range": map[string]any{
				"@timestamp": map[string]any{
					"gte":    model.FormatTime(start),
					"lte":    model.FormatTime(end),
					"format": "strict_date_optional_time",
				},
			},
		},
	}
	meta := map[string]any{}

	if service = strings.TrimSpace(service); service != "" {
		filters = append(filters, exactTerm("service.name", service))
		meta["service.name"] = service
	}
	if host = strings.TrimSpace(host); host != "" {
		filters = append(filters, exactTerm("host.name", host))
		meta["host.name"] = host
	}
	if len(levels) > 0 {
		filters = append(filters, map[string]any{"terms": map[string]any{"log.level": levels}})
		meta["log.level"] = levels
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		filters = append(filters, map[string]any{
			"bool": map[string]any{
				"should": []any{
					map[string]any{"match_phrase": map[string]any{"message": keyword}},
					map[string]any{"match_phrase": map[string]any{"event.original": keyword}},
				},
				"minimum_should_match": 1,
			},
		})
		meta["keyword"] = keyword
	}
	if logger = strings.TrimSpace(logger); logger != "" {
		filters = append(filters, exactTerm("log.logger", logger))
		meta["log.logger"] = logger
	}
	if thread = strings.TrimSpace(thread); thread != "" {
		filters = append(filters, exactTerm("thread.name", thread))
		meta["thread.name"] = thread
	}
	return filters, meta
}

func exactTerm(field, value string) map[string]any {
	return map[string]any{"term": map[string]any{field: value}}
}

func termsAgg(field string, size int) map[string]any {
	return map[string]any{
		"terms": map[string]any{
			"field": field,
			"size":  size,
		},
	}
}

func extractBuckets(raw json.RawMessage) []map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var parsed struct {
		Buckets []struct {
			Key      any `json:"key"`
			DocCount int `json:"doc_count"`
		} `json:"buckets"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(parsed.Buckets))
	for _, bucket := range parsed.Buckets {
		out = append(out, map[string]any{
			"key":   bucketKey(bucket.Key),
			"count": bucket.DocCount,
		})
	}
	return out
}

func bucketKey(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func hitToLogEntry(hit es.SearchHit) model.LogEntry {
	entry := model.LogEntry{
		Index:      hit.Index,
		Service:    model.LookupString(hit.Source, "service.name"),
		Host:       model.LookupString(hit.Source, "host.name"),
		Level:      model.LookupString(hit.Source, "log.level"),
		Logger:     model.LookupString(hit.Source, "log.logger"),
		ThreadName: model.LookupString(hit.Source, "thread.name"),
		Message:    firstNonEmpty(model.LookupString(hit.Source, "message"), model.LookupString(hit.Source, "event.original")),
	}
	entry.Timestamp = parseTimestamp(model.Lookup(hit.Source, "@timestamp"))
	return entry
}

func logToMap(entry model.LogEntry) map[string]any {
	return map[string]any{
		"index":        entry.Index,
		"timestamp":    model.FormatTime(entry.Timestamp),
		"service_name": entry.Service,
		"host_name":    entry.Host,
		"level":        entry.Level,
		"logger":       entry.Logger,
		"thread_name":  entry.ThreadName,
		"message":      entry.Message,
	}
}

func parseTimestamp(value any) time.Time {
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return time.Time{}
		}
		if ts, err := time.Parse(time.RFC3339Nano, typed); err == nil {
			return ts
		}
		if ts, err := time.Parse(time.RFC3339, typed); err == nil {
			return ts
		}
	case float64:
		return time.UnixMilli(int64(typed))
	}
	return time.Time{}
}

func decode(raw map[string]any, target any) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func schemaWithConnection(schema map[string]any) map[string]any {
	properties, _ := schema["properties"].(map[string]any)
	if properties == nil {
		properties = map[string]any{}
	}
	properties["connection"] = connectionSchema()
	properties["index"] = stringSchema("Index or wildcard pattern to query, for example *, logs-*, service-logs-*")
	schema["properties"] = properties
	return schema
}

func connectionSchema() map[string]any {
	return map[string]any{
		"type":        "object",
		"description": "可选的 ES 连接覆盖配置；未传时使用服务端默认配置。",
		"properties": map[string]any{
			"hosts": map[string]any{
				"type":        "array",
				"description": "ES 地址列表，例如 [\"http://127.0.0.1:9200\"]",
				"items":       map[string]any{"type": "string"},
			},
			"username":                stringSchema("Basic Auth 用户名"),
			"password":                stringSchema("Basic Auth 密码"),
			"api_key":                 stringSchema("ES ApiKey"),
			"bearer_token":            stringSchema("ES Bearer Token"),
			"skip_tls_verify":         map[string]any{"type": "boolean", "description": "是否跳过 TLS 校验"},
			"request_timeout_seconds": intSchema("请求超时时间秒数"),
		},
	}
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intSchema(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func invalid(code, message string) error {
	return &ToolError{Code: code, Message: message}
}

func retryable(code, message string) error {
	return &ToolError{Code: code, Message: message, Retryable: true}
}

func auditMeta(result map[string]any) map[string]any {
	meta := map[string]any{
		"status":     result["status"],
		"summary":    result["summary"],
		"truncated":  result["truncated"],
		"error_code": result["error_code"],
		"retryable":  result["retryable"],
	}
	if data, ok := result["data"].(map[string]any); ok {
		if returned, ok := data["returned"]; ok {
			meta["returned"] = returned
		}
		if returned, ok := data["total_hits"]; ok {
			meta["returned"] = returned
		}
	}
	return meta
}

func asMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	mapped, ok := value.(map[string]any)
	if ok {
		return mapped
	}
	return map[string]any{}
}

func cloneMap(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func intFromAny(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	default:
		return 0, false
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func boolValue(value any) bool {
	typed, ok := value.(bool)
	return ok && typed
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
