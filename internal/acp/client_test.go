package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeServer struct {
	t      *testing.T
	in     *bufio.Scanner
	out    io.Writer
	mu     sync.Mutex
	notifs [][]byte
}

func newFakePair(t *testing.T) (*Client, *fakeServer) {
	clientIn, serverOut := io.Pipe()
	serverIn, clientOut := io.Pipe()
	t.Cleanup(func() {
		_ = clientOut.Close()
		_ = serverOut.Close()
	})
	client := newPipeClient(clientIn, clientOut)
	srv := &fakeServer{t: t, in: bufio.NewScanner(serverIn), out: serverOut}
	return client, srv
}

func (s *fakeServer) read() map[string]any {
	s.t.Helper()
	if !s.in.Scan() {
		s.t.Fatalf("server read: %v", s.in.Err())
	}
	var msg map[string]any
	if err := json.Unmarshal(s.in.Bytes(), &msg); err != nil {
		s.t.Fatalf("server parse: %v", err)
	}
	return msg
}

func (s *fakeServer) respond(id any, result any) {
	s.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	fmt.Fprintf(s.out, "%s\n", data)
}

func (s *fakeServer) respondError(id any, code int, message string) {
	s.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
	fmt.Fprintf(s.out, "%s\n", data)
}

func (s *fakeServer) notify(method string, params any) {
	s.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	fmt.Fprintf(s.out, "%s\n", data)
}

func (s *fakeServer) request(id any, method string, params any) {
	s.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	fmt.Fprintf(s.out, "%s\n", data)
}

func TestCallRoundTrip(t *testing.T) {
	client, srv := newFakePair(t)
	go func() {
		msg := srv.read()
		if msg["method"] != "session/new" {
			srv.t.Errorf("method = %v", msg["method"])
		}
		params := msg["params"].(map[string]any)
		if _, ok := params["mcpServers"]; !ok {
			srv.t.Error("mcpServers missing from lifecycle params")
		}
		srv.respond(msg["id"], map[string]any{
			"sessionId": "ses_1",
			"configOptions": []any{
				map[string]any{"id": "model", "currentValue": "p/m", "options": []any{}},
			},
		})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, opts, err := client.NewSession(ctx, "/tmp", nil)
	if err != nil {
		t.Fatal(err)
	}
	if id != "ses_1" || len(opts) != 1 || opts[0].ID != "model" {
		t.Fatalf("got %q %+v", id, opts)
	}
}

func TestRPCErrorAndMethodNotFound(t *testing.T) {
	client, srv := newFakePair(t)
	go func() {
		msg := srv.read()
		srv.respondError(msg["id"], -32601, "method not found")
	}()
	ctx := context.Background()
	err := client.CloseSession(ctx, "ses_x")
	if !IsMethodNotFound(err) {
		t.Fatalf("err = %v, want method not found", err)
	}
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != -32601 {
		t.Fatalf("typed error lost: %v", err)
	}
}

func TestUpdatesDispatchedInOrder(t *testing.T) {
	client, srv := newFakePair(t)
	var got []string
	done := make(chan struct{})
	client.SetUpdateHandler(func(u Update) {
		got = append(got, u.Body.Kind)
		if len(got) == 3 {
			close(done)
		}
	})
	srv.notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "a"}}})
	srv.notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1"}})
	srv.notify("session/update", map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": "usage_update", "used": 4, "size": 10}})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("updates not delivered")
	}
	want := []string{"agent_message_chunk", "tool_call", "usage_update"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestReverseRequestHandled(t *testing.T) {
	client, srv := newFakePair(t)
	client.SetReverseHandler(func(method string, params json.RawMessage) (any, error) {
		if method != "session/request_permission" {
			return nil, ErrMethodNotFound
		}
		return PermissionSelected("once"), nil
	})
	srv.request(7, "session/request_permission", map[string]any{"options": []any{}})
	reply := srv.read()
	if reply["id"] != float64(7) {
		t.Fatalf("id = %v", reply["id"])
	}
	result := reply["result"].(map[string]any)
	outcome := result["outcome"].(map[string]any)
	if outcome["optionId"] != "once" {
		t.Fatalf("result = %v", result)
	}
}

func TestReverseUnknownMethodAnswered32601(t *testing.T) {
	client, srv := newFakePair(t)
	client.SetReverseHandler(func(method string, params json.RawMessage) (any, error) {
		return nil, ErrMethodNotFound
	})
	srv.request(9, "fs/read_text_file", map[string]any{"path": "/etc/passwd"})
	reply := srv.read()
	errObj := reply["error"].(map[string]any)
	if errObj["code"] != float64(-32601) {
		t.Fatalf("error = %v", reply["error"])
	}
}

func TestCloseFailsPending(t *testing.T) {
	client, srv := newFakePair(t)
	errc := make(chan error, 1)
	go func() {
		errc <- client.CloseSession(context.Background(), "ses_x")
	}()
	srv.read()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errc:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("err = %v, want ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending call not failed")
	}
}

func TestContextCancel(t *testing.T) {
	client, srv := newFakePair(t)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := client.LoadSession(ctx, "ses_x", "/tmp", nil)
		errc <- err
	}()
	srv.read()
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("call not cancelled")
	}
}

func TestUpdateContentAccessors(t *testing.T) {
	raw := []byte(`{
		"sessionId": "s",
		"update": {"sessionUpdate": "tool_call_update", "toolCallId": "c1",
			"content": [{"type": "content", "content": {"type": "text", "text": "ok"}},
			            {"type": "diff", "path": "a.txt", "oldText": "x", "newText": "y"}]}
	}`)
	var upd Update
	if err := json.Unmarshal(raw, &upd); err != nil {
		t.Fatal(err)
	}
	items := upd.Body.Items()
	if len(items) != 2 || items[1].Path != "a.txt" || items[1].NewText != "y" {
		t.Fatalf("items = %+v", items)
	}
	chunkRaw := []byte(`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`)
	var chunk Update
	if err := json.Unmarshal(chunkRaw, &chunk); err != nil {
		t.Fatal(err)
	}
	if blk := chunk.Body.Chunk(); blk == nil || blk.Text != "hi" {
		t.Fatalf("chunk = %+v", blk)
	}
	childRaw := []byte(`{"sessionId":"s","update":{"sessionUpdate":"tool_call","_meta":{"opencode/child-session":{"id":"ses_c","parentID":"ses_p","depth":1}}}}`)
	var child Update
	if err := json.Unmarshal(childRaw, &child); err != nil {
		t.Fatal(err)
	}
	if meta := child.ChildSession(); meta == nil || meta.ID != "ses_c" || meta.ParentID != "ses_p" {
		t.Fatalf("child meta = %+v", meta)
	}
}

func TestLargeMessage(t *testing.T) {
	client, srv := newFakePair(t)
	big := strings.Repeat("x", 3<<20)
	go func() {
		msg := srv.read()
		srv.respond(msg["id"], map[string]any{"sessions": []any{
			map[string]any{"sessionId": "ses_big", "title": big},
		}})
	}()
	sessions, _, err := client.ListSessions(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || len(sessions[0].Title) != len(big) {
		t.Fatalf("large message truncated: got %d bytes", len(sessions[0].Title))
	}
}
