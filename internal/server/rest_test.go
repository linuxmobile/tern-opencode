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

func TestMessagesPagination(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			_, _ = io.WriteString(w, `{"data":[{"id":"m1","type":"user","text":"one"}],"cursor":{"next":"cur+1="}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"m2","type":"user","text":"two"}],"cursor":{"next":""}}`)
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	msgs, err := c.Messages(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m1" || msgs[1].ID != "m2" {
		t.Fatalf("msgs = %+v", msgs)
	}
	if len(paths) != 2 || !strings.Contains(paths[0], "limit=200") || !strings.Contains(paths[0], "order=asc") {
		t.Fatalf("page requests = %v", paths)
	}
	if !strings.Contains(paths[1], "cursor=cur%2B1%3D") || strings.Contains(paths[1], "order=") {
		t.Fatalf("second page = %q, want escaped cursor without order", paths[1])
	}
}

func TestShellRoutes(t *testing.T) {
	var methods, paths, queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/output"):
			_, _ = io.WriteString(w, `{"location":{"directory":"/tmp/ws"},"data":{"output":"one\ntwo\n","cursor":8,"size":8,"truncated":false}}`)
		case r.URL.Path == "/api/shell":
			_, _ = io.WriteString(w, `{"location":{"directory":"/tmp/ws"},"data":[{"id":"sh_1","status":"running","command":"sleep 9","cwd":"/tmp/ws","metadata":{"sessionID":"ses_1","callID":"call_1"},"time":{"started":10}}]}`)
		default:
			_, _ = io.WriteString(w, `{"location":{"directory":"/tmp/ws"},"data":{"id":"sh_1","status":"exited","command":"sleep 9","cwd":"/tmp/ws","exit":3,"metadata":{},"time":{"started":10,"completed":20}}}`)
		}
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	ctx := context.Background()
	list, err := c.ListShells(ctx, "/tmp/ws")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "sh_1" || list[0].SessionID() != "ses_1" || list[0].CallID() != "call_1" {
		t.Fatalf("list = %+v", list)
	}
	if !strings.Contains(queries[0], "location%5Bdirectory%5D=%2Ftmp%2Fws") {
		t.Fatalf("list query = %q", queries[0])
	}
	info, err := c.GetShell(ctx, "sh_1", "/tmp/ws")
	if err != nil || info.Status != "exited" || info.Exit != 3 {
		t.Fatalf("get = %+v err=%v", info, err)
	}
	page, err := c.ShellOutput(ctx, "sh_1", "/tmp/ws", 8, 1024)
	if err != nil || page.Output != "one\ntwo\n" || page.Cursor != 8 {
		t.Fatalf("output = %+v err=%v", page, err)
	}
	if !strings.Contains(queries[2], "cursor=8") || !strings.Contains(queries[2], "limit=1024") || !strings.Contains(queries[2], "location%5Bdirectory%5D=%2Ftmp%2Fws") {
		t.Fatalf("output query = %q", queries[2])
	}
	if err := c.KillShell(ctx, "sh_1", "/tmp/ws"); err != nil {
		t.Fatal(err)
	}
	if methods[3] != http.MethodDelete || paths[3] != "/api/shell/sh_1" || !strings.Contains(queries[3], "location%5Bdirectory%5D") {
		t.Fatalf("delete = %s %s?%s", methods[3], paths[3], queries[3])
	}
}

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
	if err := c.Prompt(ctx, "ses_1", "describe @target/test-img.png please", []PromptFile{{Data: "aGVsbG8=", Mime: "image/png", Name: "test-img.png", MentionText: "@target/test-img.png"}}, nil); err != nil {
		t.Fatal(err)
	}
	var fileBody struct {
		Files []struct {
			URI     string `json:"uri"`
			Mime    string `json:"mime"`
			Name    string `json:"name"`
			Mention *struct {
				Start int    `json:"start"`
				End   int    `json:"end"`
				Text  string `json:"text"`
			} `json:"mention"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(gotBody), &fileBody); err != nil {
		t.Fatal(err)
	}
	if len(fileBody.Files) != 1 || fileBody.Files[0].URI != "data:image/png;base64,aGVsbG8=" || fileBody.Files[0].Name != "test-img.png" {
		t.Fatalf("file body = %+v", fileBody.Files)
	}
	m := fileBody.Files[0].Mention
	if m == nil || m.Start != 9 || m.End != 29 || m.Text != "@target/test-img.png" {
		t.Fatalf("mention = %+v", m)
	}
	if err := c.Prompt(ctx, "ses_1", "@pasted-image-1.png @pasted-image-2.png describe", []PromptFile{
		{Data: "QQ==", Mime: "image/png", Name: "pasted-image-1.png", MentionText: "@pasted-image-1.png"},
		{Data: "Qg==", Mime: "image/png", Name: "pasted-image-2.png", MentionText: "@pasted-image-2.png"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(gotBody), &fileBody); err != nil {
		t.Fatal(err)
	}
	if len(fileBody.Files) != 2 || fileBody.Files[0].Name != "pasted-image-1.png" || fileBody.Files[1].Name != "pasted-image-2.png" {
		t.Fatalf("files = %+v", fileBody.Files)
	}
	m1, m2 := fileBody.Files[0].Mention, fileBody.Files[1].Mention
	if m1 == nil || m1.Start != 0 || m1.End != 19 || m1.Text != "@pasted-image-1.png" {
		t.Fatalf("mention1 = %+v", m1)
	}
	if m2 == nil || m2.Start != 20 || m2.End != 39 || m2.Text != "@pasted-image-2.png" {
		t.Fatalf("mention2 = %+v", m2)
	}
	if err := c.ReplyPermission(ctx, "ses_1", "per_1", "once"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotBody, `"once"`) {
		t.Fatalf("reply body = %s", gotBody)
	}
}

func TestCommand(t *testing.T) {
	var gotPath, gotMethod, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	files := []PromptFile{{Data: "QQ==", Mime: "image/png", Name: "pasted-image-1.png", MentionText: "@pasted-image-1.png"}}
	if err := c.Command(context.Background(), "ses_1", "init", "@pasted-image-1.png focus", files, []string{"sk1"}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/session/ses_1/command" {
		t.Fatalf("command request = %s %s", gotMethod, gotPath)
	}
	var body struct {
		Name  string `json:"name"`
		Text  string `json:"text"`
		Files []struct {
			URI     string `json:"uri"`
			Name    string `json:"name"`
			Mention *struct {
				Start int    `json:"start"`
				End   int    `json:"end"`
				Text  string `json:"text"`
			} `json:"mention"`
		} `json:"files"`
		Skills []struct {
			ID string `json:"id"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatal(err)
	}
	if body.Name != "init" || body.Text != "@pasted-image-1.png focus" {
		t.Fatalf("body name/text = %q %q", body.Name, body.Text)
	}
	if len(body.Files) != 1 || body.Files[0].URI != "data:image/png;base64,QQ==" || body.Files[0].Name != "pasted-image-1.png" {
		t.Fatalf("files = %+v", body.Files)
	}
	if m := body.Files[0].Mention; m == nil || m.Start != 0 || m.End != 19 || m.Text != "@pasted-image-1.png" {
		t.Fatalf("mention = %+v", body.Files[0].Mention)
	}
	if len(body.Skills) != 1 || body.Skills[0].ID != "sk1" {
		t.Fatalf("skills = %+v", body.Skills)
	}
}

func TestRenameAndFork(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPatch:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/fork"):
			_, _ = io.WriteString(w, `{"data":{"id":"ses_2"}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	ctx := context.Background()
	if err := c.RenameSession(ctx, "ses_1", "New Title"); err != nil {
		t.Fatal(err)
	}
	sess, err := c.ForkSession(ctx, "ses_1", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.ID != "ses_2" {
		t.Fatalf("fork session = %+v", sess)
	}
	if len(got) != 2 || got[0] != `PATCH /api/session/ses_1 {"title":"New Title"}` || got[1] != `POST /api/session/ses_1/fork {}` {
		t.Fatalf("requests = %v", got)
	}
}

func TestRevert(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/revert/stage"):
			_, _ = io.WriteString(w, `{"data":{"messageID":"m1","files":[]}}`)
		case strings.HasSuffix(r.URL.Path, "/revert/commit"):
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	ctx := context.Background()
	if err := c.RevertStage(ctx, "ses_1", "m1"); err != nil {
		t.Fatal(err)
	}
	if err := c.RevertCommit(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	want0 := `POST /api/session/ses_1/revert/stage {"messageID":"m1"}`
	want1 := `POST /api/session/ses_1/revert/commit {}`
	if len(got) != 2 || got[0] != want0 || got[1] != want1 {
		t.Fatalf("requests = %v", got)
	}
}

func TestCompact(t *testing.T) {
	var gotPath, gotMethod, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"msg_c1","type":"compaction","delivery":"steer"}}`)
	}))
	defer srv.Close()

	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	if err := c.Compact(context.Background(), "ses_1"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/session/ses_1/compact" {
		t.Fatalf("compact request = %s %s", gotMethod, gotPath)
	}
	if gotBody != "{}" {
		t.Fatalf("compact body = %q", gotBody)
	}
}

func TestSessionBusy(t *testing.T) {
	cases := []struct {
		busy, idle int64
		want       bool
	}{
		{0, 0, false},
		{100, 0, true},
		{100, 50, true},
		{100, 200, false},
		{100, 100, false},
	}
	for _, tc := range cases {
		s := &Session{}
		s.Time.Busy, s.Time.Idle = tc.busy, tc.idle
		if got := s.Busy(); got != tc.want {
			t.Fatalf("Busy(busy=%d idle=%d) = %v, want %v", tc.busy, tc.idle, got, tc.want)
		}
	}
}

func TestPromptAttachmentsMentionsIndependentOfOrder(t *testing.T) {
	text := "@main.go and an emoji 😀 then @shot.png"
	files := []PromptFile{
		{Data: "QQ==", Mime: "image/png", Name: "shot.png", MentionText: "@shot.png"},
		{Data: "Qg==", Mime: "text/plain", Name: "main.go", MentionText: "@main.go"},
	}
	atts := promptAttachments(text, files)
	shot, _ := atts[0]["mention"].(map[string]any)
	main, _ := atts[1]["mention"].(map[string]any)
	if main == nil || main["start"] != 0 || main["end"] != 8 {
		t.Fatalf("main mention = %+v", main)
	}
	if shot == nil || shot["start"] != 30 || shot["end"] != 39 {
		t.Fatalf("shot mention = %+v", shot)
	}
}
