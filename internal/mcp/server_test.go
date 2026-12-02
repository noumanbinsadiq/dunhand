package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func run(t *testing.T, s *Server, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad output line %q", l)
		}
		res = append(res, m)
	}
	return res
}

func byID(rs []map[string]any, id float64) map[string]any {
	for _, r := range rs {
		if r["id"] == id {
			return r
		}
	}
	return nil
}

func testServer() *Server {
	return &Server{Name: "t", Version: "1", Tools: []Tool{{
		Name: "echo", Description: "echo", InputSchema: json.RawMessage(`{"type":"object"}`),
		Annotations: Annotations{ReadOnlyHint: true},
		Handler:     func(ctx context.Context, a json.RawMessage) Result { return Text("got " + string(a)) },
	}, {
		Name: "boom", Description: "panics", InputSchema: json.RawMessage(`{"type":"object"}`),
		Handler: func(ctx context.Context, a json.RawMessage) Result { panic("x") },
	}}}
}

func TestHandshake(t *testing.T) {
	rs := run(t, testServer(),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"a":1}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":5,"method":"nope"}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"missing"}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"boom"}}`,
		`not json`,
		`{"jsonrpc":"2.0","id":8,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`,
	)
	if len(rs) != 9 {
		t.Fatalf("want 9 responses (notification gets none), got %d", len(rs))
	}
	init := byID(rs, 1)["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" || init["serverInfo"].(map[string]any)["name"] != "t" {
		t.Fatalf("initialize: %v", init)
	}
	if _, ok := init["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatal("no tools capability")
	}
	tools := byID(rs, 2)["result"].(map[string]any)["tools"].([]any)
	first := tools[0].(map[string]any)
	if len(tools) != 2 || first["name"] != "echo" || first["inputSchema"] == nil || first["annotations"].(map[string]any)["readOnlyHint"] != true {
		t.Fatalf("tools/list: %v", tools)
	}
	call := byID(rs, 3)["result"].(map[string]any)
	if call["content"].([]any)[0].(map[string]any)["text"] != `got {"a":1}` || call["isError"] != nil {
		t.Fatalf("call: %v", call)
	}
	if byID(rs, 4)["result"] == nil {
		t.Fatal("ping")
	}
	if byID(rs, 5)["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatal("unknown method")
	}
	if byID(rs, 6)["error"].(map[string]any)["code"] != float64(-32602) {
		t.Fatal("unknown tool")
	}
	if byID(rs, 7)["result"].(map[string]any)["isError"] != true {
		t.Fatal("panic must become an error result")
	}
	if byID(rs, 8)["result"].(map[string]any)["protocolVersion"] != Versions[0] {
		t.Fatal("unknown version should fall back to newest")
	}
}

func TestCancel(t *testing.T) {
	started := make(chan struct{})
	s := &Server{Name: "t", Tools: []Tool{{Name: "slow", InputSchema: json.RawMessage(`{}`),
		Handler: func(ctx context.Context, a json.RawMessage) Result {
			close(started)
			<-ctx.Done()
			return Errorf("cancelled")
		}}}}
	pr, pw := io.Pipe()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() { s.Serve(context.Background(), pr, &out); close(done) }()
	pw.Write([]byte(`{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"slow"}}` + "\n"))
	<-started
	pw.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"a"}}` + "\n"))
	pw.Close()
	<-done
	if !strings.Contains(out.String(), "cancelled") {
		t.Fatalf("got %s", out.String())
	}
}
