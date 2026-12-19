package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	protocolVersion = "2024-11-05"
	serverName      = "audio-studio"
	serverVersion   = "0.2.1"
	maxRPCBytes     = 1 << 20
)

// ErrMCPDisabled is returned when invoking --mcp while Settings.MCPEnabled is false.
var ErrMCPDisabled = errors.New("MCP server is disabled: enable 'MCP Server (--mcp)' in Audio Studio Settings first")

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolHandler func(ctx context.Context, args json.RawMessage) (any, error)

// Server implements a pure-Go stdio JSON-RPC 2.0 MCP server with Open/Closed tool registration.
type Server struct {
	backend  Backend
	handlers map[string]toolHandler
}

// NewServer constructs the Audio Studio MCP server and registers all domain tools.
func NewServer(backend Backend) *Server {
	s := &Server{
		backend:  backend,
		handlers: make(map[string]toolHandler),
	}
	s.registerAnalyzeTools()
	s.registerLibraryTools()
	s.registerTriggerTools()
	s.registerV02Tools()
	return s
}

// CheckOptIn enforces the Default-Deny Opt-In Invariant before serving MCP requests.
func CheckOptIn(enabled bool) error {
	if !enabled {
		return ErrMCPDisabled
	}
	return nil
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 messages from r and writes responses to w.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxRPCBytes)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		resp, shouldReply := s.HandleLine(ctx, line)
		if shouldReply {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

// HandleLine dispatches one JSON-RPC 2.0 request line and returns the response if an ID was present.
func (s *Server) HandleLine(ctx context.Context, line []byte) (rpcResponse, bool) {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		}, true
	}
	isNotif := len(req.ID) == 0 || string(req.ID) == "null"
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
			},
		}, !isNotif
	case "notifications/initialized", "initialized":
		return rpcResponse{}, false
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, !isNotif
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": ToolCatalog()},
		}, !isNotif
	case "tools/call":
		return s.handleToolCall(ctx, req.ID, req.Params), !isNotif
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}, !isNotif
	}
}

func (s *Server) handleToolCall(ctx context.Context, id json.RawMessage, raw json.RawMessage) rpcResponse {
	var p toolCallParams
	if err := json.Unmarshal(raw, &p); err != nil || p.Name == "" {
		return rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32602, Message: "invalid tool call params"}}
	}
	fn, ok := s.handlers[p.Name]
	if !ok {
		return rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32601, Message: "unknown tool: " + p.Name}}
	}
	res, err := fn(ctx, p.Arguments)
	if err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			},
		}
	}
	payload, _ := json.MarshalIndent(res, "", "  ")
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(payload)}},
		},
	}
}
