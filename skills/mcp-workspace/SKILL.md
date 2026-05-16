---
name: mcp-workspace
description: Use this skill when Hermes Agent, Codex, CherryStudio, or another AI agent needs to operate Agent Workspace cloud computer capabilities through mcp-server and workspace-controller, including browser actions, shell commands inside the workspace, file operations, screenshots, artifact packaging, and safe task execution. 当用户要求访问网站、查看网页、下载文件、运行程序、执行代码、处理文件、截图或打包产物时使用本 Skill。
---

# MCP Workspace Skill

## 核心定位

Workspace MCP 不是直接控制 Hermes 宿主机。

正确链路是：

```text
Hermes / AIGC Agent
  -> mcp-server workspace tools
  -> workspace-controller
  -> Agent Workspace 云电脑
```

MCP Server 是工具适配层。

真正执行浏览器、Shell、文件和产物操作的是 `workspace-controller`。

## 必须进入 Workspace 的任务

凡是涉及以下行为，必须使用 Workspace MCP 工具：

- 访问网站
- 查看网页
- 查看网页图片
- 下载文件
- 运行程序
- 执行用户代码
- 处理用户文件
- 生成报告
- 截图
- 打包产物

禁止在 Hermes 宿主机直接执行这些用户任务。

## 默认连接

Hermes / CherryStudio 只连接统一 MCP Server：

```text
http://SERVER_IP:19080/mcp
```

Workspace controller 由服务端环境变量配置：

```bash
MCP_SERVER_ENABLE_WORKSPACE=true
WORKSPACE_ID=uw-hzy
WORKSPACE_NAMESPACE=agent-workspace
WORKSPACE_POD=uw-hzy-0
WORKSPACE_SERVICE=uw-hzy-svc
WORKSPACE_RUNTIME=agent-workspace:v3
WORKSPACE_CONTROLLER_URL=http://127.0.0.1:18081
WORKSPACE_ROOT=/workspace
WORKSPACE_HOME=/home/agent
WORKSPACE_REQUEST_TIMEOUT_SECONDS=30
```

本地测试可通过 port-forward：

```bash
kubectl -n agent-workspace port-forward svc/uw-hzy-svc 18081:18080
```

生产建议使用 K8s 内网地址：

```text
http://uw-hzy-svc.agent-workspace.svc.cluster.local:18080
```

## 工具总览

状态：

- `workspace_status`
- `workspace_health`

浏览器：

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

Shell：

- `workspace_shell_run`

文件：

- `workspace_file_read`
- `workspace_file_write`
- `workspace_file_list`
- `workspace_file_delete`
- `workspace_file_mkdir`
- `workspace_file_move`

产物：

- `workspace_artifact_pack`
- `workspace_artifact_list`

桌面：

- `workspace_desktop_screenshot`

## 状态工具

### `workspace_status`

用途：确认当前 Workspace 元信息。

参数：

```json
{}
```

优先级：

- 开始复杂任务前先调用。
- 用户问当前云电脑状态时调用。

### `workspace_health`

用途：检查 `workspace-controller` 是否可用。

参数：

```json
{}
```

如果失败：

- 不要继续执行浏览器或 shell 工具。
- 提示检查 controller、port-forward、K8s Service 或 Pod。

## 浏览器工具

### `workspace_browser_open`

用途：打开 URL。

参数：

```json
{
  "url": "https://example.com",
  "timeout": 60
}
```

规则：

- 用户要求查看网页时，先调用它。
- 不要在 Hermes 宿主机用 curl 代替浏览器访问。

### `workspace_browser_screenshot`

用途：保存当前浏览器截图。

参数：

```json
{
  "path": "/workspace/screenshots/page.png",
  "full_page": true
}
```

规则：

- 截图路径必须在 `/workspace` 或 `/home/agent/Downloads` 下。
- 生成报告时建议保留截图证据。

### `workspace_browser_text`

用途：提取当前页面可见文本。

参数：

```json
{}
```

规则：

- 网页分析默认使用它提取正文。
- 不要只依赖截图做文本总结。

### `workspace_browser_images`

用途：提取当前页面图片信息。

参数：

```json
{}
```

返回通常包含：

- `src`
- `alt`
- `width`
- `height`

### `workspace_browser_click`

用途：点击页面元素。

参数：

```json
{
  "selector": "button.submit",
  "timeout": 30
}
```

规则：

- selector 必须由当前页面文本、DOM 或截图证据推导。
- 不要猜测不存在的 selector；不确定时先 `workspace_browser_text` 或 `workspace_browser_evaluate`。

### `workspace_browser_type`

用途：向页面元素输入文本。

参数：

```json
{
  "selector": "input[name='q']",
  "text": "keyword",
  "clear": true,
  "timeout": 30
}
```

规则：

- 不要输入用户未授权的敏感信息。
- 登录、支付、提交表单等动作需要明确用户意图。

### `workspace_browser_press`

用途：按键。

参数：

```json
{
  "key": "Enter"
}
```

常用键：

- `Enter`
- `Tab`
- `Escape`
- `ArrowDown`
- `ArrowUp`

### `workspace_browser_evaluate`

用途：在当前页面执行 JavaScript，用于复杂页面提取。

参数：

```json
{
  "script": "() => document.title"
}
```

规则：

- 这是高级兜底工具。
- 只做读取、提取、分析，不要修改页面状态，除非用户明确要求。
- 不要执行危险脚本。

### `workspace_browser_wait`

用途：等待页面加载、等待元素出现或单纯等待。

参数：

```json
{
  "selector": ".result",
  "timeout": 30
}
```

### `workspace_browser_current`

用途：获取当前页面信息。

参数：

```json
{}
```

## Shell 工具

### `workspace_shell_run`

用途：在 Workspace 内执行命令。

参数：

```json
{
  "command": "python3 /workspace/projects/test.py",
  "cwd": "/workspace",
  "timeout": 120
}
```

规则：

- 只能用于 Workspace 内任务。
- 不要在 Hermes 宿主机运行用户代码。
- `cwd` 必须在 `/workspace` 或 `/home/agent/Downloads` 下。
- 命令要尽量可审计、可复现。
- 设置合理 `timeout`。

可用于：

- 运行 Python / Node / Java 程序
- 调用 curl / wget
- 执行 jq
- 压缩文件
- 处理图片
- 运行测试

## 文件工具

### `workspace_file_write`

用途：写入文件。

参数：

```json
{
  "path": "/workspace/projects/main.py",
  "content": "print('hello')",
  "append": false
}
```

### `workspace_file_read`

用途：读取文件。

参数：

```json
{
  "path": "/workspace/output/report.md"
}
```

### `workspace_file_list`

用途：列出目录。

参数：

```json
{
  "path": "/workspace"
}
```

### `workspace_file_mkdir`

用途：创建目录。

参数：

```json
{
  "path": "/workspace/output"
}
```

### `workspace_file_move`

用途：移动或重命名文件。

参数：

```json
{
  "source": "/workspace/a.txt",
  "target": "/workspace/output/a.txt"
}
```

### `workspace_file_delete`

用途：删除 Workspace 内文件。

参数：

```json
{
  "path": "/workspace/tmp/a.txt"
}
```

安全规则：

- 只能删除 `/workspace/*` 或 `/home/agent/Downloads/*`。
- 不允许删除 `/workspace` 根目录。
- 不允许删除 `/home/agent/Downloads` 根目录。
- 删除前必须确认任务需要。

## 产物工具

### `workspace_artifact_pack`

用途：打包产物目录。

参数：

```json
{
  "source_dir": "/workspace/output",
  "output_file": "/workspace/output/artifact.tar.gz"
}
```

规则：

- 用户需要结果文件、报告、图片、下载内容时，最后应打包。
- 默认把最终报告放到 `/workspace/output`。

### `workspace_artifact_list`

用途：列出产物目录。

参数：

```json
{
  "path": "/workspace/output"
}
```

## 桌面工具

### `workspace_desktop_screenshot`

用途：截取整个云电脑桌面。

参数：

```json
{
  "path": "/workspace/screenshots/desktop.png"
}
```

适用场景：

- 浏览器截图不够时。
- 需要观察 noVNC 桌面状态时。
- GUI 卡住或窗口异常时。

## 典型任务流程

### 查看网站并生成报告

调用顺序：

1. `workspace_status`
2. `workspace_health`
3. `workspace_browser_open`
4. `workspace_browser_screenshot`
5. `workspace_browser_text`
6. `workspace_browser_images`
7. `workspace_file_write` 写 Markdown 报告
8. `workspace_artifact_pack`

### 运行用户程序

调用顺序：

1. `workspace_file_mkdir` 创建 `/workspace/projects`
2. `workspace_file_write` 写入代码
3. `workspace_shell_run` 执行程序
4. `workspace_file_write` 写运行报告
5. `workspace_artifact_pack`

### 下载页面图片

调用顺序：

1. `workspace_browser_open`
2. `workspace_browser_images`
3. `workspace_shell_run` 创建下载目录
4. `workspace_shell_run` 使用 curl/wget 下载图片
5. `workspace_artifact_pack`

### 分析后台页面错误

调用顺序：

1. `workspace_browser_open`
2. `workspace_browser_screenshot`
3. `workspace_browser_text`
4. `workspace_browser_evaluate` 提取 console/resource/performance 信息
5. `workspace_file_write` 写分析报告

## 禁止事项

- 不要新增固定业务脚本替代工具组合。
- 不要在 Hermes 宿主机执行用户代码。
- 不要在 Hermes 宿主机 curl 外部网站。
- 不要把 noVNC 当作 AI 控制入口；noVNC 是用户观察窗口。
- 不要 reset Workspace。
- 不要删除 PVC。
- 不要执行破坏性 shell 命令，除非用户明确授权且路径受控。
- 不要把用户敏感信息写入报告。

## 输出模板

```text
[Workspace 执行结果]
Workspace：...
执行工具：...
产物路径：...

[关键证据]
1. ...
2. ...

[结果]
...

[下一步]
如需查看产物，可使用 artifact 包；如页面需要登录或人工确认，请提示用户。
```
