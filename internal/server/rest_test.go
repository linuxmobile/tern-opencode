package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRestRoundTrip(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/session":
			_, _ = io.WriteString(w, `{"data":{"id":"ses_1","location":{"directory":"/tmp/ws"}}}`)
		case strings.HasSuffix(r.URL.Path, "/prompt"):
			_, _ = io.WriteString(w, `{"data":{"id":"msg_1","type":"user"}}`)
		case strings.HasSuffix(r.URL.Path, "/permission/per_1/reply"):
			_, _ = io.WriteString(w, `{"data":true}`)
		default:
			_, _ = io.WriteString(w, `{"data":[]}`)
		}
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	ctx := context.Background()
	sess, err := c.CreateSession(ctx, "/tmp/ws")
	if err != nil {
		t.Fatal(err)
	}
	if sess.ID != "ses_1" || gotPath != "/api/session" || !strings.Contains(gotBody, "/tmp/ws") {
		t.Fatalf("create = %+v path=%s body=%s", sess, gotPath, gotBody)
	}
	if gotAuth == "" {
		t.Fatal("missing basic auth header")
	}
	if err := c.Prompt(ctx, "ses_1", "hello", []PromptFile{{URI: "file:///tmp/a.txt", Name: "a.txt"}}, []string{"skill1"}); err != nil {
		t.Fatal(err)
	}
	var promptBody map[string]any
	if err := json.Unmarshal([]byte(gotBody), &promptBody); err != nil {
		t.Fatal(err)
	}
	if promptBody["text"] != "hello" {
		t.Fatalf("prompt body = %v", promptBody)
	}
	if err := c.ReplyPermission(ctx, "ses_1", "per_1", "once"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotBody, `"once"`) {
		t.Fatalf("reply body = %s", gotBody)
	}
}
