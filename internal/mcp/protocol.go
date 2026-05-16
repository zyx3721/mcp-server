package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"hitl-diag/mcp/mcp-server/internal/config"
)

type ToolDefinition struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type ToolProvider interface {
	Definitions() []ToolDefinition
	Execute(ctx context.Context, name string, args map[string]any) (result map[string]any, isError bool, err error)
}

type Server struct {
	cfg      config.Config
	provider ToolProvider
	mu       sync.Mutex
}

type requestEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type responseEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *responseError  `json:"error,omitempty"`
}

type responseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var supportedProtocolVersions = []string{
	"2025-06-18",
	"2025-03-26",
	"2024-11-05",
	"2025-11-05",
}

func New(cfg config.Config, provider ToolProvider) *Server {
	return &Server{cfg: cfg, provider: provider}
}

func (s *Server) Definitions() []ToolDefinition {
	return s.provider.Definitions()
}

func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 1024), 10<<20)
	writer := bufio.NewWriter(out)
	defer writer.Flush()

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		payload, hasResponse, err := s.Process(ctx, []byte(line))
		if err != nil {
			return err
		}
		if !hasResponse {
			continue
		}
		if _, err := writer.Write(append(payload, '\n')); err != nil {
			return err
		}
		if err := writer.Flush(); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) Process(ctx context.Context, raw []byte) ([]byte, bool, error) {
	responses, err := s.handleRaw(ctx, raw)
	if err != nil {
		return nil, false, err
	}

	nonNil := make([]*responseEnvelope, 0, len(responses))
	for _, response := range responses {
		if response != nil {
			nonNil = append(nonNil, response)
		}
	}
	if len(nonNil) == 0 {
		return nil, false, nil
	}

	var payload []byte
	if len(nonNil) == 1 {
		payload, err = json.Marshal(nonNil[0])
	} else {
		payload, err = json.Marshal(nonNil)
	}
	if err != nil {
		return nil, false, err
	}
	return payload, true, nil
}

func (s *Server) DefaultProtocolVersion() string {
	return s.cfg.Server.ProtocolVersion
}

func (s *Server) ValidateProtocolVersion(version string) error {
	version = strings.TrimSpace(version)
	if version == "" {
		return nil
	}
	if !slices.Contains(supportedProtocolVersions, version) {
		return fmt.Errorf("unsupported MCP protocol version %q", version)
	}
	return nil
}

func (s *Server) NegotiateProtocolVersion(requested string) string {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return s.cfg.Server.ProtocolVersion
	}
	if slices.Contains(supportedProtocolVersions, requested) {
		return requested
	}
	return s.cfg.Server.ProtocolVersion
}

func (s *Server) handleRaw(ctx context.Context, raw []byte) ([]*responseEnvelope, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var batch []json.RawMessage
		if err := json.Unmarshal(raw, &batch); err != nil {
			return []*responseEnvelope{s.protocolError(nil, -32700, "parse error")}, nil
		}
		if len(batch) == 0 {
			return []*responseEnvelope{s.protocolError(nil, -32600, "invalid request")}, nil
		}

		out := make([]*responseEnvelope, 0, len(batch))
		for _, item := range batch {
			response := s.handleMessage(ctx, item)
			if response != nil {
				out = append(out, response)
			}
		}
		return out, nil
	}

	return []*responseEnvelope{s.handleMessage(ctx, raw)}, nil
}

func (s *Server) handleMessage(ctx context.Context, raw []byte) *responseEnvelope {
	var request requestEnvelope
	if err := json.Unmarshal(raw, &request); err != nil {
		return s.protocolError(nil, -32700, "parse error")
	}
	if request.JSONRPC != "2.0" || strings.TrimSpace(request.Method) == "" {
		return s.protocolError(request.ID, -32600, "invalid request")
	}

	switch request.Method {
	case "initialize":
		return s.handleInitialize(request)
	case "notifications/initialized":
		return nil
	case "ping":
		return s.result(request.ID, map[string]any{})
	case "tools/list":
		return s.result(request.ID, map[string]any{
			"tools": s.provider.Definitions(),
		})
	case "tools/call":
		return s.handleToolCall(ctx, request)
	default:
		return s.protocolError(request.ID, -32601, "method not found")
	}
}

func (s *Server) handleInitialize(request requestEnvelope) *responseEnvelope {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(request.Params, &params)

	version := s.NegotiateProtocolVersion(params.ProtocolVersion)

	return s.result(request.ID, map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{
				"listChanged": false,
			},
		},
		"serverInfo": map[string]any{
			"name":    s.cfg.Server.Name,
			"title":   s.cfg.Server.Title,
			"version": s.cfg.Server.Version,
		},
	})
}

func (s *Server) handleToolCall(ctx context.Context, request requestEnvelope) *responseEnvelope {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return s.protocolError(request.ID, -32602, "invalid params")
	}
	if strings.TrimSpace(params.Name) == "" {
		return s.protocolError(request.ID, -32602, "tool name is required")
	}

	result, isError, err := s.provider.Execute(ctx, params.Name, params.Arguments)
	if err != nil {
		if errors.Is(err, ErrUnknownTool) {
			return s.protocolError(request.ID, -32602, err.Error())
		}
		return s.protocolError(request.ID, -32603, err.Error())
	}

	textPayload, _ := json.Marshal(result)
	return s.result(request.ID, map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": string(textPayload),
			},
		},
		"structuredContent": result,
		"isError":           isError,
	})
}

var ErrUnknownTool = errors.New("unknown tool")

func (s *Server) result(id json.RawMessage, payload any) *responseEnvelope {
	if len(id) == 0 {
		return nil
	}
	return &responseEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Result:  payload,
	}
}

func (s *Server) protocolError(id json.RawMessage, code int, message string) *responseEnvelope {
	if len(id) == 0 {
		return nil
	}
	return &responseEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Error: &responseError{
			Code:    code,
			Message: fmt.Sprintf("%s: %s", s.cfg.Server.Name, message),
		},
	}
}
