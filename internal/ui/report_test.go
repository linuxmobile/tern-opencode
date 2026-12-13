package ui

import (
	"encoding/base64"
	"io"
	"os"
	"strings"
	"testing"
)

func TestProgramResumeSeqSpecExamples(t *testing.T) {
	// Vectors from the Program Resume Protocol spec (rev 0.6), token
	// "dummy-token-replace-me".
	argv := []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"}
	got := programResumeSeq(74877, 1795543200, argv, "", "dummy-token-replace-me")
	want := "\x1b]7577;pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b\x1b\\"
	if got != want {
		t.Fatalf("nvim seq =\n%q\nwant\n%q", got, want)
	}
	got = programResumeSeq(74877, 1795543200, []string{"lazygit"}, "/home/user/src/project", "dummy-token-replace-me")
	want = "\x1b]7577;pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1\x1b\\"
	if got != want {
		t.Fatalf("lazygit seq =\n%q\nwant\n%q", got, want)
	}
	got = programClearSeq(74877, 1795543200, "dummy-token-replace-me")
	want = "\x1b]7577;pid=74877:time=1795543200:clear=1:mac=c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93\x1b\\"
	if got != want {
		t.Fatalf("clear seq =\n%q\nwant\n%q", got, want)
	}
}

func TestCaptureResumeTokenScrubsEnv(t *testing.T) {
	t.Setenv("OSC7577_TOKEN", "test-token-123")
	app := testApp()
	app.captureResumeToken()
	if app.resumeToken != "test-token-123" {
		t.Fatalf("token = %q", app.resumeToken)
	}
	if _, ok := os.LookupEnv("OSC7577_TOKEN"); ok {
		t.Fatal("token still in environment")
	}
}

func TestReportResumeForDedupes(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()

	app := testApp()
	app.resumeToken = "dummy-token-replace-me"
	app.exePath = "/usr/bin/topencode"
	app.cwd = "/tmp/ws"
	app.reportResumeFor("ses_1")
	app.reportResumeFor("ses_1")
	app.reportResumeFor("")
	app.reportResumeFor("")
	_ = w.Close()
	out, _ := io.ReadAll(r)
	s := string(out)
	if strings.Count(s, "argv=") != 1 || strings.Count(s, "clear=1") != 1 {
		t.Fatalf("reports = %q", s)
	}
	if !strings.Contains(s, "c2VzXzE=") {
		t.Fatalf("session id missing from argv b64 = %q", s)
	}
}

func TestSessionVarSeq(t *testing.T) {
	want := "\x1b]1337;SetUserVar=topencode_session_id=" + base64.StdEncoding.EncodeToString([]byte("ses_1")) + "\x1b\\"
	if got := sessionVarSeq("ses_1"); got != want {
		t.Fatalf("sessionVarSeq = %q want %q", got, want)
	}
}

func TestCwdSeq(t *testing.T) {
	if got := cwdSeq("/home/u/proj"); got != "\x1b]7;file:///home/u/proj\x1b\\" {
		t.Fatalf("cwdSeq = %q", got)
	}
	if got := cwdSeq("/tmp/my dir"); !strings.Contains(got, "my%20dir") {
		t.Fatalf("cwdSeq escaped = %q", got)
	}
}

func TestStateSeq(t *testing.T) {
	if got := stateSeq("clear", "", ""); got != "\x1b]7501;state=clear:app=topencode\x1b\\" {
		t.Fatalf("clear seq = %q", got)
	}
	blocked := stateSeq("blocked", "permission", "write")
	wantMsg := base64.StdEncoding.EncodeToString([]byte("write"))
	if !strings.Contains(blocked, "state=blocked:kind=permission:app=topencode:msg="+wantMsg) {
		t.Fatalf("blocked seq = %q", blocked)
	}
	long := stateSeq("error", "", strings.Repeat("x", 3000))
	if strings.Count(long, "eHh4") > 600 {
		t.Fatalf("msg not capped: %d bytes seq", len(long))
	}
}

func TestReportStateDedupes(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()

	app := testApp()
	app.reportState("working", "", "")
	app.reportState("working", "", "")
	app.reportState("idle", "", "")
	app.reportState("clear", "", "")
	_ = w.Close()
	out, _ := io.ReadAll(r)
	s := string(out)
	if strings.Count(s, "state=working") != 1 || strings.Count(s, "state=idle") != 1 || strings.Count(s, "state=clear") != 1 {
		t.Fatalf("reports = %q", s)
	}
}

func TestIsErrorNotice(t *testing.T) {
	for _, tc := range []struct {
		notice string
		want   bool
	}{
		{"ACP unavailable: boom", true},
		{"ACP start timed out", true},
		{"session error: bad", true},
		{"prompt error: bad", true},
		{"turn done · 1k in", false},
		{"", false},
	} {
		if got := isErrorNotice(tc.notice); got != tc.want {
			t.Errorf("isErrorNotice(%q) = %v want %v", tc.notice, got, tc.want)
		}
	}
}
