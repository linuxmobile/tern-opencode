package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Service is a discovered running opencode server (its service.json
// record: url, pid, password).
type Service struct {
	URL      string
	Password string
	PID      int
	Version  string
}

// Client talks HTTP+SSE to one opencode server (v2 /api surface).
type Client struct {
	Base     string
	Username string
	Password string
	HTTP     *http.Client
}

// Event is one decoded SSE frame from /api/event.
type Event struct {
	ID   string          `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// Username is the service API basic-auth user (env override).
func Username() string {
	if user := os.Getenv("OPENCODE_SERVER_USERNAME"); user != "" {
		return user
	}
	return "opencode"
}

// Discover finds the user's running service via its state record.
// Liveness is the caller's Healthy probe, not the record's pid
// (a recycled pid would pass a kill(pid, 0) check).
func Discover() (*Service, error) {
	path := serviceJSONPath()
	if path == "" {
		return nil, fmt.Errorf("no state dir")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rec struct {
		URL      string `json:"url"`
		PID      int    `json:"pid"`
		Password string `json:"password"`
		Version  string `json:"version"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	if rec.URL == "" {
		return nil, fmt.Errorf("service record has no url")
	}
	return &Service{URL: strings.TrimRight(rec.URL, "/"), Password: rec.Password, PID: rec.PID, Version: rec.Version}, nil
}

func serviceJSONPath() string {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "opencode", "service.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state", "opencode", "service.json")
}

// NewClient builds a client for a discovered service.
func (s *Service) NewClient() *Client {
	return &Client{
		Base:     s.URL,
		Username: Username(),
		Password: s.Password,
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if c.Password != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	return c.HTTP.Do(req)
}

// Healthy reports whether the server answers the v2 session list.
func (c *Client) Healthy(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/api/session?limit=1", nil)
	if err != nil {
		return false
	}
	resp, err := c.do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// Subscribe streams /api/event until ctx is done, reconnecting with
// backoff. onEvent runs on the read goroutine; keep it fast.
func (c *Client) Subscribe(ctx context.Context, onEvent func(Event)) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		start := time.Now()
		err := c.subscribeOnce(ctx, onEvent)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			onEvent(Event{Type: "client.error", Data: json.RawMessage(fmt.Sprintf("%q", err.Error()))})
		}
		if time.Since(start) > 10*time.Second {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (c *Client) subscribeOnce(ctx context.Context, onEvent func(Event)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/api/event", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.Password != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	// No total timeout here: an event stream is open-ended and the
	// request context governs its lifetime.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("event stream status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return scanSSE(resp.Body, onEvent)
}

// maxSSEFrame bounds one SSE payload; larger frames are dropped.
const maxSSEFrame = 32 << 20

// scanSSE reads SSE frames (data: lines until a blank line) and
// delivers each JSON payload to onEvent. Comments (heartbeats) are
// dropped.
func scanSSE(r io.Reader, onEvent func(Event)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	var data strings.Builder
	flush := func() {
		if data.Len() == 0 {
			return
		}
		var ev Event
		if err := json.Unmarshal([]byte(data.String()), &ev); err == nil && ev.Type != "" {
			onEvent(ev)
		}
		data.Reset()
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			if data.Len() > maxSSEFrame {
				flush()
				continue
			}
			if data.Len() > 0 {
				data.WriteString("\n")
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flush()
	return scanner.Err()
}

// SessionID extracts the owning session id from an event payload,
// across the field spellings and nesting the v2 feed uses.
func (e Event) SessionID() string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(e.Data, &obj); err != nil {
		return ""
	}
	if sid := sessionIDIn(obj); sid != "" {
		return sid
	}
	for _, key := range []string{"form", "permission", "request", "session"} {
		raw, ok := obj[key]
		if !ok {
			continue
		}
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(raw, &nested); err == nil {
			if sid := sessionIDIn(nested); sid != "" {
				return sid
			}
		}
	}
	return ""
}

func sessionIDIn(obj map[string]json.RawMessage) string {
	for _, key := range []string{"sessionID", "sessionId", "session_id", "aggregateID"} {
		if raw, ok := obj[key]; ok {
			var s string
			if err := json.Unmarshal(raw, &s); err == nil && s != "" {
				return s
			}
		}
	}
	return ""
}
