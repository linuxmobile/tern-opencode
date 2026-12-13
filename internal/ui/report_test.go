package ui

import (
	"encoding/base64"
	"io"
	"os"
	"strings"
	"testing"
)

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
