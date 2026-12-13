package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanSSE(t *testing.T) {
	input := ": heartbeat\n" +
		"data: {\"id\":\"evt_1\",\"type\":\"server.connected\",\"data\":{}}\n\n" +
		"data: {\"id\":\"evt_2\",\"type\":\"session.text.delta\",\n" +
		"data: \"data\":{\"sessionID\":\"ses_x\",\"delta\":\"hi\"}}\n\n"
	var got []Event
	if err := scanSSE(strings.NewReader(input), func(ev Event) { got = append(got, ev) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Type != "server.connected" || got[1].Type != "session.text.delta" {
		t.Fatalf("events = %+v", got)
	}
	if sid := got[1].SessionID(); sid != "ses_x" {
		t.Fatalf("session id = %q", sid)
	}
}

func TestEventSessionIDShapes(t *testing.T) {
	for _, payload := range []string{
		`{"sessionID":"ses_a"}`,
		`{"sessionId":"ses_b"}`,
		`{"aggregateID":"ses_c"}`,
		`{"other":1}`,
	} {
		ev := Event{Data: json.RawMessage(payload)}
		got := ev.SessionID()
		switch {
		case strings.Contains(payload, "ses_a") && got != "ses_a":
			t.Fatalf("%s -> %q", payload, got)
		case strings.Contains(payload, "ses_b") && got != "ses_b":
			t.Fatalf("%s -> %q", payload, got)
		case strings.Contains(payload, "ses_c") && got != "ses_c":
			t.Fatalf("%s -> %q", payload, got)
		case !strings.Contains(payload, "ses_") && got != "":
			t.Fatalf("%s -> %q, want empty", payload, got)
		}
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	if _, err := Discover(); err == nil {
		t.Fatal("missing record discovered")
	}
	recDir := filepath.Join(dir, "opencode")
	if err := os.MkdirAll(recDir, 0o755); err != nil {
		t.Fatal(err)
	}
	record := fmt.Sprintf(`{"id":"x","version":"2.5.1","url":"http://127.0.0.1:4096/","pid":%d,"password":"secret"}`, os.Getpid())
	if err := os.WriteFile(filepath.Join(recDir, "service.json"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, err := Discover()
	if err != nil {
		t.Fatal(err)
	}
	if svc.URL != "http://127.0.0.1:4096" || svc.Password != "secret" {
		t.Fatalf("svc = %+v", svc)
	}
	// A record whose pid is long dead still discovers: liveness is
	// the Healthy probe's job, not a kill(pid, 0) guess.
	dead := fmt.Sprintf(`{"url":"http://127.0.0.1:4096","pid":2147483647,"password":"x"}`)
	if err := os.WriteFile(filepath.Join(recDir, "service.json"), []byte(dead), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, err = Discover()
	if err != nil {
		t.Fatal(err)
	}
	if svc.Password != "x" {
		t.Fatalf("svc = %+v", svc)
	}
}
