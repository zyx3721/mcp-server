---
name: mcp-es
description: Use this skill when Hermes Agent, Codex, CherryStudio, or another AI agent needs to query Elasticsearch through the ES MCP server for read-only log diagnosis, EFK troubleshooting, error aggregation, log timeline analysis, ingest health checks, index discovery, and evidence collection. 当需要通过 ES MCP 查询日志、聚合异常、分析服务错误、检查 EFK 采集状态、辅助故障诊断时使用本 Skill。
---

# MCP ES Skill

## Purpose / 使用目标

This skill is used for read-only Elasticsearch log diagnosis through the ES MCP server.

本 Skill 用于指导 Hermes Agent 通过 ES MCP Server 进行只读日志诊断，主要目标是：

* 查询 Elasticsearch 中的服务日志
* 聚合 ERROR / WARN 错误模式
* 分析日志时间线和错误爆发时间
* 判断异常集中在哪些服务、主机、logger 或线程
* 检查 EFK / Fluent Bit / Elasticsearch 日志采集是否正常
* 为后续 Prometheus、RedisDoctor、MySQLDoctor、KafkaDoctor、JVMDoctor 等工具提供证据
* 为故障根因定位、故障复盘、Skill 沉淀提供结构化输入

第一阶段定位：

* 只做诊断
* 只读查询
* 不做生产变更
* 不修改 ES 配置
* 不删除索引
* 不更新 mapping
* 不执行任何服务器命令
* 不把日志证据直接等同于最终根因

ES MCP 是日志侧诊断入口，不是完整根因分析系统。
当日志显示 Redis timeout、MySQL timeout、Kafka error、JVM error、网络异常等现象时，需要继续结合对应专项 MCP / Doctor 工具确认根因。

---

## Critical Rules / 核心规则

* 默认优先使用 `efk_*` tools。
* 只有当索引不是 ECS 风格、字段不明确、或 `efk_*` 工具无法满足查询时，才使用 `es_search`。
* 用户没有明确索引时，必须先调用 `es_list_indices`。
* 用户没有明确服务名时，必须先调用 `efk_service_error_summary`，不要直接查大量原始日志。
* 查询日志时必须明确时间范围。
* 使用宽泛 index wildcard 时必须缩小时间范围。
* 不允许执行或发明 ES 写入、删除、更新、mapping、template、ILM、cluster mutation 类工具。
* 不允许把 ES 日志结果直接判断为最终根因，只能作为证据链的一部分。
* 结果中包含密码、token、cookie、authorization、手机号、身份证、邮箱等敏感信息时，必须总结，不要原样输出。
* 最终回答用户时必须包含查询范围、时间窗口、过滤条件、关键证据、置信度和下一步建议。
* 如果查询结果为空，先怀疑索引、时间范围、字段结构、日志采集状态，而不是直接判断“没有问题”。

---

## Language Rules / 语言规则

Tool names, argument names, protocol examples, JSON fields, and MCP-related terms should remain in English.

工具名、参数名、协议字段、JSON 示例、MCP 专有名词保持英文，例如：

* `es_list_indices`
* `es_search`
* `efk_search_logs`
* `efk_error_patterns`
* `service.name`
* `host.name`
* `log.level`
* `@timestamp`
* `message`

排障分析、根因判断、影响范围、解决建议、最终报告使用中文。

---

## Endpoint / 服务端点

Default HTTP MCP endpoint:

```text
http://127.0.0.1:19080/mcp
```

Health check:

```text
http://127.0.0.1:19080/healthz
```

Start command example on Windows:

```powershell
.\mcp-server-windows-amd64.exe -config .\config.example.json -env .\mcp-server.env -mode http -host 127.0.0.1 -port 19080
```

Expose to other machines only when necessary:

```powershell
.\mcp-server-windows-amd64.exe -config .\config.example.json -env .\mcp-server.env -mode http -host 0.0.0.0 -port 19080
```

Linux production:

```bash
./mcp-server-linux-amd64 -config ./config.example.json -env /etc/mcp/mcp-server.env
```

Production warning:

* `0.0.0.0` mode must not be exposed directly to public network.
* Production access must be protected by firewall, IP whitelist, reverse proxy auth, token auth, VPN, or mTLS.
* Prefer binding to `127.0.0.1` and letting Hermes access it locally.
* If exposed to another host, allow only trusted Hermes Agent hosts.

---

## MCP Protocol Flow

Use JSON-RPC over HTTP `POST /mcp`.

Required headers:

```text
MCP-Protocol-Version: 2025-06-18
Accept: application/json, text/event-stream
Content-Type: application/json
```

Initialize:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "initialize",
  "params": {
    "protocolVersion": "2025-06-18",
    "capabilities": {},
    "clientInfo": {
      "name": "ai-client",
      "version": "1.0.0"
    }
  }
}
```

List tools:

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/list",
  "params": {}
}
```

Call a tool:

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "es_list_indices",
    "arguments": {
      "pattern": "service-logs-*",
      "limit": 100
    }
  }
}
```

---

## Connection Strategy / 连接策略

All tools may support optional `connection`, but production usage must not pass credentials from the AI conversation.

Preferred production mode:

* Store ES connection and credentials on the MCP server in `/etc/mcp/mcp-server.env`.
* Start the MCP server with `-env /etc/mcp/mcp-server.env`.
* Hermes Agent / CherryStudio should connect only to `http://SERVER_IP:19080/mcp`.
* AI tool calls should omit `connection`; the server automatically uses its configured default ES connection.

Server-side env example:

```bash
ES_MCP_HOSTS=http://127.0.0.1:9200
ES_MCP_USERNAME=mcp_logs_reader
ES_MCP_PASSWORD=replace-with-real-password
ES_MCP_INDEX_PATTERN=*
ES_MCP_HTTP_HOST=0.0.0.0
ES_MCP_HTTP_PORT=19080
ES_MCP_REQUEST_TIMEOUT_SECONDS=8
ES_MCP_AUDIT_PATH=/data/mcp/logs/ai-tool-audit.jsonl
```

Correct production tool call:

```json
{
  "name": "es_list_indices",
  "arguments": {
    "pattern": "*",
    "limit": 100
  }
}
```

Debug mode only, local controlled environment:

```json
{
  "connection": {
    "hosts": ["http://127.0.0.1:9200"],
    "username": "mcp_logs_reader",
    "password": "your-password",
    "api_key": "",
    "bearer_token": "",
    "skip_tls_verify": false,
    "request_timeout_seconds": 8
  }
}
```

Rules:

* Prefer read-only ES accounts.
* Prefer MCP server-side env/config over AI-passed credentials.
* Never expose ES secrets in final answers.
* Never store ES credentials in Memory.
* Never write credentials into generated Skills.
* Never ask the user to paste production ES credentials unless absolutely necessary.
* The MCP server should redact common secret fields in returned data and audit logs.

Recommended ES role:

```json
{
  "indices": [
    {
      "names": ["service-logs-*"],
      "privileges": ["read", "view_index_metadata"]
    }
  ]
}
```

Do not use superuser accounts such as `elastic`.

---

## Production Mode / 生产模式

Production mode should use strict defaults:

* ES connection comes from MCP server config or `/etc/mcp/mcp-server.env`.
* AI does not pass `username` or `password`.
* Default index pattern may be `*` because this MCP is intentionally generic.
* AI should call `es_list_indices` before broad searches when the target index is unknown.
* All log queries must include time range.
* All broad wildcard queries must include time range.
* Query size must be clamped.
* Tool calls must be audited.
* Returned logs must be redacted.
* `es_search` is allowed only as fallback or advanced diagnostic tool.

Recommended production restrictions:

```json
{
  "allowed_index_patterns": [
    "service-logs-*",
    "logs-*",
    "filebeat-*"
  ],
  "denied_index_patterns": [
    ".*",
    ".security-*",
    ".kibana*",
    "*secret*",
    "*token*",
    "*password*"
  ],
  "max_time_range_minutes": 120,
  "default_limit": 50,
  "max_limit": 200,
  "max_top_n": 30,
  "request_timeout_seconds": 8
}
```

---

## Debug Mode / 调试模式

Debug mode may allow more flexible behavior:

* Allow `connection` parameter.
* Allow `es_list_indices` with `pattern="*"`.
* Allow broader index discovery.
* Allow `es_search` against non-ECS indices.
* Use only in local, test, or controlled environments.

Debug mode must still be read-only.

---

## Index Strategy / 索引策略

When the user does not know the index:

1. Call `es_list_indices`.
2. Prefer indices whose names match logs, service names, dates, or known logging systems.
3. Narrow with patterns such as:

   * `service-logs-*`
   * `logs-*`
   * `filebeat-*`
   * `app-*`
4. Use the selected index or wildcard in follow-up calls.
5. If multiple candidates exist, choose the safest and most relevant one.

When the user gives a likely index:

1. Use that exact `index`.
2. If zero results and the query seems correct, call `es_list_indices` to verify the real index name.
3. Try a broader wildcard only when reasonable.

Index examples:

```json
{"index": "service-logs-*"}
{"index": "logs-*"}
{"index": "filebeat-*"}
{"index": "app-2026.04.25"}
{"index": "filebeat-*,logs-*"}
```

Avoid using:

```json
{"index": "*"}
```

except for local debug or limited index discovery through `es_list_indices`.

---

## Field Strategy / 字段策略

Use `efk_*` tools when logs follow ECS-style fields:

```text
@timestamp
message
event.original
service.name
host.name
log.level
log.logger
thread.name
process.pid
event.dataset
```

Use `es_search` when:

* Field names are unknown.
* Logs do not use ECS fields.
* `efk_*` tools return zero hits due to field mismatch.
* Aggregations fail because expected fields do not exist.
* The user explicitly asks for a specific ES query shape.
* A sample document needs to be inspected before deciding the correct field names.

When ECS fields are missing, inspect a small sample first.

---

## Tool Selection / 工具选择

For unknown ES layout:

1. `es_list_indices`
2. `es_search` with small size
3. Confirm field names
4. Use `efk_*` only if ECS-style fields exist

For standard application logs:

1. `es_list_indices`
2. `efk_ingest_health`
3. `efk_service_error_summary`
4. `efk_log_timeline`
5. `efk_error_patterns`
6. `efk_search_logs`
7. `efk_log_context`

For user reports "system is slow":

1. `es_list_indices`
2. `efk_ingest_health`
3. `efk_service_error_summary`
4. `efk_log_timeline`
5. `efk_error_patterns`
6. `efk_search_logs`
7. `efk_log_context`
8. Recommend Prometheus / middleware Doctor tools for confirmation

For user gives a service name:

1. `efk_ingest_health`
2. `efk_log_timeline`
3. `efk_error_patterns`
4. `efk_search_logs`
5. `efk_log_context`

For user gives an error keyword:

1. `es_list_indices`
2. `efk_keyword_distribution`
3. `efk_search_logs`
4. `efk_log_context`

For user gives a specific timestamp:

1. `efk_log_timeline`
2. `efk_error_patterns`
3. `efk_search_logs`
4. `efk_log_context`

---

## Tool Reference

### `es_list_indices`

Discover ES indices.

Arguments:

```json
{
  "connection": {},
  "pattern": "service-logs-*",
  "limit": 100
}
```

Returns:

* index name
* health
* status
* primary count
* replica count
* document count
* store size

Use cases:

* Target index is unknown.
* Verify whether an index exists.
* Find real index name when query returns zero hits.
* Discover whether logs are stored in `service-logs-*`, `logs-*`, `filebeat-*`, or another pattern.

Rules:

* In production, prefer narrow patterns.
* Avoid `pattern="*"` unless debugging or explicitly allowed.

---

### `es_search`

Run a read-only Elasticsearch `_search`.

Arguments:

```json
{
  "connection": {},
  "index": "service-logs-*",
  "body": {
    "query": {
      "match_phrase": {
        "message": "timeout"
      }
    },
    "sort": [
      {
        "@timestamp": {
          "order": "desc"
        }
      }
    ],
    "size": 20
  },
  "size": 20
}
```

Safe broad query example:

```json
{
  "index": "service-logs-*",
  "body": {
    "query": {
      "bool": {
        "filter": [
          {
            "range": {
              "@timestamp": {
                "gte": "2026-04-25T10:00:00+08:00",
                "lte": "2026-04-25T10:30:00+08:00"
              }
            }
          }
        ],
        "must": [
          {
            "match_phrase": {
              "message": "Exception"
            }
          }
        ]
      }
    },
    "sort": [
      {
        "@timestamp": {
          "order": "desc"
        }
      }
    ],
    "size": 50
  }
}
```

Use `es_search` when:

* Index schema is unknown.
* Logs are not ECS-style.
* `efk_*` tools fail due to missing fields.
* You need to inspect a sample document.
* You need a fallback query.

Do not use `es_search` as the first choice for standard service logs.

Safety requirements:

* Only `_search` is allowed.
* `size` must be clamped to configured `max_limit`.
* Broad wildcard index must include time filter.
* Avoid heavy aggregations unless necessary.
* Avoid large result windows.
* Avoid scripts and runtime mappings.
* Avoid scroll or long-running searches.
* Keep query time ranges narrow.

---

### `efk_search_logs`

Search ECS-style logs.

Arguments:

```json
{
  "connection": {},
  "index": "service-logs-*",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "service_name": "gateway",
  "host_name": "prod-1",
  "level": "ERROR",
  "keyword": "timeout",
  "logger": "com.demo.RedisClient",
  "thread_name": "http-nio-8080-exec-12",
  "limit": 50
}
```

Supported fields:

```text
@timestamp
service.name
host.name
log.level
log.logger
thread.name
message
event.original
```

Use cases:

* Need concrete log samples.
* Need representative error messages.
* Need to verify whether an error really exists.
* Need to inspect service logs after `efk_error_patterns`.

Rules:

* Always include `start_time` and `end_time`.
* Prefer specifying `service_name` when known.
* Keep `limit` small.
* Do not paste large raw logs into final answers.
* Summarize representative messages.

---

### `efk_error_patterns`

Group ECS-style ERROR / WARN logs into top patterns.

Arguments:

```json
{
  "index": "service-logs-*",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "service_name": "gateway",
  "host_name": "prod-1",
  "levels": ["ERROR", "WARN"],
  "top_n": 10
}
```

Use cases:

* Understand dominant failure types before reading raw logs.
* Identify whether errors are Redis, MySQL, Kafka, JVM, HTTP, Nacos, or business exceptions.
* Determine whether one exception dominates the failure window.
* Extract representative messages for evidence.

Pattern extraction should prefer:

1. Exception class name
2. Known error keyword
3. Normalized message prefix
4. Message with volatile fields removed

Volatile fields include:

* UUID
* trace_id
* span_id
* timestamp
* IP
* port
* number sequences
* object IDs
* request IDs

Recommended interpretation:

* One dominant pattern with high count usually indicates a clear symptom.
* Many unrelated patterns may indicate cascading failure.
* WARN spike without ERROR may still indicate dependency degradation.

---

### `efk_log_timeline`

Aggregate log counts over time.

Arguments:

```json
{
  "index": "service-logs-*",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T11:00:00+08:00",
  "service_name": "gateway",
  "host_name": "prod-1",
  "interval": "1m",
  "group_by": "log.level"
}
```

Allowed `interval`:

```text
1m
5m
15m
30m
1h
```

Allowed `group_by`:

```text
log.level
service.name
host.name
```

Use cases:

* Identify error spike.
* Identify fault onset time.
* Check whether symptoms match user feedback time.
* Determine whether problem is continuous or intermittent.
* Compare services or hosts over the same time range.

Interpretation:

* Sudden ERROR spike after a release may indicate deployment-related issue.
* Gradual WARN increase may indicate resource pressure or dependency degradation.
* Errors isolated to one host may indicate host-level issue.
* Errors across many services may indicate shared dependency issue.

---

### `efk_service_error_summary`

Rank services by ERROR / WARN count.

Arguments:

```json
{
  "index": "service-logs-*",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "levels": ["ERROR", "WARN"],
  "top_n": 10
}
```

Use cases:

* User says "system is slow" but affected service is unknown.
* Need to quickly identify top abnormal services.
* Need to estimate impact scope.
* Need to choose which service to inspect next.

Recommended flow after this tool:

1. Pick the top abnormal service.
2. Call `efk_log_timeline`.
3. Call `efk_error_patterns`.
4. Call `efk_search_logs`.
5. Call `efk_log_context`.

Interpretation:

* One service dominates errors: start from that service.
* Multiple services report same dependency error: suspect shared dependency.
* Gateway and downstream service both report timeout: check trace / dependency metrics next.
* Only gateway reports timeout: check downstream availability and gateway configuration.

---

### `efk_log_context`

Read logs around a center time.

Arguments:

```json
{
  "index": "service-logs-*",
  "service_name": "gateway",
  "host_name": "prod-1",
  "center_time": "2026-04-25T10:03:21.123+08:00",
  "before_seconds": 30,
  "after_seconds": 30,
  "limit": 100,
  "thread_name": "http-nio-8080-exec-12"
}
```

Use cases:

* Inspect logs before and after a representative error.
* Reconstruct a local request sequence.
* Check whether error followed a specific request or dependency call.
* Use `thread_name` as weak correlation when `trace.id` is unavailable.

Rules:

* Use after finding a high-signal log sample.
* Prefer limiting by `thread_name` when available.
* Keep before/after window small.
* Do not treat thread-based correlation as fully reliable in async systems.

---

### `efk_list_dimensions`

List common ECS dimensions in a time window.

Arguments:

```json
{
  "index": "service-logs-*",
  "start_time": "2026-04-25T09:30:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "top_n": 20
}
```

Returns common dimensions such as:

```text
service.name
host.name
log.level
event.dataset
```

Use cases:

* Discover valid service names.
* Discover valid host names.
* Discover which log levels exist.
* Verify whether ECS-style fields exist.
* Avoid passing invalid service or host names.

---

### `efk_keyword_distribution`

Find where a keyword appears most.

Arguments:

```json
{
  "index": "service-logs-*",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "keyword": "RedisCommandTimeoutException",
  "group_by": "service.name",
  "top_n": 10
}
```

Allowed `group_by`:

```text
service.name
host.name
log.logger
```

Use cases:

* User provides only an error keyword.
* Need to know which services are affected by the same error.
* Need to determine whether error is isolated or widespread.
* Need to find top logger producing the error.

Interpretation:

* Keyword concentrated in one service: likely service-local issue or its direct dependency.
* Keyword spread across many services: likely shared dependency issue.
* Keyword concentrated on one host: likely host-level or deployment-level issue.
* Keyword concentrated in one logger: useful for code search.

---

### `efk_ingest_health`

Check latest log time.

Arguments:

```json
{
  "index": "service-logs-*",
  "service_name": "gateway",
  "host_name": "prod-1",
  "max_lag_minutes": 5
}
```

`service_name` and `host_name` are optional.

Use cases:

* Check whether logs are still arriving.
* Confirm whether EFK data is trustworthy.
* Avoid diagnosing based on stale logs.
* Determine whether Fluent Bit / application logging / ES ingestion may be interrupted.

Interpretation:

* `status=ok`: logs are recent enough.
* `status=warning`: logs may be stale; diagnosis confidence should be lowered.
* No recent logs for one service: service may be down, log path changed, Fluent Bit failed, or no traffic.
* No recent logs for all services: suspect EFK pipeline or ES ingestion issue.

---

## Common Diagnostic Playbooks / 常见排障流程

### 用户反馈“系统变慢”

Use when user says:

```text
系统变慢了
接口很慢
用户反馈卡顿
业务响应慢
```

Recommended tool flow:

1. `es_list_indices`
2. `efk_ingest_health`
3. `efk_service_error_summary`
4. `efk_log_timeline`
5. `efk_error_patterns`
6. `efk_search_logs`
7. `efk_log_context`

Analysis logic:

* First confirm whether log ingestion is healthy.
* Then identify which service has abnormal ERROR / WARN count.
* Then identify when the errors started.
* Then identify dominant error patterns.
* Then collect representative logs.
* Then inspect local context around high-signal logs.
* Finally recommend whether to continue with Prometheus, RedisDoctor, MySQLDoctor, KafkaDoctor, JVMDoctor, or trace tools.

Output should include:

* 查询索引
* 查询时间范围
* 异常服务
* 错误趋势
* Top 错误模式
* 代表性日志
* 初步判断
* 置信度
* 下一步建议

---

### 用户反馈“某个服务异常”

Use when user provides service name.

Recommended tool flow:

1. `efk_ingest_health`
2. `efk_log_timeline`
3. `efk_error_patterns`
4. `efk_search_logs`
5. `efk_log_context`

Analysis logic:

* Confirm this service still has recent logs.
* Check whether ERROR / WARN increased in the target window.
* Identify dominant errors.
* Collect representative log samples.
* Inspect context around one representative error.

Do not start with global index scanning if the service is known.

---

### 用户只提供错误关键字

Use when user says:

```text
报 RedisCommandTimeoutException
日志里有 timeout
看到 Connection refused
出现 NullPointerException
```

Recommended tool flow:

1. `es_list_indices`
2. `efk_keyword_distribution`
3. `efk_search_logs`
4. `efk_log_context`
5. `efk_error_patterns` for affected services

Analysis logic:

* Find which services or hosts contain the keyword.
* Determine whether error is isolated or widespread.
* Collect samples.
* Inspect context.
* Recommend next diagnostic tool.

---

### 用户给出具体故障时间

Use when user says:

```text
10:00 左右开始异常
14:05 用户开始反馈
发布后开始报错
```

Recommended tool flow:

1. `efk_ingest_health`
2. `efk_service_error_summary`
3. `efk_log_timeline`
4. `efk_error_patterns`
5. `efk_search_logs`

Analysis logic:

* Query from several minutes before the reported time.
* Check whether errors spike near the reported time.
* Compare before and after the event.
* If the spike starts after release time, recommend checking release records.

---

### `efk_*` returns zero hits

Check in this order:

1. Wrong index: call `es_list_indices`.
2. Wrong time zone or time window: expand time range within configured limits.
3. Non-ECS field names: use `es_search`.
4. Wrong level casing or missing `log.level`: use `es_search`.
5. Query too narrow: remove `service_name`, `host_name`, `keyword`, or `logger`.
6. Ingest pipeline issue: call `efk_ingest_health`.
7. Service may not have traffic or may not be writing logs.

Do not conclude "no issue" only because one query returns zero hits.

---

### Aggregation parse error

Usually means one of these:

* Index lacks expected ECS fields.
* Field is text but not keyword.
* Field name differs from expected schema.
* Query targets wrong index.
* Mapping differs across wildcard indices.

Recommended action:

1. Use `es_search` with small `size`.
2. Inspect sample document fields.
3. Choose field-specific DSL if needed.
4. Use `efk_*` again only after confirming ECS fields exist.

---

## Diagnostic Interpretation Rules / 诊断判断规则

### Redis-related errors

Typical log keywords:

```text
RedisCommandTimeoutException
RedisConnectionFailureException
RedisTimeoutException
io.lettuce.core.RedisCommandTimeoutException
JedisConnectionException
READONLY You can't write against a read only replica
```

If these dominate logs:

* Do not directly conclude Redis is the root cause.
* Treat as Redis-side symptom or Redis access symptom.
* Next check:

  * Redis CPU
  * Redis slowlog
  * Redis commandstats
  * KEYS / SCAN / HGETALL usage
  * Redis connections
  * Redis memory
  * Redis network
  * affected services

Recommended next tool:

```text
RedisDoctor
Prometheus MCP
code_search_mcp
```

---

### MySQL-related errors

Typical log keywords:

```text
SQLTransientConnectionException
Communications link failure
Lock wait timeout exceeded
Deadlock found
Too many connections
Query timeout
DataSource
HikariPool
```

If these dominate logs:

* Check whether issue is connection pool, lock wait, slow SQL, network, or database load.
* Do not judge only from application logs.
* Next check:

  * MySQL connections
  * slow queries
  * lock waits
  * InnoDB status
  * disk IO
  * HikariCP pool metrics
  * affected SQL or mapper

Recommended next tool:

```text
MySQLDoctor
Prometheus MCP
code_search_mcp
```

---

### Kafka-related errors

Typical log keywords:

```text
TimeoutException
NotLeaderOrFollowerException
LEADER_NOT_AVAILABLE
Broker may not be available
NetworkException
CommitFailedException
RebalanceInProgressException
DisconnectException
```

If these dominate logs:

* Check whether issue is broker health, metadata, connection, consumer group, lag, partition, or network.
* Application logs alone are not enough.
* Next check:

  * broker status
  * consumer lag
  * ISR
  * controller / quorum
  * topic partitions
  * producer / consumer config
  * network connectivity

Recommended next tool:

```text
KafkaDoctor
Prometheus MCP
```

---

### JVM-related errors

Typical log keywords:

```text
OutOfMemoryError
GC overhead limit exceeded
Unable to create new native thread
StackOverflowError
Full GC
Metaspace
```

If these dominate logs:

* Check JVM memory, thread count, GC, process restart, system TasksMax, container limit.
* For native thread errors, check OS thread limits and systemd TasksMax.
* Next check:

  * JVM metrics
  * process uptime
  * thread count
  * memory usage
  * GC logs
  * supervisor status
  * container limits

Recommended next tool:

```text
JVMDoctor
HostDoctor
Prometheus MCP
```

---

### HTTP / Feign / Gateway timeout errors

Typical log keywords:

```text
Read timed out
Connection refused
Connection reset
connect timed out
SocketTimeoutException
FeignException
504
502
Broken pipe
```

Interpretation:

* If concentrated in gateway: check downstream services and gateway timeout config.
* If spread across many services: suspect shared dependency or network issue.
* If one downstream service dominates: inspect that service logs and metrics.
* If after release: check release records and code changes.

Recommended next tool:

```text
Trace MCP
Prometheus MCP
release_query_mcp
code_search_mcp
```

---

## Final Answer Format / 最终输出格式

When reporting results to the user, use this structure:

```text
[查询范围]
索引：xxx
时间范围：xxx ~ xxx
过滤条件：service=xxx, host=xxx, level=xxx, keyword=xxx

[数据分析]
说明错误数量、错误趋势、异常服务、爆发时间。

[关键证据]
1. xxx
2. xxx
3. xxx

[根因判断]
基于当前 ES 日志，可以判断到什么程度。
明确说明这是日志侧判断，不要过度下结论。

[置信度]
高 / 中 / 低
或 0.00 ~ 1.00

[下一步建议]
建议继续调用哪些工具，例如 Prometheus、RedisDoctor、MySQLDoctor、KafkaDoctor、JVMDoctor、Trace MCP、Code Search MCP。

[是否需要沉淀 Skill]
如果是典型问题，建议沉淀为子 Skill。
```

Do not output:

* Large raw log blocks
* Secrets
* Full stack traces unless necessary
* Unverified root cause conclusions
* Production change commands
* Restart / delete / modify instructions without user request and human confirmation

---

## Confidence Rules / 置信度规则

High confidence:

* Error spike time matches user feedback time.
* One dominant error pattern exists.
* Affected service is clear.
* Multiple log samples support the same conclusion.
* Context logs align with the suspected issue.
* Other services show related symptoms.

Medium confidence:

* Error pattern exists but affected scope is unclear.
* Logs show symptoms but not the underlying dependency state.
* Need metrics or Doctor tools for confirmation.
* Time correlation is present but not strong.

Low confidence:

* Logs are stale.
* Query returned very few samples.
* Index or field mapping is uncertain.
* Only generic timeout appears.
* No timeline spike.
* Results depend on broad wildcard query.
* Need further data from metrics, trace, release, or code.

---

## Safety Rules / 安全规则

* Only run read-only search tools.
* Do not call or invent ES write, delete, update, mapping, template, ILM, snapshot, or cluster mutation operations.
* Do not expose credentials.
* Do not store secrets into Memory.
* Do not paste sensitive raw logs into final answers.
* Keep time ranges narrow when using broad index patterns.
* Keep result size small.
* Prefer aggregation before raw logs.
* Treat logs as potentially sensitive.
* Summarize evidence instead of dumping raw logs.
* If query scope is too broad, narrow by time, service, host, level, or keyword.
* If index is inferred, say which index was selected and why.
* If results are incomplete or truncated, explicitly state it.

---

## Query Safety Defaults / 查询安全默认值

Recommended defaults:

```text
default_time_range: 30m
max_time_range: 2h
default_limit: 50
max_limit: 200
default_top_n: 10
max_top_n: 30
request_timeout: 8s
```

When using wildcard indices:

* Require time range.
* Prefer `service-logs-*` over `*`.
* Prefer aggregation tools over `es_search`.
* Avoid large `size`.
* Avoid deep aggregations.

---

## Redaction Rules / 脱敏规则

Before presenting logs to the user, redact or summarize:

```text
password
passwd
pwd
token
access_token
refresh_token
authorization
cookie
secret
api_key
apikey
bearer token
phone number
ID card number
email
private key
database connection string
Redis password
MySQL password
ES password
```

Examples:

```text
password=******
Authorization: Bearer ******
access_token=******
```

If the full log contains sensitive data, do not quote it directly. Summarize the error type and evidence instead.

---

## Validation / 验收标准

The ES MCP integration is considered usable when all of the following pass:

1. `healthz` returns healthy status.
2. `initialize` succeeds.
3. `tools/list` returns expected ES MCP tools.
4. `es_list_indices` can discover target log indices.
5. `efk_ingest_health` can verify recent log ingestion.
6. `efk_service_error_summary` can rank services by error count.
7. `efk_log_timeline` can show error trend over time.
8. `efk_error_patterns` can aggregate top error patterns.
9. `efk_search_logs` can return representative log samples.
10. `efk_log_context` can return context around a selected error.
11. Oversized time ranges are rejected or clamped.
12. Oversized result sizes are rejected or clamped.
13. Sensitive fields are redacted.
14. Tool calls are audited.
15. Hermes follows the intended Playbook instead of randomly querying raw logs.

---

## Hermes Usage Guidance / Hermes 使用指导

When integrated into Hermes:

* Put this Skill into the Hermes skills directory.
* Ensure the MCP server is configured in Hermes MCP settings.
* Restart Hermes gateway after changing MCP or Skills.
* Test with a known historical incident.
* Observe whether Hermes chooses `efk_*` tools first.
* Strengthen this Skill if Hermes overuses `es_search`.
* Strengthen this Skill if Hermes skips `efk_ingest_health`.
* Strengthen this Skill if Hermes gives root cause conclusions without enough evidence.

Recommended first test prompt:

```text
通过 ES MCP 查询最近 30 分钟 service-logs-* 中错误最多的服务，只做日志侧分析，不做任何生产变更。
```

Expected behavior:

1. Call `efk_ingest_health`.
2. Call `efk_service_error_summary`.
3. Call `efk_error_patterns`.
4. Optionally call `efk_search_logs`.
5. Return a Chinese diagnostic summary with evidence.

---

## Example Diagnostic Output / 示例诊断输出

```text
[查询范围]
索引：service-logs-*
时间范围：2026-04-25 10:00:00 ~ 2026-04-25 10:30:00
过滤条件：level=ERROR/WARN

[数据分析]
10:02 之后 easewise-gateway 的 ERROR 数量明显升高，异常主要集中在 RedisCommandTimeoutException。错误时间与用户反馈的系统变慢时间基本一致。

[关键证据]
1. easewise-gateway 在该时间窗口内 ERROR 数量最高。
2. Top 错误模式为 RedisCommandTimeoutException。
3. 错误主要集中在 com.xxx.RedisClient 相关 logger。
4. 多个 http-nio 线程出现 Redis timeout。

[根因判断]
从 ES 日志侧看，高概率是 gateway 调用 Redis 出现超时。但日志只能证明业务侧感知到 Redis timeout，不能单独证明 Redis 本身是最终根因。

[置信度]
中高。

[下一步建议]
继续调用 Prometheus / RedisDoctor 查询 Redis CPU、slowlog、commandstats、连接数和内存状态；同时结合代码搜索确认是否存在 KEYS / SCAN / 大 key 查询。
```

---

## Skill Evolution / Skill 迭代规则

When a real incident is resolved:

1. Summarize the incident.
2. Extract confirmed root cause.
3. Extract high-signal log patterns.
4. Record which MCP tools were useful.
5. Record which queries were misleading.
6. Generate a child Skill draft if the case is reusable.
7. Human must review before merging into main Skills.
8. Do not store secrets or raw sensitive logs.

Potential child Skills:

```text
RedisTimeoutLogSkill
MySQLLockWaitLogSkill
KafkaProducerTimeoutLogSkill
JVMOOMLogSkill
GatewayTimeoutLogSkill
NacosConfigErrorLogSkill
```

Each child Skill should include:

* 适用场景
* 典型日志关键字
* 推荐 MCP 查询顺序
* 关键证据
* 易误判点
* 下一步工具
* 解决建议
* 是否需要 Prometheus / Doctor 工具确认

---

## Source Note

This Skill is based on the uploaded MCP ES draft and has been reorganized for Hermes Agent production-style usage. 
