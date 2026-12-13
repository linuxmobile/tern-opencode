package ui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// resumeMac computes the OSC 7577 mac over a report body and token.
func resumeMac(body, token string) string {
	sum := sha256.Sum256([]byte(body + ":" + token))
	return hex.EncodeToString(sum[:])
}

// programResumeSeq builds an OSC 7577 resume report for argv in cwd.
func programResumeSeq(pid int, now int64, argv []string, cwd, token string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s", pid, now, strings.Join(parts, ","))
	if cwd != "" {
		body += ":cwd=" + base64.StdEncoding.EncodeToString([]byte(cwd))
	}
	return "\x1b]7577;" + body + ":mac=" + resumeMac(body, token) + "\x1b\\"
}

// programClearSeq builds an OSC 7577 clear report.
func programClearSeq(pid int, now int64, token string) string {
	body := fmt.Sprintf("pid=%d:time=%d:clear=1", pid, now)
	return "\x1b]7577;" + body + ":mac=" + resumeMac(body, token) + "\x1b\\"
}

// captureResumeToken reads and scrubs the OSC 7577 token from the environment.
func (a *App) captureResumeToken() {
	a.resumeToken = os.Getenv("OSC7577_TOKEN")
	if a.resumeToken != "" {
		_ = os.Unsetenv("OSC7577_TOKEN")
	}
}

// reportResumeFor publishes the resume report for a session id, or clears
// it when id is empty. Reports repeat only when the session changes.
func (a *App) reportResumeFor(id string) {
	if a.resumeToken == "" {
		return
	}
	a.reportMu.Lock()
	if id == a.reportedSession {
		a.reportMu.Unlock()
		return
	}
	var seq string
	if id == "" {
		seq = programClearSeq(os.Getpid(), time.Now().Unix(), a.resumeToken)
	} else {
		if a.exePath == "" {
			a.reportMu.Unlock()
			return
		}
		seq = programResumeSeq(os.Getpid(), time.Now().Unix(), []string{a.exePath, "--session", id}, a.cwd, a.resumeToken)
	}
	if len(seq) > 2048 {
		debugf("report: resume sequence too long (%d bytes), skipped", len(seq))
		a.reportMu.Unlock()
		return
	}
	a.reportedSession = id
	a.reportMu.Unlock()
	a.writeOSC(seq)
}

// reportClearResume removes the resume record on a deliberate quit.
func (a *App) reportClearResume() {
	a.reportResumeFor("")
}

// sessionVarSeq builds the OSC 1337 user-var sequence naming the session.
func sessionVarSeq(id string) string {
	return "\x1b]1337;SetUserVar=topencode_session_id=" + base64.StdEncoding.EncodeToString([]byte(id)) + "\x1b\\"
}

// cwdSeq builds the OSC 7 working-directory sequence.
func cwdSeq(cwd string) string {
	u := (&url.URL{Scheme: "file", Path: cwd}).String()
	return "\x1b]7;" + u + "\x1b\\"
}

// stateSeq builds one OSC 7501 program-status record.
func stateSeq(state, kind, msg string) string {
	b := "state=" + state
	if kind != "" {
		b += ":kind=" + kind
	}
	b += ":app=topencode"
	if msg != "" {
		if len(msg) > 1536 {
			msg = msg[:1536]
		}
		b += ":msg=" + base64.StdEncoding.EncodeToString([]byte(msg))
	}
	return "\x1b]7501;" + b + "\x1b\\"
}

// writeOSC writes one escape sequence to the pane.
func (a *App) writeOSC(seq string) {
	a.writerMu.Lock()
	fmt.Fprint(os.Stdout, seq)
	a.writerMu.Unlock()
	debugf("report: %q", seq)
}

// reportSessionVar publishes the current session id to Tern.
func (a *App) reportSessionVar() {
	a.writeOSC(sessionVarSeq(a.getSession()))
}

// reportCwd publishes the workspace directory to Tern.
func (a *App) reportCwd() {
	a.writeOSC(cwdSeq(a.cwd))
}

// reportState emits an OSC 7501 record unless it repeats the last one.
func (a *App) reportState(state, kind, msg string) {
	seq := stateSeq(state, kind, msg)
	a.reportMu.Lock()
	if seq == a.lastReport {
		a.reportMu.Unlock()
		return
	}
	a.lastReport = seq
	a.reportMu.Unlock()
	a.writeOSC(seq)
}

// reportComputed emits the state implied by pending approvals, questions
// and the running turn.
func (a *App) reportComputed() {
	if pq := a.frontQuestion(); pq != nil {
		a.reportState("blocked", "question", pq.message)
		return
	}
	a.mu.Lock()
	var toolTitle string
	if len(a.approvals) > 0 {
		if tool := a.findToolLocked(a.approvals[0].toolCallID); tool != nil {
			toolTitle = tool.Title
		}
	}
	pending := len(a.approvals) > 0
	prompting := a.prompting
	a.mu.Unlock()
	switch {
	case pending:
		a.reportState("blocked", "permission", toolTitle)
	case prompting:
		a.reportState("working", "", "")
	default:
		a.reportState("idle", "", "")
	}
}

// isErrorNotice reports whether a turn-finish notice describes a failure.
func isErrorNotice(notice string) bool {
	for _, prefix := range []string{"ACP unavailable", "ACP start timed out", "session error:", "prompt error:"} {
		if strings.HasPrefix(notice, prefix) {
			return true
		}
	}
	return false
}
