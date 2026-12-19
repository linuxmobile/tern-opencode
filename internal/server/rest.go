package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ModelRef is a session's selected model (effort rides as variant).
type ModelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Variant    string `json:"variant,omitempty"`
}

// String renders the ref as provider/model for the bar selects.
func (r ModelRef) String() string {
	if r.ProviderID == "" {
		return r.ID
	}
	return r.ProviderID + "/" + r.ID
}

// Session is one v2 session record (lenient subset).
type Session struct {
	ID       string     `json:"id"`
	ParentID string     `json:"parentID"`
	Title    string     `json:"title"`
	Agent    string     `json:"agent"`
	Model    *ModelRef  `json:"model"`
	Cost     float64    `json:"cost"`
	Tokens   TokenUsage `json:"tokens"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Time struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
		Busy    int64 `json:"busy"`
		Idle    int64 `json:"idle"`
	} `json:"time"`
}

// Busy reports whether the session currently has a running turn:
// its last busy timestamp is newer than its last idle one.
func (s *Session) Busy() bool {
	return s.Time.Busy > 0 && s.Time.Busy > s.Time.Idle
}

// TokenUsage is a session's cumulative token accounting.
type TokenUsage struct {
	Input     int64 `json:"input"`
	Output    int64 `json:"output"`
	Reasoning int64 `json:"reasoning"`
	Cache     struct {
		Read  int64 `json:"read"`
		Write int64 `json:"write"`
	} `json:"cache"`
}

// PartTime carries a tool part's lifecycle timestamps (ms).
type PartTime struct {
	Created   int64 `json:"created"`
	Ran       int64 `json:"ran"`
	Completed int64 `json:"completed"`
}

// Part is one message content part (lenient subset).
type Part struct {
	Type     string         `json:"type"`
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Text     string         `json:"text"`
	State    *ToolPartState `json:"state"`
	Time     *PartTime      `json:"time"`
	Filename string         `json:"filename"`
	Mime     string         `json:"mime"`
	URL      string         `json:"url"`
	URI      string         `json:"uri"`
}

// MessageFile is one stored prompt attachment (inline data form).
type MessageFile struct {
	Data    string `json:"data"`
	Mime    string `json:"mime"`
	Name    string `json:"name"`
	URI     string `json:"uri"`
	Mention *struct {
		Start int    `json:"start"`
		End   int    `json:"end"`
		Text  string `json:"text"`
	} `json:"mention"`
}

// ToolPartState is a tool part's execution state.
type ToolPartState struct {
	Status   string          `json:"status"`
	Input    json.RawMessage `json:"input"`
	Content  []Part          `json:"content"`
	Error    json.RawMessage `json:"error"`
	Metadata json.RawMessage `json:"metadata"`
}

// MessageSkill is one inline skill a user message carried.
type MessageSkill struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// MessageError is an assistant message's stored error, v2 shape
// ({"type":"aborted","message":…}) or v1 shape
// ({"name":"MessageAbortedError","data":{"message":…}}).
type MessageError struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Message string `json:"message"`
	Data    struct {
		Message string `json:"message"`
	} `json:"data"`
}

// Aborted reports whether the error is an abort/interruption.
func (e *MessageError) Aborted() bool {
	return e != nil && (e.Type == "aborted" || e.Name == "MessageAbortedError")
}

// Message is one v2 session message (lenient subset).
type Message struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Agent    string          `json:"agent"`
	Model    *ModelRef       `json:"model"`
	Cost     float64         `json:"cost"`
	Tokens   TokenUsage      `json:"tokens"`
	Finish   string          `json:"finish"`
	Error    *MessageError   `json:"error"`
	Status   string          `json:"status"`
	Reason   string          `json:"reason"`
	Summary  string          `json:"summary"`
	Content  []Part          `json:"content"`
	Files    []MessageFile   `json:"files"`
	Skills   []MessageSkill  `json:"skills"`
	Metadata json.RawMessage `json:"metadata"`
	Native   json.RawMessage `json:"native"`
	Time     struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

// GetJSON fetches one JSON path (query string included by caller).
func (c *Client) GetJSON(ctx context.Context, path string, out any) error {
	return c.getJSON(ctx, path, out)
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) sendJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader *strings.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(data))
	} else {
		reader = strings.NewReader("{}")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: status %d", method, path, resp.StatusCode)
	}
	if out != nil && resp.ContentLength != 0 {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

type listResponse[T any] struct {
	Data []T `json:"data"`
}

type oneResponse[T any] struct {
	Data T `json:"data"`
}

// CreateSession creates a session located in dir.
func (c *Client) CreateSession(ctx context.Context, dir string) (*Session, error) {
	body := map[string]any{}
	if dir != "" {
		body["location"] = map[string]string{"directory": dir}
	}
	var resp oneResponse[Session]
	if err := c.sendJSON(ctx, http.MethodPost, "/api/session", body, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// GetSession fetches one session record.
func (c *Client) GetSession(ctx context.Context, id string) (*Session, error) {
	var resp oneResponse[Session]
	if err := c.getJSON(ctx, "/api/session/"+id, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// ListSessions lists recent sessions (one page is enough for the
// caller here; the server orders newest first).
func (c *Client) ListSessions(ctx context.Context) ([]Session, error) {
	var resp listResponse[Session]
	if err := c.getJSON(ctx, "/api/session?limit=100", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Messages returns the session's messages oldest first, following
// cursor pagination (the server caps limit at 200 per page).
func (c *Client) Messages(ctx context.Context, id string) ([]Message, error) {
	var out []Message
	cursor := ""
	for page := 0; page < 32; page++ {
		path := "/api/session/" + id + "/message?limit=200"
		if cursor == "" {
			path += "&order=asc"
		} else {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var resp struct {
			Data   []Message `json:"data"`
			Cursor struct {
				Next string `json:"next"`
			} `json:"cursor"`
		}
		if err := c.getJSON(ctx, path, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Data...)
		if resp.Cursor.Next == "" {
			return out, nil
		}
		cursor = resp.Cursor.Next
	}
	return nil, fmt.Errorf("messages: session %s exceeds 32 pages", id)
}

// PromptFile is one file attachment for a prompt.
type PromptFile struct {
	URI         string
	Name        string
	Data        string // base64 inline data, when URI is empty
	Mime        string
	MentionText string // "@token" as it appears in the prompt text
}

// utf16Len is s's length in UTF-16 code units, the wire's string unit.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// promptMention is the occurrence-th match of needle in text, as a
// UTF-16 range; each file is matched independently of the others.
func promptMention(text, needle string, occurrence int) (map[string]any, bool) {
	if needle == "" || occurrence < 0 {
		return nil, false
	}
	idx := -1
	for i := 0; i <= occurrence; i++ {
		next := strings.Index(text[idx+1:], needle)
		if next < 0 {
			return nil, false
		}
		idx += next + 1
	}
	return map[string]any{
		"start": utf16Len(text[:idx]),
		"end":   utf16Len(text[:idx+len(needle)]),
		"text":  needle,
	}, true
}

func promptAttachments(text string, files []PromptFile) []map[string]any {
	attachments := make([]map[string]any, 0, len(files))
	used := map[string]int{}
	for _, f := range files {
		entry := map[string]any{}
		if f.Data != "" {
			entry["uri"] = "data:" + f.Mime + ";base64," + f.Data
			entry["mime"] = f.Mime
		} else {
			entry["uri"] = f.URI
		}
		if f.Name != "" {
			entry["name"] = f.Name
		}
		if mention, ok := promptMention(text, f.MentionText, used[f.MentionText]); ok {
			entry["mention"] = mention
			used[f.MentionText]++
		}
		attachments = append(attachments, entry)
	}
	return attachments
}

func promptSkills(skills []string) []map[string]string {
	sk := make([]map[string]string, 0, len(skills))
	for _, s := range skills {
		sk = append(sk, map[string]string{"id": s})
	}
	return sk
}

// Prompt sends a prompt turn (enqueue; completion arrives via SSE).
func (c *Client) Prompt(ctx context.Context, id, text string, files []PromptFile, skills []string) error {
	body := map[string]any{"text": text}
	if len(files) > 0 {
		body["files"] = promptAttachments(text, files)
	}
	if len(skills) > 0 {
		body["skills"] = promptSkills(skills)
	}
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/prompt", body, nil)
}

// Command runs a named server command in the session; most
// commands send a prompt, so this returns before the agent
// finishes (completion arrives via SSE like Prompt).
func (c *Client) Command(ctx context.Context, id, name, text string, files []PromptFile, skills []string) error {
	body := map[string]any{"name": name, "text": text}
	if len(files) > 0 {
		body["files"] = promptAttachments(text, files)
	}
	if len(skills) > 0 {
		body["skills"] = promptSkills(skills)
	}
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/command", body, nil)
}

// Interrupt aborts the session's running turn.
func (c *Client) Interrupt(ctx context.Context, id string) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/interrupt", map[string]any{}, nil)
}

// Compact queues a steer summary of the session's history; it
// runs before the next model call, ahead of queued messages.
func (c *Client) Compact(ctx context.Context, id string) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/compact", map[string]any{}, nil)
}

// SetModel switches the session model (variant carries effort).
func (c *Client) SetModel(ctx context.Context, id string, ref ModelRef) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/model", map[string]any{"model": ref}, nil)
}

// RenameSession sets the session title.
func (c *Client) RenameSession(ctx context.Context, id, title string) error {
	return c.sendJSON(ctx, http.MethodPatch, "/api/session/"+id, map[string]any{"title": title}, nil)
}

// ForkSession creates a child session with this session's
// history; before bounds the copied history to that message.
func (c *Client) ForkSession(ctx context.Context, id, before string) (*Session, error) {
	body := map[string]any{}
	if before != "" {
		body["before"] = before
	}
	var resp oneResponse[Session]
	if err := c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/fork", body, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// GenerateText generates transient text from the session
// context without mutating session history.
func (c *Client) GenerateText(ctx context.Context, id, prompt string) (string, error) {
	var resp struct {
		Data struct {
			Text string `json:"text"`
		} `json:"data"`
	}
	if err := c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/generate", map[string]any{"prompt": prompt}, &resp); err != nil {
		return "", err
	}
	return resp.Data.Text, nil
}

// RevertStage stages reverting the session at a message.
func (c *Client) RevertStage(ctx context.Context, id, messageID string) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/revert/stage", map[string]any{"messageID": messageID}, nil)
}

// RevertCommit commits a staged revert.
func (c *Client) RevertCommit(ctx context.Context, id string) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/revert/commit", map[string]any{}, nil)
}

// ShellInfo is one shell command record from the shell service.
type ShellInfo struct {
	ID       string         `json:"id"`
	Status   string         `json:"status"`
	Command  string         `json:"command"`
	CWD      string         `json:"cwd"`
	Shell    string         `json:"shell"`
	File     string         `json:"file"`
	PID      int            `json:"pid"`
	Exit     float64        `json:"exit"`
	Signal   string         `json:"signal"`
	Metadata map[string]any `json:"metadata"`
	Time     struct {
		Started   int64 `json:"started"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

// SessionID is the session recorded on the shell, if any.
func (s ShellInfo) SessionID() string {
	id, _ := s.Metadata["sessionID"].(string)
	return id
}

// CallID is the tool call recorded on the shell, if any.
func (s ShellInfo) CallID() string {
	id, _ := s.Metadata["callID"].(string)
	return id
}

// ShellOutput is one page of a shell's captured combined output.
type ShellOutput struct {
	Output    string `json:"output"`
	Cursor    int    `json:"cursor"`
	Size      int    `json:"size"`
	Truncated bool   `json:"truncated"`
}

// shellLocation renders the optional location query of the shell routes.
func shellLocation(dir string) string {
	if dir == "" {
		return ""
	}
	return "?" + url.Values{"location[directory]": {dir}}.Encode()
}

// ListShells lists the running shell commands for a location.
func (c *Client) ListShells(ctx context.Context, dir string) ([]ShellInfo, error) {
	var resp struct {
		Data []ShellInfo `json:"data"`
	}
	if err := c.getJSON(ctx, "/api/shell"+shellLocation(dir), &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// GetShell fetches one shell command, running or retained.
func (c *Client) GetShell(ctx context.Context, id, dir string) (*ShellInfo, error) {
	var resp struct {
		Data ShellInfo `json:"data"`
	}
	if err := c.getJSON(ctx, "/api/shell/"+url.PathEscape(id)+shellLocation(dir), &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// ShellOutput pages a shell's captured output from an absolute byte cursor.
func (c *Client) ShellOutput(ctx context.Context, id, dir string, cursor, limit int) (ShellOutput, error) {
	q := url.Values{}
	if dir != "" {
		q.Set("location[directory]", dir)
	}
	if cursor > 0 {
		q.Set("cursor", strconv.Itoa(cursor))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/shell/" + url.PathEscape(id) + "/output"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var resp struct {
		Data ShellOutput `json:"data"`
	}
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return ShellOutput{}, err
	}
	return resp.Data, nil
}

// KillShell terminates a shell command and removes its retained output.
func (c *Client) KillShell(ctx context.Context, id, dir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.Base+"/api/shell/"+url.PathEscape(id)+shellLocation(dir), nil)
	if err != nil {
		return err
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("DELETE /api/shell/%s: status %d", id, resp.StatusCode)
	}
	return nil
}

// MCPServer is one configured MCP server and its live status.
type MCPServer struct {
	Name   string `json:"name"`
	Status struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	} `json:"status"`
}

// ListMCP lists configured MCP servers at dir with live status.
func (c *Client) ListMCP(ctx context.Context, dir string) ([]MCPServer, error) {
	q := url.Values{"location[directory]": {dir}}.Encode()
	var resp struct {
		Data []MCPServer `json:"data"`
	}
	if err := c.GetJSON(ctx, "/api/mcp?"+q, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// ListPermissions returns the session's pending permission requests.
func (c *Client) ListPermissions(ctx context.Context, id string) ([]json.RawMessage, error) {
	var resp struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := c.getJSON(ctx, "/api/session/"+id+"/permission", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// ListForms returns the session's pending forms.
func (c *Client) ListForms(ctx context.Context, id string) ([]json.RawMessage, error) {
	var resp struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := c.getJSON(ctx, "/api/session/"+id+"/form", &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// SetAgent switches the session agent (mode).
func (c *Client) SetAgent(ctx context.Context, id, agent string) error {
	return c.sendJSON(ctx, http.MethodPost, "/api/session/"+id+"/agent", map[string]any{"agent": agent}, nil)
}

// ReplyPermission answers a permission request: once|always|reject.
func (c *Client) ReplyPermission(ctx context.Context, sessionID, requestID, decision string) error {
	path := "/api/session/" + sessionID + "/permission/" + requestID + "/reply"
	return c.sendJSON(ctx, http.MethodPost, path, map[string]any{"decision": decision}, nil)
}

// ReplyForm answers a form (question) with a key→value answer map.
func (c *Client) ReplyForm(ctx context.Context, sessionID, formID string, answer map[string]any) error {
	path := "/api/session/" + sessionID + "/form/" + formID + "/reply"
	return c.sendJSON(ctx, http.MethodPost, path, map[string]any{"answer": answer}, nil)
}

// CancelForm dismisses a pending form.
func (c *Client) CancelForm(ctx context.Context, sessionID, formID string) error {
	path := "/api/session/" + sessionID + "/form/" + formID
	return c.sendJSON(ctx, http.MethodDelete, path, nil, nil)
}

var serveURLPattern = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)

// Spawn starts a private long-lived serve in dir with a random
// password and returns its client and process (caller stops it).
func Spawn(ctx context.Context, bin, dir string) (*Client, *exec.Cmd, error) {
	if bin == "" {
		return nil, nil, fmt.Errorf("no opencode binary")
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, nil, err
	}
	password := hex.EncodeToString(secret)
	cmd := exec.CommandContext(ctx, bin, "serve", "--port", "0", "--hostname", "127.0.0.1", "--log-level", "warn")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "OPENCODE_SERVER_PASSWORD="+password)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	base, err := readServeURL(ctx, stdout)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, nil, err
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	client := &Client{Base: base, Username: Username(), Password: password, HTTP: &http.Client{Timeout: 30 * time.Second}}
	return client, cmd, nil
}

func readServeURL(ctx context.Context, r interface{ Read([]byte) (int, error) }) (string, error) {
	type result struct {
		url string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			if loc := serveURLPattern.FindString(scanner.Text()); loc != "" {
				ch <- result{url: loc}
				return
			}
		}
		ch <- result{err: fmt.Errorf("serve exited before listening")}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		return res.url, res.err
	}
}
