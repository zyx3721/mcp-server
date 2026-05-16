# MCP Server

`mcp-server` 是研运一体化的统一 MCP 中枢。它不再按 ES、Prometheus 拆成多个独立服务，而是在一个 HTTP MCP Server 内按环境变量开启不同工具组。

当前工具组：

- `es`：Elasticsearch / EFK 日志只读查询工具。
- `prometheus`：Prometheus / VictoriaMetrics 指标只读诊断工具。
- `workspace`：Agent Workspace 云电脑基础操作工具。

HermesAgent / CherryStudio 只需要连接一个地址：

```text
http://服务器IP:19080/mcp
```

## 1. 目录布局

推荐服务器目录：

```text
/data/mcp/
  mcp-server-linux-amd64
  config.example.json
  logs/

/etc/mcp/
  mcp-server.env
```

本仓库目录：

```text
HITL-Diag/mcp/mcp-server/
  cmd/mcp-server/
  internal/
  skills/
    mcp-es/
    mcp-prometheus/
    mcp-workspace/
  config.example.json
  README.md
```

## 2. 功能开关

通过 env 控制工具组是否开启：

```bash
MCP_SERVER_ENABLE_ES=true
MCP_SERVER_ENABLE_PROMETHEUS=true
MCP_SERVER_ENABLE_WORKSPACE=true
```

也可以在 `config.example.json` 的 `features` 中配置：

```json
{
  "features": {
    "es_enabled": true,
    "prometheus_enabled": true,
    "workspace_enabled": true
  }
}
```

环境变量优先级高于 JSON 配置。

## 3. 统一环境变量配置

创建服务端 env 文件：

```bash
sudo mkdir -p /etc/mcp
sudo chmod 700 /etc/mcp
sudo tee /etc/mcp/mcp-server.env >/dev/null <<'EOF'
MCP_SERVER_ENABLE_ES=true
MCP_SERVER_ENABLE_PROMETHEUS=true
MCP_SERVER_ENABLE_WORKSPACE=true
MCP_SERVER_HTTP_HOST=0.0.0.0
MCP_SERVER_HTTP_PORT=19080

ES_MCP_HOSTS=http://127.0.0.1:9200
ES_MCP_USERNAME=mcp_logs_reader
ES_MCP_PASSWORD=replace-with-real-password
ES_MCP_INDEX_PATTERN=*
ES_MCP_REQUEST_TIMEOUT_SECONDS=8

PROM_MCP_BASE_URL=http://127.0.0.1:9090
PROM_MCP_USERNAME=prometheus_reader
PROM_MCP_PASSWORD=replace-with-real-prometheus-password
PROM_MCP_SKIP_TLS_VERIFY=false
PROM_MCP_REQUEST_TIMEOUT_SECONDS=8
PROM_MCP_MAX_RANGE_MINUTES=360
PROM_MCP_MAX_SERIES=50
PROM_MCP_MAX_POINTS=600

WORKSPACE_ID=uw-hzy
WORKSPACE_NAMESPACE=agent-workspace
WORKSPACE_POD=uw-hzy-0
WORKSPACE_SERVICE=uw-hzy-svc
WORKSPACE_RUNTIME=agent-workspace:v3
WORKSPACE_CONTROLLER_URL=http://127.0.0.1:18081
WORKSPACE_ROOT=/workspace
WORKSPACE_HOME=/home/agent
WORKSPACE_REQUEST_TIMEOUT_SECONDS=30
EOF
sudo chmod 600 /etc/mcp/mcp-server.env
```

安全规则：

- Prometheus 当前按 username/password Basic Auth 配置：`PROM_MCP_USERNAME` + `PROM_MCP_PASSWORD`。
- 账号、密码、Token 只放在 `/etc/mcp/mcp-server.env`。
- 不要把凭据写进 Hermes memory、AI 对话、Skill 或工具参数。
- ES 和 Prometheus 账号都建议只读。
- `connection` 参数只允许本地调试，生产 AI 调用应省略。
- Workspace controller 不要公网暴露；MCP Server 只把受控电脑操作原语暴露给 AI。
- 用户任务必须在 Workspace 内执行，不要在 Hermes 宿主机执行用户代码、curl 或下载。

## 4. 启动

```bash
cd /data/mcp
chmod +x ./mcp-server-linux-amd64
mkdir -p ./logs
./mcp-server-linux-amd64 -config ./config.example.json -env /etc/mcp/mcp-server.env
```

命令行参数可临时覆盖监听：

```bash
./mcp-server-linux-amd64 \
  -config ./config.example.json \
  -env /etc/mcp/mcp-server.env \
  -mode http \
  -host 0.0.0.0 \
  -port 19080
```

检查：

```bash
netstat -lnpt | grep 19080
curl http://127.0.0.1:19080/healthz
```

启动信息会输出：

```text
[mcp-server] startup
  name: AI DevOps MCP Server
  mode: http
  bind: 0.0.0.0:19080
  mcp_endpoint: http://127.0.0.1:19080/mcp
  health_endpoint: http://127.0.0.1:19080/healthz
  enabled_tool_groups: es, prometheus, workspace
  workspace_id: uw-hzy
  workspace_controller: http://127.0.0.1:18081
```

## 5. systemd

```bash
sudo tee /etc/systemd/system/mcp-server.service >/dev/null <<'EOF'
[Unit]
Description=AI DevOps MCP Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/data/mcp
ExecStart=/data/mcp/mcp-server-linux-amd64 -config /data/mcp/config.example.json -env /etc/mcp/mcp-server.env
Restart=always
RestartSec=3
User=root
Group=root
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now mcp-server
sudo systemctl status mcp-server
```

日志：

```bash
journalctl -u mcp-server -f
```

## 6. MCP HTTP 调用

列出工具：

```bash
curl -s http://127.0.0.1:19080/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H 'MCP-Protocol-Version: 2025-06-18' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'
```

调用工具：

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": {
    "name": "prom_query_summary",
    "arguments": {
      "query": "up",
      "time_range": "30m",
      "step": "30s"
    }
  }
}
```

## 7. ES 工具

ES 工具组名称：

- `es_list_indices`
- `es_search`
- `efk_search_logs`
- `efk_error_patterns`
- `efk_log_timeline`
- `efk_service_error_summary`
- `efk_log_context`
- `efk_list_dimensions`
- `efk_keyword_distribution`
- `efk_ingest_health`

ES 使用说明见：

```text
skills/mcp-es/SKILL.md
```

## 8. Prometheus 工具

Prometheus MVP 工具组：

- `prom_profile`
- `prom_metric_search`
- `prom_label_values`
- `prom_estimate_query`
- `prom_query_summary`
- `prom_query_raw`
- `prom_instant_query`
- `prom_alerts`

Prometheus 使用说明见：

```text
skills/mcp-prometheus/SKILL.md
```

## 9. Prometheus 调用示例

先识别指标生态：

```json
{
  "name": "prom_profile",
  "arguments": {
    "time_range": "30m"
  }
}
```

搜索指标名：

```json
{
  "name": "prom_metric_search",
  "arguments": {
    "keyword": "redis",
    "limit": 50
  }
}
```

查询标签值：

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

默认摘要查询：

```json
{
  "name": "prom_query_summary",
  "arguments": {
    "query": "100 - avg by (ident) (cpu_usage_idle)",
    "time_range": "30m",
    "step": "30s",
    "group_by": ["ident"]
  }
}
```

受限 raw 查询：

```json
{
  "name": "prom_query_raw",
  "arguments": {
    "query": "up",
    "time_range": "5m",
    "step": "30s",
    "max_series": 10,
    "max_points": 120
  }
}
```

当前告警：

```json
{
  "name": "prom_alerts",
  "arguments": {
    "state": "firing",
    "limit": 100
  }
}
```

## 10. AI 使用原则

- 默认先 `prom_profile`，再 `prom_estimate_query`，再 `prom_query_summary`。
- 不确定指标名时先 `prom_metric_search`。
- 不确定 `instance`、`ident`、`job` 时先 `prom_label_values`。
- 默认不要调用 `prom_query_raw`，除非需要画趋势点或核对某个时间点。
- `prom_query_raw` 必须带时间范围、`max_series`、`max_points`。
- Prometheus 只提供指标侧证据，不单独判断最终根因。
- 日志侧证据继续使用 ES 工具，指标侧证据使用 Prometheus 工具。

## 11. Workspace 工具

Workspace 工具组不是业务脚本，而是“云电脑基础操作原语”：

- `workspace_status`
- `workspace_health`
- `workspace_browser_open`
- `workspace_browser_screenshot`
- `workspace_browser_text`
- `workspace_browser_images`
- `workspace_browser_click`
- `workspace_browser_type`
- `workspace_browser_press`
- `workspace_browser_evaluate`
- `workspace_browser_wait`
- `workspace_browser_current`
- `workspace_shell_run`
- `workspace_file_read`
- `workspace_file_write`
- `workspace_file_list`
- `workspace_file_delete`
- `workspace_file_mkdir`
- `workspace_file_move`
- `workspace_artifact_pack`
- `workspace_artifact_list`
- `workspace_desktop_screenshot`

Workspace 使用说明见：

```text
skills/mcp-workspace/SKILL.md
```

访问网页示例：

```json
{
  "name": "workspace_browser_open",
  "arguments": {
    "url": "https://example.com",
    "timeout": 60
  }
}
```

运行程序示例：

```json
{
  "name": "workspace_shell_run",
  "arguments": {
    "command": "python3 /workspace/projects/task.py",
    "cwd": "/workspace",
    "timeout": 120
  }
}
```

写报告并打包：

```json
{
  "name": "workspace_artifact_pack",
  "arguments": {
    "source_dir": "/workspace/output",
    "output_file": "/workspace/output/artifact.tar.gz"
  }
}
```

Workspace AI 原则：

- 访问网站、下载文件、运行程序、处理用户文件，都必须进入 Workspace。
- 不要在 Hermes 宿主机执行用户任务。
- 优先组合浏览器、shell、文件、产物工具完成任务，不要新增固定业务脚本。
- `workspace_file_delete` 只允许安全 Workspace 路径，删除前要确认任务意图。
- `reset` / 删除 PVC 这类生命周期操作暂不开放给 AI 自动调用。
