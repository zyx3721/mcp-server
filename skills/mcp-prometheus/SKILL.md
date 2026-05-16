---
name: mcp-prometheus
description: Use this skill when Hermes Agent, Codex, CherryStudio, or another AI agent needs to query Prometheus or VictoriaMetrics through the unified MCP server for read-only metric diagnosis, metric discovery, safe PromQL estimation, Summary First range queries, raw timeseries sampling, current alerts, and metric-side evidence collection. 当需要通过 MCP Server 查询 Prometheus/VictoriaMetrics 指标、发现指标名和标签、评估 PromQL 风险、分析主机/中间件/服务指标趋势时使用本 Skill。
---

# MCP Prometheus Skill

## Purpose / 使用目标

This skill is used for read-only Prometheus / VictoriaMetrics metric diagnosis through MCP tools.

本 Skill 用于指导 Hermes Agent 通过 Prometheus MCP 工具进行只读指标诊断，主要目标是：

* 发现当前 Prometheus / VictoriaMetrics 中有哪些指标。
* 判断指标生态：Categraf、node_exporter、Redis exporter、MySQL exporter、Kafka exporter、JVM metrics、应用指标。
* 在执行 PromQL 前评估查询规模和风险。
* 默认返回摘要统计：`min`、`max`、`avg`、`p95`、`last`、`trend`。
* 必要时返回受限 raw timeseries。
* 支撑主机、Redis、MySQL、Kafka、JVM、服务进程等场景的指标侧诊断。
* 为 ES 日志、Trace、Doctor 工具、代码分析提供指标侧证据。

Prometheus MCP 是指标侧证据入口，不是最终根因判断器。

---

## Critical Rules / 核心规则

* 默认遵循 **Summary First**。
* 不要一上来执行复杂 PromQL。
* 不要一上来调用 `prom_query_raw`。
* 不确定指标生态时，必须先调用 `prom_profile`。
* 不确定指标名时，先调用 `prom_metric_search`。
* 不确定主机、实例、job、service 标签时，先调用 `prom_label_values`。
* 宽泛 PromQL 或不确定基数时，先调用 `prom_estimate_query`。
* 默认使用 `prom_query_summary` 做指标分析。
* 只有 summary 不足以判断、需要核对短时间波动或画趋势点时，才调用 `prom_query_raw`。
* 高基数查询必须先降基数，例如使用 `sum by (...)`、`avg by (...)`、`max by (...)`。
* 指标异常只能作为证据链的一部分，不能单独判定最终根因。
* 不要修改 Prometheus 配置。
* 不要修改告警规则。
* 不要删除数据。
* 不要执行远程命令。
* 不要把 Prometheus 账号、密码、token 写入 Memory、Skill、诊断报告或最终回答。

---

## Connection / 连接方式

Hermes / CherryStudio 只连接统一 MCP Server：

```text
http://SERVER_IP:19080/mcp
```

生产环境中，Prometheus / VictoriaMetrics 地址和认证信息由 MCP Server 服务端配置或环境变量管理。

AI 调用工具时默认不要传 `connection`。

服务端 env 示例：

```bash
MCP_SERVER_ENABLE_PROMETHEUS=true
PROM_MCP_BASE_URL=http://127.0.0.1:9090
PROM_MCP_USERNAME=prometheus_reader
PROM_MCP_PASSWORD=replace-with-real-prometheus-password
PROM_MCP_SKIP_TLS_VERIFY=false
PROM_MCP_REQUEST_TIMEOUT_SECONDS=8
PROM_MCP_MAX_RANGE_MINUTES=360
PROM_MCP_MAX_SERIES=50
PROM_MCP_MAX_POINTS=600
```

Credential rules:

* Hermes 不应读取 Prometheus 凭据文件。
* Hermes 不应在 tool arguments 中传 Prometheus 账号密码，除非处于临时调试场景且用户明确提供。
* 生产模式下，Prometheus connection 由 MCP Server 管理。
* 当前推荐认证方式是 username/password Basic Auth，即服务端配置 `PROM_MCP_USERNAME` 和 `PROM_MCP_PASSWORD`。
* 如果 MCP 返回认证失败，应提示检查 MCP Server 配置和凭据，而不是要求用户在对话中提供密码。

---

## Summary First / 查询铁律

默认调用顺序：

1. `prom_profile`
2. `prom_metric_search` 或 `prom_label_values`
3. `prom_estimate_query`
4. `prom_query_summary`
5. 必要时才调用 `prom_query_raw`

查询原则：

* 先识别指标生态。
* 再确认标签体系。
* 再评估 PromQL 查询规模。
* 默认返回 summary。
* raw 结果必须截断。
* 查询结果必须说明时间窗口、PromQL、摘要、风险和置信度。

默认防护参数：

```text
max_range = 6h
max_series = 50
max_points = 600
default_range = 30m
default_step = 30s
```

风险判断：

```text
low: series <= 20 且 points <= 300
medium: series <= 50 且 points <= 600
high: series > 50 或 points > 600
blocked: range > 6h 或明显高风险查询
```

当 `risk=high` 时，必须先降基数。

当 `risk=blocked` 时，不要继续执行 summary/raw 查询。

---

## Label Rules / 标签规则

先用 `prom_profile` 判断标签生态。

常见规则：

* Categraf 主机指标通常用 `ident`。
* node_exporter 主机指标通常用 `instance`。
* Prometheus target 通常用 `instance`。
* exporter 分类通常可以先看 `job`。
* 应用服务可能使用 `service`、`application`、`app`、`name`。
* 不要凭空编造 `instance`、`ident`、`job`、`service`。

如果不确定主机名、实例名或 job：

```json
{
  "name": "prom_label_values",
  "arguments": {
    "label": "instance",
    "match": ["up"],
    "time_range": "30m",
    "limit": 100
  }
}
```

如果 Categraf 已被识别为主机指标生态，主机类查询优先用 `ident`。

如果 node_exporter 已被识别为主机指标生态，主机类查询优先用 `instance`。

---

## Tool Selection / 工具选择

### Unknown metric ecosystem / 不确定指标体系

1. `prom_profile`
2. `prom_metric_search`
3. `prom_label_values`
4. `prom_estimate_query`
5. `prom_query_summary`

### Known PromQL / 用户已经给出 PromQL

1. `prom_estimate_query`
2. `prom_query_summary`
3. 必要时 `prom_query_raw`

### User reports "system is slow" / 用户反馈系统变慢

1. `prom_profile`
2. `prom_alerts`
3. `prom_metric_search` for `cpu` / `mem` / `load` if needed
4. `prom_label_values` for host label values
5. `prom_estimate_query`
6. `prom_query_summary`
7. 结合 ES 日志或 Trace 继续确认

### ES MCP found Redis timeout / ES 发现 Redis timeout

1. `prom_metric_search` with `redis`
2. `prom_label_values` for `instance` or `job`
3. `prom_query_summary` for Redis up / ops / clients / memory / slowlog
4. 必要时 `prom_query_raw`
5. 建议结合 RedisDoctor / commandstats / slowlog / code search

### ES MCP found MySQL timeout / ES 发现 MySQL timeout

1. `prom_metric_search` with `mysql`
2. `prom_label_values` for MySQL instance
3. `prom_query_summary` for connections / threads_running / slow queries / lock waits
4. 建议结合 MySQLDoctor / slow log / lock wait 继续确认

### Kafka abnormal / Kafka 业务异常

1. `prom_metric_search` with `kafka`
2. `prom_label_values` for `job` and `instance`
3. `prom_query_summary` for consumer lag / broker up / under replicated partitions
4. 建议结合 KafkaDoctor 继续确认 broker、topic、consumer group

---

## Tool Reference / 工具说明

### `prom_profile`

Purpose: identify metric ecosystem and recommended labels.

用途：识别当前 Prometheus 指标生态和推荐标签。

Arguments:

```json
{
  "time_range": "30m"
}
```

Return focus:

* `ecosystem.host_metrics`
* `ecosystem.host_identity_label`
* `ecosystem.categraf_detected`
* `ecosystem.node_exporter_detected`
* `ecosystem.redis_exporter_detected`
* `ecosystem.mysql_exporter_detected`
* `ecosystem.kafka_exporter_detected`
* `ecosystem.jvm_metrics_detected`
* `recommended_labels`

AI rules:

* 用户没有明确指标体系时，必须先调用它。
* 后续主机类 PromQL 应根据 `host_identity_label` 选择 `ident` 或 `instance`。
* 如果没有识别到对应 exporter，不要继续编造该类指标名。

---

### `prom_metric_search`

Purpose: search metric names by keyword.

用途：按关键字搜索指标名。

Arguments:

```json
{
  "keyword": "redis",
  "limit": 50
}
```

AI rules:

* 不知道准确指标名时先调用它。
* `keyword` 不要太短。
* 推荐关键字：`redis`、`mysql`、`kafka`、`jvm`、`cpu`、`memory`、`load`、`disk`、`http`、`process`。
* 先搜索指标，再构造 PromQL。

---

### `prom_label_values`

Purpose: list values for a label.

用途：查询某个标签有哪些值。

Arguments:

```json
{
  "label": "ident",
  "match": ["cpu_usage_idle"],
  "time_range": "30m",
  "limit": 100
}
```

Alternative absolute time:

```json
{
  "label": "instance",
  "match": ["up"],
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "limit": 100
}
```

AI rules:

* 不确定主机、实例、job、service 时先查 label values。
* 不要凭空编造标签值。
* 查询主机指标时优先结合 `prom_profile` 的 `host_identity_label`。

---

### `prom_estimate_query`

Purpose: estimate range query size before execution.

用途：执行 range query 前评估查询规模和风险。

Arguments:

```json
{
  "query": "rate(node_cpu_seconds_total[5m])",
  "time_range": "30m",
  "step": "30s"
}
```

Return focus:

* `series_count_estimate`
* `points_estimate`
* `risk`
* `allowed`
* `suggestion`

AI rules:

* 宽泛 PromQL 或不确定基数时，先 estimate。
* `risk=high` 时，先改写 PromQL 或缩小标签范围。
* `risk=blocked` 时不要继续执行 summary/raw。
* 高基数查询优先改为 `sum by (...)`、`avg by (...)`、`max by (...)`。

Example bad query:

```promql
rate(http_requests_total[5m])
```

Example better query:

```promql
sum by (service) (rate(http_requests_total[5m]))
```

---

### `prom_query_summary`

Purpose: main metric query tool. Return summary, not full raw points.

用途：主力查询工具，返回摘要统计，不返回全量点位。

Arguments:

```json
{
  "query": "100 - avg by (ident) (cpu_usage_idle)",
  "time_range": "30m",
  "step": "30s",
  "group_by": ["ident"]
}
```

Absolute time example:

```json
{
  "query": "up",
  "start_time": "2026-04-25T10:00:00+08:00",
  "end_time": "2026-04-25T10:30:00+08:00",
  "step": "30s"
}
```

Summary fields:

* `min`
* `max`
* `avg`
* `p95`
* `last`
* `trend`
* `points`
* `labels`

AI rules:

* 默认使用此工具做指标分析。
* 输出给用户时解释趋势和异常，不要贴大量点位。
* 如果结果为空，先怀疑指标名、标签名、时间范围、exporter 未接入或 PromQL 不适配。
* 不要因为一次空结果就判断“系统正常”。

---

### `prom_query_raw`

Purpose: return limited raw timeseries.

用途：返回受限 raw timeseries。

Arguments:

```json
{
  "query": "up",
  "time_range": "5m",
  "step": "30s",
  "max_series": 10,
  "max_points": 120
}
```

AI rules:

* 只有在需要画趋势点、核对某个时间点、或 summary 不足时才调用。
* 必须限制 `max_series` 和 `max_points`。
* 不要把 raw 大量点位原样贴给用户。
* raw 结果必须截断。
* raw 不能替代 summary。

---

### `prom_instant_query`

Purpose: instant query current status or value at one time.

用途：瞬时查询当前状态或某个时间点的 latest value。

Arguments:

```json
{
  "query": "up",
  "time": "now",
  "limit": 50
}
```

AI rules:

* 适合查当前 `up`、当前实例列表、当前值。
* 不要用它代替时间窗口分析。
* 故障趋势判断优先使用 `prom_query_summary`。

---

### `prom_alerts`

Purpose: read current Prometheus alerts.

用途：读取当前 Prometheus alerts。

Arguments:

```json
{
  "state": "firing",
  "limit": 100
}
```

AI rules:

* 用户说“系统异常”“告警”“服务变慢”时优先查当前 firing alerts。
* 告警是证据，不是最终根因。
* 如果没有 firing alerts，也不能直接判断系统无异常。

---

## Optional Scenario Tools / 可选场景化工具

如果 MCP Server 已提供以下场景化工具，优先使用它们；如果未提供，则使用 `prom_metric_search` + `prom_query_summary` 组合实现。

### `prom_host_overview`

Purpose: host-level overview.

用途：主机 CPU、内存、磁盘、负载、网络基础总览。

Recommended arguments:

```json
{
  "host": "prod",
  "time_range": "30m"
}
```

AI rules:

* 如果 `prom_profile` 识别为 Categraf，主机标签优先用 `ident`。
* 如果识别为 node_exporter，主机标签优先用 `instance`。
* 主机指标异常只能说明资源侧风险，不能单独判定应用根因。

---

### `prom_service_process_overview`

Purpose: service process metrics overview.

用途：服务进程状态、CPU、内存、疑似重启等分析。

Recommended arguments:

```json
{
  "service": "easewise-gateway",
  "time_range": "30m"
}
```

AI rules:

* 适合 Supervisor / jar 服务场景。
* 如果没有进程指标，应提示需要接入进程采集或从 Supervisor / ES 日志确认。

---

### `prom_redis_overview`

Purpose: Redis metric overview.

用途：Redis up、CPU、内存、连接数、ops、slowlog 等指标总览。

Recommended arguments:

```json
{
  "instance": "redis-prod:9121",
  "time_range": "30m"
}
```

AI rules:

* Redis timeout + Redis 指标异常，只能说明指标侧支持 Redis 异常。
* 是否 KEYS / SCAN / HGETALL 滥用，需要 `prom_redis_commandstats`、RedisDoctor、slowlog 或代码搜索确认。

---

### `prom_redis_commandstats`

Purpose: Redis commandstats diagnosis.

用途：Redis 命令统计诊断，重点排查 KEYS / SCAN / HGETALL / SMEMBERS 等高危命令。

Recommended arguments:

```json
{
  "instance": "redis-prod:9121",
  "time_range": "30m",
  "top_n": 10
}
```

AI rules:

* Redis CPU 高 + slowlog 增长时，必须优先下钻 commandstats。
* KEYS 单次耗时高、SCAN 高频累计、HGETALL/SMEMBERS 大对象访问均属高危。
* 需要结合 slowlog、CLIENT LIST、代码搜索定位来源。

---

### `prom_mysql_overview`

Purpose: MySQL metric overview.

用途：MySQL up、连接数、threads_running、slow queries、lock waits 等指标总览。

Recommended arguments:

```json
{
  "instance": "mysql-prod:9104",
  "time_range": "30m"
}
```

AI rules:

* MySQL timeout + threads_running 高 + lock waits 增长，指标侧支持 MySQL 压力或锁等待。
* 需要结合 MySQLDoctor、慢日志、SQL、代码继续确认。

---

### `prom_kafka_overview`

Purpose: Kafka metric overview.

用途：Kafka broker up、consumer lag、under replicated partitions、offline partitions 等指标总览。

Recommended arguments:

```json
{
  "cluster": "default",
  "time_range": "30m"
}
```

AI rules:

* consumer lag 高但 broker 正常，优先怀疑消费者处理能力或消费逻辑。
* broker 指标异常 + 主机资源异常，优先怀疑 broker 或宿主机瓶颈。
* 单机三 broker KRaft 不是高可用架构，输出时不要误判为多机 HA 集群。

---

### `prom_jvm_overview`

Purpose: JVM metric overview.

用途：JVM heap、GC、threads、class loading 等指标总览。

Recommended arguments:

```json
{
  "service": "easewise-gateway",
  "time_range": "30m"
}
```

AI rules:

* 如果未发现 JVM 指标，应提示确认是否接入 jmx_exporter、Micrometer、OTEL 或其他 JVM 指标采集。
* JVM 指标异常需要结合 ES 日志、GC 日志、Supervisor 状态、进程指标继续确认。

---

## Common PromQL Templates / 常见 PromQL 模板

Use templates only after confirming metric existence.

使用模板前必须确认指标存在，不能凭空套用。

### Categraf CPU

```promql
100 - avg by (ident) (cpu_usage_idle)
```

### node_exporter CPU

```promql
100 * (1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[5m])))
```

### Categraf Memory

```promql
mem_used_percent
```

### node_exporter Memory

```promql
100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)
```

### Redis up

```promql
redis_up
```

### Redis ops

```promql
rate(redis_commands_processed_total[5m])
```

### Redis clients

```promql
redis_connected_clients
```

### Redis memory

```promql
redis_memory_used_bytes
```

### MySQL up

```promql
mysql_up
```

### MySQL connections

```promql
mysql_global_status_threads_connected
```

### MySQL threads running

```promql
mysql_global_status_threads_running
```

### Kafka lag

```text
先 prom_metric_search keyword=kafka，再选择真实 lag 指标。
```

### JVM metrics

```text
先 prom_metric_search keyword=jvm，再选择 heap/gc/thread 指标。
```

---

## Diagnostic Playbooks / 诊断剧本

### 用户说“系统变慢”

Tool flow:

1. `prom_profile`
2. `prom_alerts` with `state=firing`
3. `prom_metric_search` for `cpu` / `mem` / `load` if metric names are unknown
4. `prom_label_values` for host label values
5. `prom_estimate_query`
6. `prom_query_summary`
7. 结合 ES 日志或 Trace 继续确认

Output must include:

* 查询时间窗口
* PromQL
* 指标摘要
* 是否存在主机资源异常
* 是否存在告警
* 置信度
* 下一步建议

---

### ES 发现 Redis timeout

Tool flow:

1. `prom_metric_search` with `redis`
2. `prom_label_values` for `instance` or `job`
3. `prom_query_summary` for Redis up / ops / clients / memory / slowlog
4. Optional: `prom_query_raw` for short-term fluctuation
5. Optional if available: `prom_redis_overview`
6. Optional if available: `prom_redis_commandstats`

Judgement:

* Redis timeout + Redis CPU/ops/slowlog 异常，只能说明指标侧支持 Redis 异常。
* 是否 KEYS/SCAN/HGETALL 滥用，需要 RedisDoctor、slowlog、CLIENT LIST 或代码搜索确认。

---

### ES 发现 MySQL timeout

Tool flow:

1. `prom_metric_search` with `mysql`
2. `prom_label_values` for MySQL instance
3. `prom_query_summary` for connections / threads_running / slow queries / lock waits
4. Optional if available: `prom_mysql_overview`
5. 结合 MySQLDoctor 或 SQL 慢日志确认

Judgement:

* MySQL timeout + connections 高，可能是连接池或数据库连接压力。
* MySQL timeout + threads_running 高，可能是 SQL 执行压力。
* MySQL timeout + lock waits 增长，可能是锁等待或事务问题。

---

### Kafka 业务异常

Tool flow:

1. `prom_metric_search` with `kafka`
2. `prom_label_values` for `job` and `instance`
3. `prom_query_summary` for consumer lag / under replicated partitions / broker up
4. Optional if available: `prom_kafka_overview`
5. 结合 KafkaDoctor 确认 broker、topic、consumer group

Judgement:

* consumer lag 高但 broker 正常，可能是消费者处理能力不足。
* broker 指标异常 + 主机资源异常，可能是 Kafka broker 或宿主机瓶颈。
* 单机三 broker KRaft 需要说明其非真正高可用架构。

---

### JVM 或服务频繁异常

Tool flow:

1. `prom_metric_search` with `jvm` / `process`
2. `prom_label_values` for service labels
3. `prom_query_summary` for heap / GC / threads / process CPU / process memory
4. Optional if available: `prom_jvm_overview`
5. Optional if available: `prom_service_process_overview`
6. 结合 ES 日志、Supervisor、JVMDoctor 继续确认

Judgement:

* heap 持续高 + GC pause 增长，可能是内存压力。
* threads 异常增长，可能是线程泄漏或阻塞。
* process_count 下降或重置，可能发生服务重启。
* 指标侧只能给证据，不能单独判断代码根因。

---

## Empty Result Handling / 空结果处理

If query returns no data, check in order:

1. 指标名是否真实存在：调用 `prom_metric_search`。
2. 标签是否写错：调用 `prom_label_values`。
3. 时间范围是否正确：扩大范围但不超过限制。
4. exporter 是否接入：调用 `prom_profile`。
5. PromQL 是否适配当前生态：Categraf 和 node_exporter 指标不同。
6. Prometheus 连接是否正常。
7. 目标服务或中间件是否没有采集。

Do not conclude "no issue" only because one query returns empty data.

---

## Safety Rules / 安全规则

* 只允许只读查询。
* 不修改 Prometheus 配置。
* 不修改告警规则。
* 不删除数据。
* 不执行远程命令。
* 不把 Prometheus 凭据放进工具参数。
* 不把凭据写入 Memory。
* 不跳过 profile 直接编造标签名。
* 不在高基数查询上直接 raw。
* 不输出大量 raw timeseries。
* 不把指标异常单独判定为最终根因。
* 不建议修改生产配置，除非用户明确要求。
* 如果查询规模过大，必须先降基数或缩小范围。

---

## Final Output Format / 最终输出格式

When reporting results to the user, use this structure:

```text
[指标分析]
时间窗口：...
查询工具：...
PromQL：...
结果摘要：...

[关键证据]
1. ...
2. ...
3. ...

[判断]
指标侧是否异常：是 / 否 / 不确定
置信度：高 / 中 / 低
说明：指标侧只能作为证据链，不能单独作为最终根因。

[下一步]
建议结合 ES 日志 / Trace / Doctor / 代码搜索继续确认。
```

Do not output:

* Prometheus credentials
* Large raw timeseries
* Unbounded PromQL results
* Final root cause without evidence
* Production change commands

---

## Confidence Rules / 置信度规则

High confidence:

* 指标异常时间与用户反馈时间吻合。
* 多个相关指标同时异常。
* 指标异常与 ES 日志 / 告警 / Trace 方向一致。
* 查询结果没有被截断。
* 查询标签、指标生态已经确认。

Medium confidence:

* 单类指标异常明显，但缺少日志或 Trace 支撑。
* 查询时间窗口合理，但部分指标缺失。
* 指标支持某个方向，但无法确认最终根因。

Low confidence:

* 查询结果为空。
* 指标名或标签体系不确定。
* 查询结果被截断。
* 时间窗口不明确。
* exporter 未确认。
* 只有单个指标轻微异常。

---

## Memory Guidance / Memory 使用规则

Memory only keeps a short pointer:

```text
Prometheus MCP 已接入，Hermes 应优先遵循 devops/mcp-prometheus Skill；默认 Summary First，先 profile，再 estimate，再 summary，raw 查询必须受限。Categraf 用 ident，node_exporter 用 instance。
```

Do not put full PromQL templates, credentials, or large playbooks into Memory.

完整规则、工具说明、Playbook、阈值和输出模板保存在本 Skill 中。

---

## Source Note

This Skill is based on the uploaded `mcp-prometheus` draft and reorganized for Hermes Agent production-style usage. 
