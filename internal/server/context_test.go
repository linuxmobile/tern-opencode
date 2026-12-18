package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContextEndpoints(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/context/usage"):
			_, _ = io.WriteString(w, `{"data":{"sessionID":"ses_1","throughSeq":42,"estimatedTotal":11000,"window":{"measured":11000,"limit":200000,"compactionTrigger":170000,"reserve":30000,"model":{"id":"m1","providerID":"p1"}},"cache":{"last":{"input":500,"cacheRead":10000,"cacheWrite":500},"session":{"input":2000,"cacheRead":18000,"cacheWrite":1000},"misses":2},"media":{"count":1,"bytes":2048,"dims":[{"width":800,"height":600,"mime":"image/png"}]},"prompt":{"source":"live","system":[{"label":"Base harness prompt","source":"core/system","chars":1808,"tokens":452,"text":"sys text"}],"tools":[{"label":"edit","source":"tool/edit","chars":100,"tokens":25}]},"buckets":[{"id":"shell","tokens":5600,"count":3,"items":[{"id":"i1","label":"cargo test","tokens":3000,"chars":9000,"ref":{"kind":"part","messageID":"m1","partID":"p1","toolName":"bash"}}]}],"steps":[{"seq":7,"prompt":11000,"input":500,"cacheRead":10000,"delta":2000,"primary":"shell","label":"run"}]}}`)
		case strings.HasSuffix(r.URL.Path, "/context/raw"):
			_, _ = io.WriteString(w, `{"data":{"sessionID":"ses_1","throughSeq":42,"source":"live","model":{"id":"m1","providerID":"p1"},"measuredPrompt":11000,"parts":[{"index":0,"slot":"system","wire":"system[0]","role":"system","category":"baseline","title":"Base harness prompt","chars":1808,"tokens":452,"offsetTokens":0,"ref":{"kind":"system","source":"core/system"},"text":"sys text"},{"index":3,"slot":"messages","wire":"messages[1]","role":"assistant","category":"shell","title":"cargo test","chars":9000,"tokens":3000,"offsetTokens":1200,"ref":{"kind":"part","messageID":"m1","partID":"p1"}}]}}`)
		case strings.Contains(r.URL.Path, "/message/"):
			_, _ = io.WriteString(w, `{"data":{"id":"m1","type":"assistant","content":[{"type":"tool","id":"p1","name":"bash","state":{"status":"completed","input":{"command":"cargo test"},"content":[{"type":"text","text":"ok"}],"error":{"message":"boom"}}}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}

	u, err := c.ContextUsage(context.Background(), "ses_1", true)
	if err != nil {
		t.Fatal(err)
	}
	if u.Window.Measured != 11000 || u.Window.Limit != 200000 || u.Window.Model == nil || u.Window.Model.String() != "p1/m1" {
		t.Fatalf("window = %+v", u.Window)
	}
	if len(u.Buckets) != 1 || u.Buckets[0].Items[0].Ref.MessageID != "m1" || u.Buckets[0].Items[0].Ref.PartID != "p1" {
		t.Fatalf("buckets = %+v", u.Buckets)
	}
	if len(u.Prompt.System) != 1 || u.Prompt.System[0].Text != "sys text" || len(u.Steps) != 1 || u.Steps[0].Primary != "shell" {
		t.Fatalf("prompt/steps = %+v %+v", u.Prompt, u.Steps)
	}
	if u.Cache.Misses != 2 || u.Media.Count != 1 || len(u.Media.Dims) != 1 || u.Media.Dims[0].Width != 800 {
		t.Fatalf("cache/media = %+v %+v", u.Cache, u.Media)
	}

	raw, err := c.ContextRaw(context.Background(), "ses_1", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Parts) != 2 || raw.Parts[0].Slot != "system" || raw.Parts[1].Ref.PartID != "p1" || raw.MeasuredPrompt != 11000 {
		t.Fatalf("raw = %+v", raw)
	}

	msg, err := c.SessionMessage(context.Background(), "ses_1", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Content) != 1 || msg.Content[0].Name != "bash" || msg.Content[0].State == nil || len(msg.Content[0].State.Error) == 0 {
		t.Fatalf("message = %+v", msg)
	}

	joined := strings.Join(paths, " ")
	for _, want := range []string{"/api/experimental/session/ses_1/context/usage?includeText=true", "/api/experimental/session/ses_1/context/raw?includePrompt=true", "/api/session/ses_1/message/m1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("paths %q missing %q", joined, want)
		}
	}
}
