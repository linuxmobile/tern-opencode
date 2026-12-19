package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	server "github.com/linuxmobile/tern-opencode/internal/server"
)

// maxToolInput bounds one tool's accumulated input fragments.
const maxToolInput = 8 << 20

// inferToolName guesses a tool's name from its input shape when the
// called event carries none (snapshot parts carry the real name).
func inferToolName(input map[string]any) string {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := input[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("command"):
		return "bash"
	case has("todos"):
		return "todowrite"
	case has("questions"):
		return "question"
	case has("oldText", "newText"):
		return "edit"
	case has("content"):
		return "write"
	case has("pattern"):
		return "grep"
	case has("url"):
		return "webfetch"
	case has("prompt"):
		return "task"
	case has("path", "filePath"):
		return "read"
	default:
		return "tool"
	}
}

type textEventData struct {
	SessionID string           `json:"sessionID"`
	MessageID string           `json:"assistantMessageID"`
	Ordinal   int              `json:"ordinal"`
	Delta     string           `json:"delta"`
	Text      string           `json:"text"`
	Assistant string           `json:"agent"`
	Model     *server.ModelRef `json:"model"`
}

// structuredError reads the message out of a Session.StructuredError
// payload (an object on the wire, a bare string in older builds).
func structuredError(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Message != "" {
		return obj.Message
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

// catalogEvents are server events that change the model/mode/skill/command
// catalog; they carry no session id, so they are handled before matching.
func catalogEvent(typ string) bool {
	switch typ {
	case "command.updated", "agent.updated", "skill.updated", "model.updated", "provider.updated", "config.updated":
		return true
	}
	return false
}

// textEvent reports whether typ streams reply or reasoning text.
func textEvent(typ string) bool {
	switch typ {
	case "session.text.started", "session.text.delta", "session.text.ended",
		"session.reasoning.started", "session.reasoning.delta", "session.reasoning.ended":
		return true
	}
	return false
}

// applyTextEvent decodes the delta before locking and folds it into the
// matching transcript under a short lock; it is the per-token path.
func (a *App) applyTextEvent(ev server.Event) {
	var d textEventData
	if err := json.Unmarshal(ev.Data, &d); err != nil {
		return
	}
	kind := EntryReply
	if strings.Contains(ev.Type, "reasoning") {
		kind = EntryThought
	}
	key := fmt.Sprintf("%s#%d", d.MessageID, d.Ordinal)
	a.mu.Lock()
	target := &a.model
	if a.viewingChild != "" && d.SessionID == a.viewingChild {
		target = &a.childModel
	} else if d.SessionID == "" || d.SessionID != a.getSession() {
		a.mu.Unlock()
		return
	}
	if strings.HasSuffix(ev.Type, ".ended") {
		target.FinishStreamingKey(kind, key, d.Text)
	} else {
		target.AppendChunk(kind, key, d.Delta)
	}
	a.mu.Unlock()
	a.render()
}

func (a *App) applyServiceEvent(ev server.Event) {
	if catalogEvent(ev.Type) {
		a.reloadCatalogSoon()
		return
	}
	if textEvent(ev.Type) {
		a.applyTextEvent(ev)
		return
	}
	if shellEventType(ev.Type) {
		a.applyShellEvent(ev)
		return
	}
	sid := ev.SessionID()
	isChild := false
	a.mu.Lock()
	target := &a.model
	matched := sid != "" && sid == a.getSession()
	if a.viewingChild != "" && sid == a.viewingChild {
		target = &a.childModel
		isChild = true
		matched = true
	}
	if !matched {
		switch ev.Type {
		case "permission.replied", "form.replied", "form.cancelled":
			// Done-events may carry no session id; they match by
			// request/form id against the pending lists instead.
		case "permission.asked", "form.created":
			// A subagent's request: surface it in the parent so it
			// can be answered at all.
			target = &a.model
		default:
			a.mu.Unlock()
			return
		}
	}
	var (
		finishLocal   bool
		usageNotice   string
		changedReport bool
		skipRender    bool
		finishedTool  *Tool
		finishedID    string
	)
	switch ev.Type {
	case "session.tool.input.delta":
		var d struct {
			ID    string `json:"id"`
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.ID != "" {
			if a.toolInputs == nil {
				a.toolInputs = map[string]string{}
			}
			if len(a.toolInputs[d.ID]) < maxToolInput {
				a.toolInputs[d.ID] += d.Delta
			}
		}
		skipRender = true
	case "session.tool.input.started":
		var d struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.ID != "" && d.Name != "" {
			if a.toolNames == nil {
				a.toolNames = map[string]string{}
			}
			a.toolNames[d.ID] = d.Name
		}
		skipRender = true
	case "session.tool.input.ended":
		skipRender = true
	case "session.tool.called":
		var d struct {
			ID    string          `json:"id"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.ID != "" {
			raw := d.Input
			if len(raw) == 0 && a.toolInputs != nil {
				raw = json.RawMessage(a.toolInputs[d.ID])
			}
			name := a.toolNames[d.ID]
			if name == "" {
				name = "tool"
				var inputObj map[string]any
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &inputObj)
					name = inferToolName(inputObj)
				}
			}
			target.ApplyToolEvent(d.ID, name, raw, "in_progress")
			delete(a.toolInputs, d.ID)
			delete(a.toolNames, d.ID)
		}
	case "session.tool.success", "session.tool.failed":
		var d struct {
			ID      string `json:"id"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				URI  string `json:"uri"`
				Mime string `json:"mime"`
				Name string `json:"name"`
			} `json:"content"`
			Error    json.RawMessage `json:"error"`
			Metadata json.RawMessage `json:"metadata"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.ID != "" {
			status := "completed"
			if ev.Type == "session.tool.failed" {
				status = "failed"
			}
			var out strings.Builder
			var media []entryAttachment
			for _, c := range d.Content {
				switch c.Type {
				case "text":
					out.WriteString(c.Text)
				case "file":
					if att, ok := mediaFromURI(c.Name, c.URI, c.Mime); ok {
						media = append(media, att)
					}
				}
			}
			if msg := structuredError(d.Error); msg != "" {
				if out.Len() > 0 {
					out.WriteString("\n")
				}
				out.WriteString(msg)
			}
			var meta struct {
				Exit      int    `json:"exit"`
				SessionID string `json:"sessionID"`
				Status    string `json:"status"`
				ShellID   string `json:"shellID"`
				PID       int    `json:"pid"`
				Files     []struct {
					File  string `json:"file"`
					Patch string `json:"patch"`
				} `json:"files"`
			}
			if len(d.Metadata) > 0 {
				_ = json.Unmarshal(d.Metadata, &meta)
			}
			finishedTool = target.FinishToolEvent(d.ID, status, out.String(), media, meta.Exit, meta.Exit != 0)
			finishedID = d.ID
			delete(a.toolInputs, d.ID)
			delete(a.toolNames, d.ID)
			if finishedTool != nil && meta.SessionID != "" {
				finishedTool.ChildID = meta.SessionID
				finishedTool.ChildRunning = meta.Status == "running"
			}
			if finishedTool != nil && meta.ShellID != "" {
				finishedTool.ShellID = meta.ShellID
				finishedTool.ShellPID = meta.PID
				finishedTool.ShellRunning = meta.Status == "running"
				a.noteShellToolLocked(finishedTool)
			}
			if finishedTool != nil {
				for _, f := range meta.Files {
					if f.Patch != "" {
						finishedTool.Diff = stripPatchPreamble(f.Patch)
						finishedTool.DiffPath = f.File
						break
					}
				}
			}
		}
	case "session.execution.started":
		target.Working = true
	case "session.execution.succeeded", "session.idle":
		target.FinishStreaming()
		target.Working = false
		if !isChild && a.prompting {
			finishLocal = true
			usageNotice = a.svcUsageNoticeLocked()
		}
	case "session.execution.interrupted":
		for i := len(target.Entries) - 1; i >= 0; i-- {
			if e := &target.Entries[i]; e.Kind == EntryReply && e.Streaming {
				e.Interrupted = true
				break
			}
		}
		target.FinishStreaming()
		target.Working = false
		if !isChild && a.prompting {
			finishLocal = true
			usageNotice = a.svcUsageNoticeLocked()
		}
	case "session.execution.failed":
		target.FinishStreaming()
		target.Working = false
		if !isChild && a.prompting {
			finishLocal = true
			var d struct {
				Error json.RawMessage `json:"error"`
			}
			_ = json.Unmarshal(ev.Data, &d)
			if msg := structuredError(d.Error); msg != "" {
				usageNotice = "prompt error: " + msg
			} else {
				usageNotice = a.svcUsageNoticeLocked()
			}
		}
	case "session.status":
		var d struct {
			Status struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"status"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil {
			switch d.Status.Type {
			case "busy":
				target.Working = true
			case "retry":
				if d.Status.Message != "" && d.Status.Message != a.lastRetry {
					a.lastRetry = d.Status.Message
					target.AddNotice(d.Status.Message)
				}
			case "idle":
				target.Working = false
			}
		}
	case "session.usage.updated":
		if !isChild {
			target.Cost = usageCost(ev.Data)
		}
	case "session.step.ended", "session.step.failed":
		var d struct {
			Tokens *server.TokenUsage `json:"tokens"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.Tokens != nil && !isChild {
			a.lastStepUsage = *d.Tokens
			a.haveUsage = true
			used := contextTokens(*d.Tokens)
			if target.ContextSize > 0 && used > target.ContextSize {
				used = target.ContextSize
			}
			target.ContextUsed = used
			target.addStepTokens(*d.Tokens, 0)
		}
	case "session.agent.selected":
		var d struct {
			Agent string `json:"agent"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.Agent != "" {
			target.Mode = d.Agent
		}
	case "session.model.selected":
		var d struct {
			Model *server.ModelRef `json:"model"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.Model != nil {
			target.Model = d.Model.String()
			if d.Model.Variant != "" {
				target.Effort = d.Model.Variant
			}
			if target == &a.model {
				a.refreshContextSizeLocked()
			}
		}
	case "session.step.started":
		var d textEventData
		if err := json.Unmarshal(ev.Data, &d); err == nil && d.Model != nil {
			target.Model = d.Model.String()
			if target == &a.model {
				a.refreshContextSizeLocked()
			}
		}
	case "permission.asked":
		a.applyPermissionAskedLocked(target, ev.Data)
		changedReport = true
	case "permission.replied":
		a.applyPermissionRepliedLocked(target, ev.Data)
		changedReport = true
	case "form.created":
		a.applyFormCreatedLocked(ev.Data)
		changedReport = true
	case "form.replied", "form.cancelled":
		a.applyFormDoneLocked(ev.Data)
		changedReport = true
	case "session.compaction.started", "session.compaction.delta", "session.compaction.ended", "session.compaction.failed":
		if !isChild {
			a.applyCompactionLocked(target, ev)
		}
	case "session.retry.scheduled":
		if !isChild {
			var d struct {
				Message string          `json:"message"`
				DelayMs int64           `json:"delayMs"`
				Attempt int             `json:"attempt"`
				Error   json.RawMessage `json:"error"`
			}
			_ = json.Unmarshal(ev.Data, &d)
			text := structuredError(d.Error)
			if text == "" {
				text = d.Message
			}
			if text != "" && d.Attempt > 1 {
				text = fmt.Sprintf("%s (attempt %d)", text, d.Attempt)
			}
			if text != "" && !strings.HasPrefix(text, "Retrying") {
				text = "Retrying: " + text
			}
			if text != "" && text != a.lastRetry {
				a.lastRetry = text
				target.AddNotice(text)
			}
		}
	case "session.deleted":
		if !isChild && sid == a.getSession() {
			target.AddNotice("This session was deleted.")
			target.Working = false
			a.prompting = false
			a.queue = nil
		}
	case "session.title.updated", "session.renamed":
		var d struct {
			Title   string `json:"title"`
			Session struct {
				Title string `json:"title"`
			} `json:"session"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil {
			title := d.Title
			if title == "" {
				title = d.Session.Title
			}
			if title != "" {
				target.Title = title
			}
		}
	}
	a.mu.Unlock()
	if finishedTool != nil {
		a.registerToolBlobsOffLock(target, finishedID)
		a.mu.Lock()
		target.touchEntries()
		a.mu.Unlock()
	}
	if finishLocal {
		a.finishPrompt(usageNotice)
		return
	}
	if changedReport {
		a.reportComputed()
	}
	if skipRender {
		return
	}
	a.render()
}

func (a *App) svcUsageNoticeLocked() string {
	if !a.haveUsage {
		return ""
	}
	u := a.lastStepUsage
	return fmt.Sprintf("turn done · %s in, %s out, %s cached",
		shortTokens(u.Input), shortTokens(u.Output), shortTokens(u.Cache.Read))
}

// contextTokens sizes the context a step leaves behind, as Tern's own
// session view counts it: everything the request read and wrote.
func contextTokens(u server.TokenUsage) int {
	return int(u.Input + u.Output + u.Reasoning + u.Cache.Read + u.Cache.Write)
}

func usageCost(data json.RawMessage) float64 {
	var probe struct {
		Cost float64 `json:"cost"`
	}
	_ = json.Unmarshal(data, &probe)
	return probe.Cost
}

func (a *App) applyCompactionLocked(m *Model, ev server.Event) {
	kind := strings.ToLower(ev.Type)
	if strings.HasSuffix(kind, ".started") {
		if text := compactionNotice(m, kind, ""); text != a.lastCompact {
			a.lastCompact = text
			m.AddNotice(text)
		}
		return
	}
	if strings.HasSuffix(kind, ".delta") {
		var d struct {
			Text  string `json:"text"`
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(ev.Data, &d); err == nil {
			if d.Text != "" {
				a.compactionBuf += d.Text
			} else {
				a.compactionBuf += d.Delta
			}
		}
		return
	}
	if strings.HasSuffix(kind, ".failed") {
		a.compactionBuf = ""
		a.lastCompact = ""
		m.AddNotice("Context compaction failed.")
		return
	}
	if strings.HasSuffix(kind, ".ended") {
		var d struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(ev.Data, &d)
		summary := d.Text
		if summary == "" {
			summary = a.compactionBuf
		}
		a.compactionBuf = ""
		m.CompactedFrom = m.ContextUsed
		m.CompactedAtMs = timeNowMs()
		m.CompactedTo = 0
		// The context the next request opens with is the summary plus
		// the kept tail; the compaction's own usage is not it.
		m.ContextUsed = 0
		a.lastStepUsage = server.TokenUsage{}
		a.haveUsage = false
		if text := compactionNotice(m, kind, summary); text != a.lastCompact {
			a.lastCompact = text
			m.AddNotice(text)
		}
	}
}

type permissionRequest struct {
	ID        string          `json:"id"`
	SessionID string          `json:"sessionID"`
	Action    string          `json:"action"`
	Resources []string        `json:"resources"`
	Metadata  json.RawMessage `json:"metadata"`
	Message   string          `json:"message"`
	Source    *struct {
		MessageID string `json:"messageID"`
		ID        string `json:"id"`
	} `json:"source"`
}

func parsePermissionRequest(data json.RawMessage) (permissionRequest, bool) {
	var direct permissionRequest
	if err := json.Unmarshal(data, &direct); err == nil && direct.ID != "" {
		return direct, true
	}
	var wrapped struct {
		Permission *permissionRequest `json:"permission"`
		Request    *permissionRequest `json:"request"`
	}
	if err := json.Unmarshal(data, &wrapped); err == nil {
		if wrapped.Permission != nil {
			return *wrapped.Permission, true
		}
		if wrapped.Request != nil {
			return *wrapped.Request, true
		}
	}
	return permissionRequest{}, false
}

func (a *App) applyPermissionAskedLocked(m *Model, data json.RawMessage) {
	req, ok := parsePermissionRequest(data)
	if !ok {
		return
	}
	for _, p := range a.approvals {
		if p.serverID == req.ID {
			return
		}
	}
	toolID := ""
	if req.Source != nil {
		toolID = req.Source.ID
	}
	if toolID == "" {
		toolID = "perm-" + req.ID
	}
	name := req.Action
	var metaObj map[string]any
	if len(req.Metadata) > 0 {
		_ = json.Unmarshal(req.Metadata, &metaObj)
		for _, k := range []string{"toolName", "tool", "name"} {
			if s, ok := metaObj[k].(string); ok && s != "" {
				name = s
				break
			}
		}
	}
	tool := m.ApplyToolEvent(toolID, name, nil, "pending")
	tool.Awaiting = true
	if tool.Title == "" {
		tool.Title = req.Action
	}
	a.approvals = append(a.approvals, &pendingApproval{
		toolCallID: toolID,
		serverID:   req.ID,
		sessionID:  req.SessionID,
		options: []ApprovalOption{
			{ID: "once", Kind: "allow_once", Name: "Allow once"},
			{ID: "always", Kind: "allow_always", Name: "Allow always"},
			{ID: "reject", Kind: "reject_once", Name: "Reject"},
		},
	})
}

func (a *App) applyPermissionRepliedLocked(m *Model, data json.RawMessage) {
	var d struct {
		ID        string `json:"id"`
		RequestID string `json:"requestID"`
		Decision  string `json:"decision"`
		Reply     string `json:"reply"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	reqID := d.ID
	if reqID == "" {
		reqID = d.RequestID
	}
	decision := d.Decision
	if decision == "" {
		decision = d.Reply
	}
	for i, p := range a.approvals {
		if p.serverID == reqID {
			a.approvals = append(a.approvals[:i], a.approvals[i+1:]...)
			if tool := findToolIn(m, p.toolCallID); tool != nil {
				tool.Awaiting = false
				switch decision {
				case "once":
					tool.Approved = "once"
				case "always":
					tool.Approved = "always"
				case "reject":
					tool.Approved = "denied"
				}
				m.touchEntries()
			}
			return
		}
	}
}

type formField struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Custom      bool   `json:"custom"`
	Options     []struct {
		Value       string `json:"value"`
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

type formInfo struct {
	ID        string          `json:"id"`
	SessionID string          `json:"sessionID"`
	Title     string          `json:"title"`
	Fields    []formField     `json:"fields"`
	Metadata  json.RawMessage `json:"metadata"`
}

func (a *App) applyFormCreatedLocked(data json.RawMessage) {
	var d struct {
		Form formInfo `json:"form"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	a.applyFormInfoLocked(d.Form)
}

// applyFormInfoLocked adds a pending form once, from an event or the
// REST resync.
func (a *App) applyFormInfoLocked(f formInfo) {
	if f.ID == "" {
		return
	}
	for _, pq := range a.questions {
		if pq.formID == f.ID {
			return
		}
	}
	pq := &pendingQuestion{
		formID:    f.ID,
		sessionID: f.SessionID,
		message:   f.Title,
		answers:   map[string]any{},
		other:     map[string]string{},
		answer:    make(chan questionAnswer, 1),
	}
	for _, f := range f.Fields {
		item := QuestionPrompt{
			ID:          f.Key,
			Prompt:      f.Title,
			Description: f.Description,
			Multi:       f.Type == "multiselect",
			HasOther:    f.Custom || len(f.Options) == 0,
		}
		if item.Prompt == "" {
			item.Prompt = f.Key
		}
		for _, o := range f.Options {
			label := o.Label
			if label == "" {
				label = o.Value
			}
			item.Choices = append(item.Choices, Choice{Value: o.Value, Label: label, Detail: o.Description})
		}
		pq.items = append(pq.items, item)
	}
	if len(pq.items) > 0 {
		a.questions = append(a.questions, pq)
	}
}

func (a *App) applyFormDoneLocked(data json.RawMessage) {
	var d struct {
		Form struct {
			ID string `json:"id"`
		} `json:"form"`
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	formID := d.ID
	if formID == "" {
		formID = d.Form.ID
	}
	for i, pq := range a.questions {
		if pq.formID == formID {
			a.questions = append(a.questions[:i], a.questions[i+1:]...)
			return
		}
	}
}
