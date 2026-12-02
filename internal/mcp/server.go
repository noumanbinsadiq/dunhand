// Package mcp is a small, dependency-free MCP server over stdio (JSON-RPC 2.0, one message per line).
// It implements initialize, ping, tools/list, tools/call and notifications/cancelled.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// Supported protocol versions, newest first.
var Versions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type Annotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

type Content struct {
	Type     string `json:"type"` // text | image
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type Result struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

func Text(s string) Result { return Result{Content: []Content{{Type: "text", Text: s}}} }
func Errorf(f string, a ...any) Result {
	return Result{Content: []Content{{Type: "text", Text: fmt.Sprintf(f, a...)}}, IsError: true}
}

type Handler func(ctx context.Context, args json.RawMessage) Result

type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations Annotations     `json:"annotations"`
	Handler     Handler         `json:"-"`
}

type Server struct {
	Name, Version, Instructions string
	Tools                       []Tool

	out     io.Writer
	wmu     sync.Mutex
	cmu     sync.Mutex
	cancels map[string]context.CancelFunc
	wg      sync.WaitGroup
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Serve reads requests from r and writes responses to w until r ends.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	s.out = w
	s.cancels = map[string]context.CancelFunc{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			s.send(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		s.dispatch(ctx, req)
	}
	s.wg.Wait()
	return sc.Err()
}

func (s *Server) send(v response) {
	b, _ := json.Marshal(v)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.out.Write(append(b, '\n'))
}

func (s *Server) reply(id json.RawMessage, result any) {
	s.send(response{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *Server) fail(id json.RawMessage, code int, msg string) {
	s.send(response{JSONRPC: "2.0", ID: id, Error: &rpcError{code, msg}})
}

func (s *Server) dispatch(ctx context.Context, req request) {
	isNote := len(req.ID) == 0
	if req.JSONRPC != "2.0" {
		if !isNote {
			s.fail(req.ID, -32600, "invalid request: jsonrpc must be \"2.0\"")
		}
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		v := Versions[0]
		for _, x := range Versions {
			if x == p.ProtocolVersion {
				v = x
			}
		}
		s.reply(req.ID, map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": s.Name, "version": s.Version},
			"instructions":    s.Instructions,
		})
	case "ping":
		s.reply(req.ID, map[string]any{})
	case "tools/list":
		s.reply(req.ID, map[string]any{"tools": s.Tools})
	case "tools/call":
		s.call(ctx, req)
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		json.Unmarshal(req.Params, &p)
		s.cmu.Lock()
		if c := s.cancels[string(p.RequestID)]; c != nil {
			c()
		}
		s.cmu.Unlock()
	default:
		if !isNote {
			s.fail(req.ID, -32601, "method not found: "+req.Method)
		}
	}
}

func (s *Server) call(ctx context.Context, req request) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
		s.fail(req.ID, -32602, "invalid params: need a tool name")
		return
	}
	var tool *Tool
	for i := range s.Tools {
		if s.Tools[i].Name == p.Name {
			tool = &s.Tools[i]
		}
	}
	if tool == nil {
		s.fail(req.ID, -32602, "unknown tool: "+p.Name)
		return
	}
	if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
		p.Arguments = json.RawMessage("{}")
	}
	cctx, cancel := context.WithCancel(ctx)
	key := string(req.ID)
	s.cmu.Lock()
	s.cancels[key] = cancel
	s.cmu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.cmu.Lock()
			delete(s.cancels, key)
			s.cmu.Unlock()
			cancel()
		}()
		var res Result
		func() {
			defer func() {
				if r := recover(); r != nil {
					res = Errorf("internal error in %s: %v", tool.Name, r)
				}
			}()
			res = tool.Handler(cctx, p.Arguments)
		}()
		if res.Content == nil {
			res.Content = []Content{}
		}
		s.reply(req.ID, res)
	}()
}
