package ui

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	server "github.com/linuxmobile/tern-opencode/internal/server"
)

// buildSnapshot fills m's entries from a session's messages in
// chronological order (oldest first, as Messages returns them).
// Unknown part types are skipped; empty reasoning parts (encrypted
// provider content) produce no entry.
func buildSnapshot(m *Model, msgs []server.Message) {
	m.Entries = nil
	m.resetCache()
	for _, msg := range msgs {
		switch msg.Type {
		case "user":
			text := msg.Text
			var atts []entryAttachment
			for _, part := range msg.Content {
				switch part.Type {
				case "text":
					text += part.Text
				case "file":
					name := part.Filename
					if name == "" {
						name = part.Name
					}
					if name == "" {
						name = "file"
					}
					att := entryAttachment{Name: name, Mime: part.Mime}
					uri := part.URI
					if uri == "" {
						uri = part.URL
					}
					if data, mime, ok := parseDataURI(uri); ok {
						att.Data = data
						if att.Mime == "" {
							att.Mime = mime
						}
					}
					atts = append(atts, att)
				}
			}
			for _, f := range msg.Files {
				name := f.Name
				if name == "" {
					name = "file"
				}
				atts = append(atts, entryAttachment{Name: name, Mime: f.Mime, Data: f.Data})
			}
			m.AddUser(text, atts)
		case "assistant":
			if used := contextTokens(msg.Tokens); used > 0 {
				m.ContextUsed = used
			}
			at := msg.Time.Completed
			if at <= 0 {
				at = msg.Time.Created
			}
			m.addStepTokens(msg.Tokens, at)
			aborted := msg.Error.Aborted()
			reply := false
			for _, part := range msg.Content {
				switch part.Type {
				case "reasoning":
					if strings.TrimSpace(part.Text) == "" {
						continue
					}
					id := part.ID
					if id == "" {
						id = msg.ID
					}
					m.Entries = append(m.Entries, Entry{
						Kind: EntryThought, ID: id, Text: part.Text,
						StartedMs: partStart(part, msg), FinishedMs: partEnd(part, msg),
					})
				case "text":
					text := stripBackgroundWait(part.Text, false)
					if text == "" {
						continue
					}
					id := part.ID
					if id == "" {
						id = msg.ID
					}
					reply = true
					m.Entries = append(m.Entries, Entry{
						Kind: EntryReply, ID: id, Text: text, Interrupted: aborted,
						StartedMs: partStart(part, msg), FinishedMs: partEnd(part, msg),
					})
				case "tool":
					m.addSnapshotTool(msg, part)
				}
			}
			if aborted && !reply {
				m.Entries = append(m.Entries, Entry{
					Kind: EntryReply, ID: msg.ID, Interrupted: true,
					StartedMs: msg.Time.Created, FinishedMs: msg.Time.Completed,
				})
			}
		case "compaction":
			switch msg.Status {
			case "completed":
				m.CompactedFrom = m.ContextUsed
				m.CompactedAtMs = msg.Time.Completed
				if m.CompactedAtMs <= 0 {
					m.CompactedAtMs = msg.Time.Created
				}
				m.ContextUsed = 0
				m.AddNotice(compactionNotice(m, "session.compaction.ended", msg.Summary))
			case "running":
				m.AddNotice(compactionNotice(m, "session.compaction.started", ""))
			case "failed":
				m.AddNotice("Context compaction failed.")
			}
		}
	}
}

func partStart(part server.Part, msg server.Message) int64 {
	if part.Time != nil && part.Time.Created > 0 {
		return part.Time.Created
	}
	return msg.Time.Created
}

func partEnd(part server.Part, msg server.Message) int64 {
	if part.Time != nil && part.Time.Completed > 0 {
		return part.Time.Completed
	}
	return msg.Time.Completed
}

// addSnapshotTool folds one tool part into a tool entry, reusing
// the live target derivation (including todowrite plan extraction).
func (m *Model) addSnapshotTool(msg server.Message, part server.Part) {
	tool := &Tool{
		ID:         part.ID,
		Name:       part.Name,
		Kind:       snapshotToolKind(part.Name),
		StartedMs:  partStart(part, msg),
		TargetKind: "text",
	}
	if tool.StartedMs == 0 {
		tool.StartedMs = msg.Time.Created
	}
	entry := Entry{Kind: EntryTool, ID: part.ID, Tool: tool}
	m.Entries = append(m.Entries, entry)
	if part.State == nil {
		return
	}
	tool.Status = snapshotToolStatus(part.State.Status)
	var input struct {
		Path      string `json:"path"`
		FilePath  string `json:"filePath"`
		OldText   string `json:"oldText"`
		NewText   string `json:"newText"`
		OldString string `json:"oldString"`
		NewString string `json:"newString"`
		Content   string `json:"content"`
	}
	if len(part.State.Input) > 0 {
		_ = json.Unmarshal(part.State.Input, &input)
	}
	var output strings.Builder
	for _, c := range part.State.Content {
		switch c.Type {
		case "text":
			output.WriteString(c.Text)
		case "file":
			uri := c.URI
			if uri == "" {
				uri = c.URL
			}
			name := c.Name
			if name == "" {
				name = c.Filename
			}
			if name == "" {
				p := input.Path
				if p == "" {
					p = input.FilePath
				}
				if p != "" {
					name = filepath.Base(p)
				}
			}
			if name == "" {
				name = "image"
			}
			if att, ok := mediaFromURI(name, uri, c.Mime); ok {
				tool.addMedia(att)
			}
		}
	}
	tool.Output = output.String()
	var meta struct {
		Exit      int    `json:"exit"`
		SessionID string `json:"sessionID"`
		Status    string `json:"status"`
		ShellID   string `json:"shellID"`
		PID       int    `json:"pid"`
		Title     string `json:"title"`
		Files     []struct {
			File   string `json:"file"`
			Patch  string `json:"patch"`
			Status string `json:"status"`
		} `json:"files"`
	}
	if len(part.State.Metadata) > 0 {
		_ = json.Unmarshal(part.State.Metadata, &meta)
	}
	if meta.Exit != 0 {
		tool.Exit = meta.Exit
		tool.HasExit = true
	}
	if meta.SessionID != "" {
		tool.ChildID = meta.SessionID
		tool.ChildRunning = meta.Status == "running"
	}
	if meta.ShellID != "" {
		tool.ShellID = meta.ShellID
		tool.ShellPID = meta.PID
		tool.ShellRunning = meta.Status == "running"
	}
	if meta.Title != "" {
		tool.Title = meta.Title
	}
	tool.InputContent = input.Content
	for _, f := range meta.Files {
		if f.Patch != "" {
			tool.Diff = stripPatchPreamble(f.Patch)
			tool.DiffPath = f.File
			break
		}
	}
	if tool.Diff == "" {
		oldText, newText := input.OldString, input.NewString
		if oldText == "" && newText == "" {
			oldText, newText = input.OldText, input.NewText
		}
		switch {
		case oldText != "" || newText != "":
			tool.Diff = buildUnifiedDiff(oldText, newText)
			tool.DiffPath = input.Path
		case tool.Name == "write" && input.Content != "" && strings.Contains(output.String(), "Created file"):
			tool.Diff = buildUnifiedDiff("", input.Content)
			tool.DiffPath = input.Path
		}
	}
	body := acp.UpdateBody{Name: part.Name, ToolCallID: part.ID, RawInput: part.State.Input, Status: tool.Status}
	if items := tool.deriveTarget(m, body); len(items) > 0 {
		m.SetPlan(items)
	}
	if tool.ShellID != "" {
		m.noteShellTool(tool)
	}
	if end := partEnd(part, msg); end > tool.StartedMs {
		tool.TookMs = end - tool.StartedMs
	}
}

func snapshotToolKind(name string) string {
	switch strings.ToLower(name) {
	case "shell", "bash":
		return "execute"
	case "webfetch", "websearch":
		return "fetch"
	case "task":
		return "think"
	default:
		return "other"
	}
}

func snapshotToolStatus(status string) string {
	switch status {
	case "completed", "failed", "cancelled":
		return status
	case "running", "in_progress", "pending":
		return "in_progress"
	default:
		return "pending"
	}
}
