package workspacetools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"hitl-diag/mcp/mcp-server/internal/audit"
	"hitl-diag/mcp/mcp-server/internal/config"
	"hitl-diag/mcp/mcp-server/internal/mcp"
	"hitl-diag/mcp/mcp-server/internal/redact"
	"hitl-diag/mcp/mcp-server/internal/workspace"
)

type Service struct {
	cfg      config.Config
	client   *workspace.Client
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

type shellRunInput struct {
	Command string `json:"command"`
	CWD     string `json:"cwd"`
	Timeout int    `json:"timeout"`
}

type browserOpenInput struct {
	URL     string `json:"url"`
	Timeout int    `json:"timeout"`
}

type browserScreenshotInput struct {
	Path     string `json:"path"`
	FullPage bool   `json:"full_page"`
}

type browserSelectorInput struct {
	Selector string `json:"selector"`
	Timeout  int    `json:"timeout"`
}

type browserTypeInput struct {
	Selector string `json:"selector"`
	Text     string `json:"text"`
	Clear    bool   `json:"clear"`
	Timeout  int    `json:"timeout"`
}

type browserPressInput struct {
	Key string `json:"key"`
}

type browserEvaluateInput struct {
	Script string `json:"script"`
}

type browserWaitInput struct {
	Selector string `json:"selector"`
	Timeout  int    `json:"timeout"`
}

type filePathInput struct {
	Path string `json:"path"`
}

type fileWriteInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Append  bool   `json:"append"`
}

type fileMoveInput struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type artifactPackInput struct {
	SourceDir  string `json:"source_dir"`
	OutputFile string `json:"output_file"`
}

func NewService(cfg config.Config, client *workspace.Client, redactor *redact.Redactor, auditor *audit.Auditor) *Service {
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
		{Name: "workspace_status", Title: "Workspace Status", Description: "Return configured workspace metadata.", InputSchema: objectSchema(nil, nil)},
		{Name: "workspace_health", Title: "Workspace Health", Description: "Check workspace-controller health.", InputSchema: objectSchema(nil, nil)},
		{Name: "workspace_browser_open", Title: "Browser Open", Description: "Open a URL in the workspace Chromium browser.", InputSchema: objectSchema(map[string]any{"url": stringSchema("URL to open"), "timeout": intSchema("Timeout seconds, default 60")}, []string{"url"})},
		{Name: "workspace_browser_screenshot", Title: "Browser Screenshot", Description: "Save a browser screenshot inside the workspace.", InputSchema: objectSchema(map[string]any{"path": stringSchema("Output path, default /workspace/screenshots/screenshot.png"), "full_page": boolSchema("Capture full page")}, nil)},
		{Name: "workspace_browser_text", Title: "Browser Text", Description: "Extract visible text from the current browser page.", InputSchema: objectSchema(nil, nil)},
		{Name: "workspace_browser_images", Title: "Browser Images", Description: "Extract image metadata from the current browser page.", InputSchema: objectSchema(nil, nil)},
		{Name: "workspace_browser_click", Title: "Browser Click", Description: "Click a page element by selector.", InputSchema: objectSchema(map[string]any{"selector": stringSchema("CSS selector"), "timeout": intSchema("Timeout seconds, default 30")}, []string{"selector"})},
		{Name: "workspace_browser_type", Title: "Browser Type", Description: "Type text into a page element.", InputSchema: objectSchema(map[string]any{"selector": stringSchema("CSS selector"), "text": stringSchema("Text to type"), "clear": boolSchema("Clear before typing"), "timeout": intSchema("Timeout seconds, default 30")}, []string{"selector", "text"})},
		{Name: "workspace_browser_press", Title: "Browser Press", Description: "Press a keyboard key such as Enter, Tab, or Escape.", InputSchema: objectSchema(map[string]any{"key": stringSchema("Key name")}, []string{"key"})},
		{Name: "workspace_browser_evaluate", Title: "Browser Evaluate", Description: "Evaluate JavaScript in the current page. Use as a fallback for complex extraction.", InputSchema: objectSchema(map[string]any{"script": stringSchema("JavaScript function string, for example () => document.title")}, []string{"script"})},
		{Name: "workspace_browser_wait", Title: "Browser Wait", Description: "Wait for a selector or timeout in the current page.", InputSchema: objectSchema(map[string]any{"selector": stringSchema("Optional CSS selector"), "timeout": intSchema("Timeout seconds, default 30")}, nil)},
		{Name: "workspace_browser_current", Title: "Browser Current", Description: "Return current browser page information.", InputSchema: objectSchema(nil, nil)},
		{Name: "workspace_shell_run", Title: "Workspace Shell Run", Description: "Run a shell command inside the workspace sandbox, never on the Hermes host.", InputSchema: objectSchema(map[string]any{"command": stringSchema("Command to run inside workspace"), "cwd": stringSchema("Working directory, default /workspace"), "timeout": intSchema("Timeout seconds, default 120")}, []string{"command"})},
		{Name: "workspace_file_read", Title: "File Read", Description: "Read a file from the workspace.", InputSchema: objectSchema(map[string]any{"path": stringSchema("File path")}, []string{"path"})},
		{Name: "workspace_file_write", Title: "File Write", Description: "Write a file inside the workspace.", InputSchema: objectSchema(map[string]any{"path": stringSchema("File path"), "content": stringSchema("Text content"), "append": boolSchema("Append instead of overwrite")}, []string{"path", "content"})},
		{Name: "workspace_file_list", Title: "File List", Description: "List files and directories inside the workspace.", InputSchema: objectSchema(map[string]any{"path": stringSchema("Directory path, default /workspace")}, nil)},
		{Name: "workspace_file_delete", Title: "File Delete", Description: "Delete a workspace file. Restricted to safe workspace paths.", InputSchema: objectSchema(map[string]any{"path": stringSchema("File path to delete")}, []string{"path"})},
		{Name: "workspace_file_mkdir", Title: "File Mkdir", Description: "Create a directory inside the workspace.", InputSchema: objectSchema(map[string]any{"path": stringSchema("Directory path")}, []string{"path"})},
		{Name: "workspace_file_move", Title: "File Move", Description: "Move or rename a file inside the workspace.", InputSchema: objectSchema(map[string]any{"source": stringSchema("Source path"), "target": stringSchema("Target path")}, []string{"source", "target"})},
		{Name: "workspace_artifact_pack", Title: "Artifact Pack", Description: "Pack a workspace directory into a tar.gz artifact.", InputSchema: objectSchema(map[string]any{"source_dir": stringSchema("Source directory, default /workspace/output"), "output_file": stringSchema("Output file, default /workspace/output/artifact.tar.gz")}, nil)},
		{Name: "workspace_artifact_list", Title: "Artifact List", Description: "List workspace output artifacts.", InputSchema: objectSchema(map[string]any{"path": stringSchema("Artifact directory, default /workspace/output")}, nil)},
		{Name: "workspace_desktop_screenshot", Title: "Desktop Screenshot", Description: "Capture desktop screenshot from the workspace display.", InputSchema: objectSchema(map[string]any{"path": stringSchema("Output path, default /workspace/screenshots/desktop.png")}, nil)},
	}
}

func (s *Service) Execute(ctx context.Context, name string, args map[string]any) (map[string]any, bool, error) {
	if args == nil {
		args = map[string]any{}
	}
	queryID := s.newQueryID(name)
	started := s.now()
	redactedRequest := asMap(s.redactor.Any(args))

	result, err := s.execute(ctx, name, queryID, args)
	var toolErr *ToolError
	if err != nil && errors.As(err, &toolErr) {
		result = s.errorPayload(name, queryID, toolErr)
		s.audit(name, queryID, started, redactedRequest, auditMeta(result), toolErr.Message, true)
		return result, true, nil
	}
	if err != nil {
		if errors.Is(err, mcp.ErrUnknownTool) {
			return nil, false, err
		}
		s.audit(name, queryID, started, redactedRequest, map[string]any{"status": "panic"}, err.Error(), true)
		return nil, false, err
	}
	redactedResult := asMap(s.redactor.Any(result))
	s.audit(name, queryID, started, redactedRequest, auditMeta(redactedResult), stringValue(redactedResult["summary"]), false)
	return redactedResult, false, nil
}

func (s *Service) execute(ctx context.Context, name, queryID string, raw map[string]any) (map[string]any, error) {
	switch name {
	case "workspace_status":
		return s.ok(name, queryID, s.statusData(), "Workspace 元信息已返回。", false), nil
	case "workspace_health":
		data, err := s.client.Get(ctx, s.cfg.Workspace, "/health", 10)
		if err != nil {
			return nil, retryable("WORKSPACE_CONTROLLER_FAILED", err.Error())
		}
		return s.ok(name, queryID, data, "workspace-controller 健康检查已返回。", false), nil
	case "workspace_browser_open":
		var input browserOpenInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if strings.TrimSpace(input.URL) == "" {
			return nil, invalid("INVALID_ARGUMENT", "url is required")
		}
		timeout := positiveOrDefault(input.Timeout, 60)
		return s.post(ctx, name, queryID, "/browser/open", map[string]any{"url": input.URL, "timeout": timeout}, timeout+5, "浏览器已打开 URL。")
	case "workspace_browser_screenshot":
		var input browserScreenshotInput
		_ = decode(raw, &input)
		filePath := defaultString(input.Path, path.Join(s.cfg.Workspace.WorkspaceRoot, "screenshots", "screenshot.png"))
		if err := s.validateWorkspacePath(filePath, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/browser/screenshot", map[string]any{"path": filePath, "full_page": input.FullPage}, 60, "浏览器截图已保存。")
	case "workspace_browser_text":
		return s.post(ctx, name, queryID, "/browser/text", map[string]any{}, 60, "页面文本已提取。")
	case "workspace_browser_images":
		return s.post(ctx, name, queryID, "/browser/images", map[string]any{}, 60, "页面图片信息已提取。")
	case "workspace_browser_click":
		return s.selectorPost(ctx, name, queryID, raw, "/browser/click", "页面元素点击已执行。")
	case "workspace_browser_type":
		var input browserTypeInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if strings.TrimSpace(input.Selector) == "" || input.Text == "" {
			return nil, invalid("INVALID_ARGUMENT", "selector and text are required")
		}
		timeout := positiveOrDefault(input.Timeout, 30)
		return s.post(ctx, name, queryID, "/browser/type", map[string]any{"selector": input.Selector, "text": input.Text, "clear": input.Clear, "timeout": timeout}, timeout+5, "页面输入已执行。")
	case "workspace_browser_press":
		var input browserPressInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if strings.TrimSpace(input.Key) == "" {
			return nil, invalid("INVALID_ARGUMENT", "key is required")
		}
		return s.post(ctx, name, queryID, "/browser/press", map[string]any{"key": input.Key}, 30, "按键已发送。")
	case "workspace_browser_evaluate":
		var input browserEvaluateInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if strings.TrimSpace(input.Script) == "" {
			return nil, invalid("INVALID_ARGUMENT", "script is required")
		}
		return s.post(ctx, name, queryID, "/browser/evaluate", map[string]any{"script": input.Script}, 60, "页面 JavaScript 已执行。")
	case "workspace_browser_wait":
		var input browserWaitInput
		_ = decode(raw, &input)
		timeout := positiveOrDefault(input.Timeout, 30)
		return s.post(ctx, name, queryID, "/browser/wait", map[string]any{"selector": input.Selector, "timeout": timeout}, timeout+5, "页面等待已完成。")
	case "workspace_browser_current":
		return s.post(ctx, name, queryID, "/browser/current", map[string]any{}, 30, "当前页面信息已返回。")
	case "workspace_shell_run":
		var input shellRunInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if strings.TrimSpace(input.Command) == "" {
			return nil, invalid("INVALID_ARGUMENT", "command is required")
		}
		cwd := defaultString(input.CWD, s.cfg.Workspace.WorkspaceRoot)
		if err := s.validateWorkspacePath(cwd, false); err != nil {
			return nil, err
		}
		timeout := positiveOrDefault(input.Timeout, 120)
		return s.post(ctx, name, queryID, "/shell/run", map[string]any{"command": input.Command, "cwd": cwd, "timeout": timeout}, timeout+5, "Workspace shell 命令已执行。")
	case "workspace_file_read":
		return s.filePathPost(ctx, name, queryID, raw, "/file/read", false, "文件内容已读取。")
	case "workspace_file_write":
		var input fileWriteInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if err := s.validateWorkspacePath(input.Path, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/file/write", map[string]any{"path": input.Path, "content": input.Content, "append": input.Append}, 30, "文件已写入。")
	case "workspace_file_list":
		return s.filePathPost(ctx, name, queryID, raw, "/file/list", false, "目录已列出。")
	case "workspace_file_delete":
		return s.filePathPost(ctx, name, queryID, raw, "/file/delete", true, "文件已删除。")
	case "workspace_file_mkdir":
		return s.filePathPost(ctx, name, queryID, raw, "/file/mkdir", false, "目录已创建。")
	case "workspace_file_move":
		var input fileMoveInput
		if err := decode(raw, &input); err != nil {
			return nil, invalid("INVALID_ARGUMENT", err.Error())
		}
		if err := s.validateWorkspacePath(input.Source, false); err != nil {
			return nil, err
		}
		if err := s.validateWorkspacePath(input.Target, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/file/move", map[string]any{"source": input.Source, "target": input.Target}, 30, "文件已移动。")
	case "workspace_artifact_pack":
		var input artifactPackInput
		_ = decode(raw, &input)
		source := defaultString(input.SourceDir, path.Join(s.cfg.Workspace.WorkspaceRoot, "output"))
		output := defaultString(input.OutputFile, path.Join(s.cfg.Workspace.WorkspaceRoot, "output", "artifact.tar.gz"))
		if err := s.validateWorkspacePath(source, false); err != nil {
			return nil, err
		}
		if err := s.validateWorkspacePath(output, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/artifact/pack", map[string]any{"source_dir": source, "output_file": output}, 120, "产物已打包。")
	case "workspace_artifact_list":
		var input filePathInput
		_ = decode(raw, &input)
		listPath := defaultString(input.Path, path.Join(s.cfg.Workspace.WorkspaceRoot, "output"))
		if err := s.validateWorkspacePath(listPath, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/file/list", map[string]any{"path": listPath}, 30, "产物目录已列出。")
	case "workspace_desktop_screenshot":
		var input filePathInput
		_ = decode(raw, &input)
		filePath := defaultString(input.Path, path.Join(s.cfg.Workspace.WorkspaceRoot, "screenshots", "desktop.png"))
		if err := s.validateWorkspacePath(filePath, false); err != nil {
			return nil, err
		}
		return s.post(ctx, name, queryID, "/desktop/screenshot", map[string]any{"path": filePath}, 60, "桌面截图已保存。")
	default:
		return nil, mcp.ErrUnknownTool
	}
}

func (s *Service) selectorPost(ctx context.Context, name, queryID string, raw map[string]any, endpoint, summary string) (map[string]any, error) {
	var input browserSelectorInput
	if err := decode(raw, &input); err != nil {
		return nil, invalid("INVALID_ARGUMENT", err.Error())
	}
	if strings.TrimSpace(input.Selector) == "" {
		return nil, invalid("INVALID_ARGUMENT", "selector is required")
	}
	timeout := positiveOrDefault(input.Timeout, 30)
	return s.post(ctx, name, queryID, endpoint, map[string]any{"selector": input.Selector, "timeout": timeout}, timeout+5, summary)
}

func (s *Service) filePathPost(ctx context.Context, name, queryID string, raw map[string]any, endpoint string, deleteMode bool, summary string) (map[string]any, error) {
	var input filePathInput
	_ = decode(raw, &input)
	filePath := defaultString(input.Path, s.cfg.Workspace.WorkspaceRoot)
	if err := s.validateWorkspacePath(filePath, deleteMode); err != nil {
		return nil, err
	}
	return s.post(ctx, name, queryID, endpoint, map[string]any{"path": filePath}, 30, summary)
}

func (s *Service) post(ctx context.Context, name, queryID, endpoint string, payload map[string]any, timeout int, summary string) (map[string]any, error) {
	data, err := s.client.Post(ctx, s.cfg.Workspace, endpoint, payload, timeout)
	if err != nil {
		return nil, retryable("WORKSPACE_CONTROLLER_FAILED", err.Error())
	}
	return s.ok(name, queryID, data, summary, false), nil
}

func (s *Service) validateWorkspacePath(value string, deleteMode bool) error {
	value = path.Clean(strings.TrimSpace(value))
	if value == "." || value == "" || !strings.HasPrefix(value, "/") {
		return invalid("INVALID_PATH", "path must be an absolute workspace path")
	}
	root := path.Clean(defaultString(s.cfg.Workspace.WorkspaceRoot, "/workspace"))
	homeDownloads := path.Join(path.Clean(defaultString(s.cfg.Workspace.Home, "/home/agent")), "Downloads")
	if hasPathPrefix(value, root) || hasPathPrefix(value, homeDownloads) {
		if deleteMode && (value == root || value == homeDownloads) {
			return invalid("UNSAFE_PATH", "refuse to delete workspace root or Downloads root")
		}
		return nil
	}
	return invalid("UNSAFE_PATH", "path must stay under workspace root or /home/agent/Downloads")
}

func (s *Service) statusData() map[string]any {
	cfg := s.cfg.Workspace
	return map[string]any{
		"workspace_id":   cfg.WorkspaceID,
		"namespace":      cfg.Namespace,
		"pod":            cfg.Pod,
		"service":        cfg.Service,
		"controller_url": cfg.ControllerURL,
		"runtime":        cfg.Runtime,
		"workspace":      cfg.WorkspaceRoot,
		"home":           cfg.Home,
	}
}

func (s *Service) ok(tool, queryID string, data any, summary string, truncated bool) map[string]any {
	return map[string]any{
		"status":    "ok",
		"tool":      tool,
		"query_id":  queryID,
		"data":      data,
		"summary":   summary,
		"warnings":  nil,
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

func positiveOrDefault(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func hasPathPrefix(value, prefix string) bool {
	value = path.Clean(value)
	prefix = path.Clean(prefix)
	return value == prefix || strings.HasPrefix(value, prefix+"/")
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	out := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intSchema(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func boolSchema(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}
