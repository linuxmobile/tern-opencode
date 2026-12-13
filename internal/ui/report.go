package ui

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strings"
)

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
