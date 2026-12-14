package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrMethodNotFound = errors.New("acp: method not found")
var ErrClosed = errors.New("acp: client closed")

// RPCError is a JSON-RPC error response.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("acp rpc %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("acp rpc %d", e.Code)
}

// IsMethodNotFound reports whether err is a -32601 response.
func IsMethodNotFound(err error) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && rpcErr.Code == -32601
}

type pendingCall struct {
	ch chan callResult
}

type callResult struct {
	result json.RawMessage
	err    error
}

type ringBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > 16<<10 {
		r.buf = append([]byte{}, r.buf[len(r.buf)-(16<<10):]...)
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

// Client speaks ACP to one `opencode acp` process.
type Client struct {
	in        io.Reader
	out       io.Writer
	outCloser io.Closer
	closer    func() error
	record    io.Writer
	recordMu  sync.Mutex

	mu        sync.Mutex
	writeMu   sync.Mutex
	pending   map[string]*pendingCall
	nextID    int
	closed    bool
	stderr    *ringBuffer
	cmd       *exec.Cmd
	version   string
	onUpdate  func(Update)
	onReverse func(method string, params json.RawMessage) (any, error)
	onClose   func()
	done      chan struct{}
	doneOnce  sync.Once
	closeOnce sync.Once
	closeErr  error
}

func newPipeClient(in io.Reader, out io.Writer) *Client {
	c := &Client{
		in:      in,
		out:     out,
		pending: map[string]*pendingCall{},
		version: "dev",
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Start spawns `bin acp` and returns a connected client.
func Start(ctx context.Context, bin, version string) (*Client, error) {
	cmd := exec.CommandContext(ctx, bin, "acp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	ring := &ringBuffer{}
	cmd.Stderr = ring
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := newPipeClient(stdout, stdin)
	c.cmd = cmd
	c.stderr = ring
	c.version = version
	c.outCloser = stdin
	c.closer = func() error {
		_ = stdin.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
			return nil
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			return <-done
		}
	}
	return c, nil
}

// Record copies every ACP line, incoming or outgoing, to w ("< " and "> "
// prefixes), for debugging a client against a real agent.
func (c *Client) Record(w io.Writer) {
	c.recordMu.Lock()
	defer c.recordMu.Unlock()
	c.record = w
}

func (c *Client) recordLine(prefix string, line []byte) {
	c.recordMu.Lock()
	defer c.recordMu.Unlock()
	if c.record == nil {
		return
	}
	_, _ = c.record.Write(append(append([]byte(prefix), line...), '\n'))
}

// SetUpdateHandler registers the session/update sink. It runs on the read
// goroutine in wire order and must not block.
func (c *Client) SetUpdateHandler(fn func(Update)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onUpdate = fn
}

// SetReverseHandler registers the server-request sink. Returning
// ErrMethodNotFound answers -32601; other errors answer -32603.
func (c *Client) SetReverseHandler(fn func(method string, params json.RawMessage) (any, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onReverse = fn
}

// SetCloseHandler registers the sink called when the read loop ends
// (the agent process went away or its output closed).
func (c *Client) SetCloseHandler(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onClose = fn
}

// StderrTail returns the process stderr tail, for diagnostics.
func (c *Client) StderrTail() string {
	if c.stderr == nil {
		return ""
	}
	return c.stderr.String()
}

func (c *Client) signalDone() {
	c.doneOnce.Do(func() { close(c.done) })
}

func (c *Client) failPending() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	pending := c.pending
	c.pending = map[string]*pendingCall{}
	c.mu.Unlock()
	for _, p := range pending {
		p.ch <- callResult{err: ErrClosed}
	}
}

// Close shuts the client down and fails pending calls. It reaps the
// child process even when the read loop already marked the client
// closed, and is safe to call more than once.
func (c *Client) Close() error {
	c.mu.Lock()
	already := c.closed
	c.mu.Unlock()
	if !already {
		c.failPending()
		c.signalDone()
	}
	c.closeOnce.Do(func() {
		if c.outCloser != nil {
			_ = c.outCloser.Close()
		}
		if c.closer != nil {
			c.closeErr = c.closer()
		}
	})
	return c.closeErr
}

type wireMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

func (c *Client) readLoop() {
	defer func() {
		c.failPending()
		c.signalDone()
		c.mu.Lock()
		fn := c.onClose
		c.mu.Unlock()
		if fn != nil {
			fn()
		}
	}()
	reader := bufio.NewReaderSize(c.in, 64<<10)
	for {
		raw, readErr := reader.ReadBytes('\n')
		line := []byte(strings.TrimSpace(string(raw)))
		if len(line) > 0 {
			c.recordLine("< ", line)
			var msg wireMessage
			if json.Unmarshal(line, &msg) == nil {
				switch {
				case msg.Method == "session/update" && len(msg.ID) == 0:
					var upd Update
					if err := json.Unmarshal(msg.Params, &upd); err == nil {
						c.mu.Lock()
						fn := c.onUpdate
						c.mu.Unlock()
						if fn != nil {
							fn(upd)
						}
					}
				case msg.Method != "" && len(msg.ID) > 0:
					go c.serveReverse(msg)
				case len(msg.ID) > 0:
					key := string(msg.ID)
					c.mu.Lock()
					p, ok := c.pending[key]
					if ok {
						delete(c.pending, key)
					}
					c.mu.Unlock()
					if ok {
						if msg.Error != nil {
							p.ch <- callResult{err: msg.Error}
						} else {
							p.ch <- callResult{result: msg.Result}
						}
					}
				}
			}
		}
		if readErr != nil {
			return
		}
	}
}

func (c *Client) serveReverse(msg wireMessage) {
	c.mu.Lock()
	fn := c.onReverse
	c.mu.Unlock()
	var result any
	var rpcErr *RPCError
	if fn == nil {
		rpcErr = &RPCError{Code: -32601, Message: "method not found"}
	} else {
		r, err := fn(msg.Method, msg.Params)
		switch {
		case errors.Is(err, ErrMethodNotFound):
			rpcErr = &RPCError{Code: -32601, Message: "method not found"}
		case err != nil:
			rpcErr = &RPCError{Code: -32603, Message: err.Error()}
		default:
			result = r
		}
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	_ = c.writeRaw(resp)
}

func (c *Client) writeRaw(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.recordLine("> ", data[:len(data)-1])
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.out.Write(data)
	return err
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	c.nextID++
	id := c.nextID
	key := strconv.Itoa(id)
	p := &pendingCall{ch: make(chan callResult, 1)}
	c.pending[key] = p
	c.mu.Unlock()

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.writeRaw(req); err != nil {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case res := <-p.ch:
		return res.result, res.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-c.done:
		return nil, ErrClosed
	}
}

func (c *Client) notify(method string, params any) error {
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		req["params"] = params
	}
	return c.writeRaw(req)
}

type sessionResult struct {
	SessionID     string          `json:"sessionId"`
	ConfigOptions []ConfigOption  `json:"configOptions"`
	Modes         json.RawMessage `json:"modes,omitempty"`
}

func lifecycleParams(cwd string, addDirs []string) map[string]any {
	params := map[string]any{"cwd": cwd, "mcpServers": []any{}}
	if len(addDirs) > 0 {
		params["additionalDirectories"] = addDirs
	}
	return params
}

// Initialize performs the ACP handshake.
func (c *Client) Initialize(ctx context.Context) (*InitializeResult, error) {
	params := map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "topencode", "version": c.version},
		"clientCapabilities": map[string]any{
			"fs":          map[string]any{"readTextFile": true, "writeTextFile": true},
			"terminal":    false,
			"elicitation": map[string]any{"form": map[string]any{}},
			"session":     map[string]any{"compaction": true},
			"_meta":       map[string]any{"terminal-auth": true},
		},
	}
	raw, err := c.call(ctx, "initialize", params)
	if err != nil {
		return nil, err
	}
	var res InitializeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// NewSession creates a session in cwd.
func (c *Client) NewSession(ctx context.Context, cwd string, addDirs []string) (string, []ConfigOption, error) {
	raw, err := c.call(ctx, "session/new", lifecycleParams(cwd, addDirs))
	if err != nil {
		return "", nil, err
	}
	var res sessionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", nil, err
	}
	return res.SessionID, res.ConfigOptions, nil
}

// LoadSession loads a session, replaying its history as updates.
func (c *Client) LoadSession(ctx context.Context, id, cwd string, addDirs []string) ([]ConfigOption, error) {
	params := lifecycleParams(cwd, addDirs)
	params["sessionId"] = id
	raw, err := c.call(ctx, "session/load", params)
	if err != nil {
		return nil, err
	}
	var res sessionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.ConfigOptions, nil
}

// ResumeSession reattaches a session without replaying history.
func (c *Client) ResumeSession(ctx context.Context, id, cwd string, addDirs []string) ([]ConfigOption, error) {
	params := lifecycleParams(cwd, addDirs)
	params["sessionId"] = id
	raw, err := c.call(ctx, "session/resume", params)
	if err != nil {
		return nil, err
	}
	var res sessionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.ConfigOptions, nil
}

// ForkSession forks a session in cwd.
func (c *Client) ForkSession(ctx context.Context, id, cwd string) (string, []ConfigOption, error) {
	params := lifecycleParams(cwd, nil)
	params["sessionId"] = id
	raw, err := c.call(ctx, "session/fork", params)
	if err != nil {
		return "", nil, err
	}
	var res sessionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", nil, err
	}
	return res.SessionID, res.ConfigOptions, nil
}

// ListSessions returns one page of sessions, optionally filtered by cwd.
func (c *Client) ListSessions(ctx context.Context, cwd, cursor string) ([]SessionInfo, string, error) {
	params := map[string]any{}
	if cwd != "" {
		params["cwd"] = cwd
	}
	if cursor != "" {
		params["cursor"] = cursor
	}
	raw, err := c.call(ctx, "session/list", params)
	if err != nil {
		return nil, "", err
	}
	var res struct {
		Sessions   []SessionInfo `json:"sessions"`
		NextCursor string        `json:"nextCursor,omitempty"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, "", err
	}
	return res.Sessions, res.NextCursor, nil
}

// CloseSession detaches a session; the stored session survives.
func (c *Client) CloseSession(ctx context.Context, id string) error {
	_, err := c.call(ctx, "session/close", map[string]any{"sessionId": id})
	return err
}

// DeleteSession ends and removes a session.
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	_, err := c.call(ctx, "session/delete", map[string]any{"sessionId": id})
	return err
}

// Prompt sends one prompt and waits for its result. Updates arrive via the
// update handler. Cancelling ctx sends session/cancel and returns ctx.Err.
func (c *Client) Prompt(ctx context.Context, sessionID string, blocks []Block) (*PromptResult, error) {
	raw, err := c.call(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    blocks,
	})
	if ctx.Err() != nil {
		_ = c.Cancel(sessionID)
		if err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	var res PromptResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// Cancel interrupts the active prompt of a session.
func (c *Client) Cancel(sessionID string) error {
	return c.notify("session/cancel", map[string]any{"sessionId": sessionID})
}

// SetConfigOption sets one config option (model, effort, mode).
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID, value string) error {
	_, err := c.call(ctx, "session/set_config_option", map[string]any{
		"sessionId": sessionID, "configId": configID, "value": value,
	})
	return err
}

// SetMode sets the session mode (primary agent).
func (c *Client) SetMode(ctx context.Context, sessionID, modeID string) error {
	_, err := c.call(ctx, "session/set_mode", map[string]any{
		"sessionId": sessionID, "modeId": modeID,
	})
	return err
}
