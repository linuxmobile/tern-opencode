package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
)

// Entry kinds in the transcript.
const (
	EntryUser    = "user"
	EntryReply   = "reply"
	EntryThought = "thought"
	EntryTool    = "tool"
	EntryNotice  = "notice"
	EntryCommand = "command"
	EntryPlan    = "plan"
)

// planItem is one entry of the agent's current plan.
type planItem struct {
	Text   string
	Status string
}

// ApprovalOption is one choice of a pending permission request.
type ApprovalOption struct {
	ID   string
	Kind string
	Name string
}

// Tool is one tool call, folded by its id across updates.
type Tool struct {
	ID         string
	Name       string
	Title      string
	Kind       string
	Status     string
	Target     string
	TargetKind string
	Href       string
	Intent     string
	Output     string
	Media      []entryAttachment
	Diff       string
	DiffPath   string
	// InputContent is a write tool's full new content, kept so a
	// created file can render its added-lines diff without disk.
	InputContent string
	Exit         int
	HasExit      bool
	Awaiting     bool
	AskOptions   []ApprovalOption
	Approved     string
	ChildID      string
	ChildTitle   string
	Agent        string
	ChildRunning bool
	ShellID      string
	ShellPID     int
	ShellRunning bool
	StartedMs    int64
	TookMs       int64
	sawOpen      bool
}

// Choice is one option of a question.
type Choice struct {
	Value  string
	Label  string
	Detail string
}

// QuestionPrompt is one question of a pending elicitation form.
type QuestionPrompt struct {
	ID          string
	Prompt      string
	Description string
	Choices     []Choice
	Multi       bool
	HasOther    bool
}

// entryDiff is one file diff carried by a command card.
type entryDiff struct {
	Path string
	Text string
}

// entryAttachment is one file carried by a user message.
type entryAttachment struct {
	Name string
	Path string
	Mime string
	Size int64
	Blob string
	Data string // base64 image data until blob registration
	W    int    // natural pixel width, when decoded
	H    int    // natural pixel height, when decoded
}

// Entry is one transcript block.
type Entry struct {
	Kind        string
	ID          string
	Title       string
	Text        string
	Button      string
	Tool        *Tool
	Diffs       []entryDiff
	Attachments []entryAttachment
	Streaming   bool
	Interrupted bool
	StartedMs   int64
	FinishedMs  int64
	Plan        []planItem
}

// configChoice is one selectable config value.
type configChoice struct {
	Value  string
	Label  string
	Detail string
}

// skillEntry is one discoverable skill for @ completion.
type skillEntry struct {
	ID   string
	Desc string
	Path string
}

// Model is the whole chat state the surface renders.
type Model struct {
	Dir        string
	Title      string
	ModelOpts  []configChoice
	ModeOpts   []configChoice
	EffortOpts []configChoice
	Draft      string
	Cursor     int
	Entries    []Entry
	// entriesSeq bumps on every transcript mutation; the render
	// cache keys on it so keystroke frames skip rebuilding nodes.
	entriesSeq      uint64
	transcriptCache []tern.Element
	transcriptSeq   uint64
	frozenCache     []tern.Element
	frozenSeq       uint64
	dirtyFrom       int
	tailLen         int
	tailAt          int
	tailSeen        map[string]int
	Mode            string
	Model           string
	Effort          string
	ContextUsed     int
	ContextSize     int
	Cost            float64
	TokInput        int64
	TokOutput       int64
	TokReasoning    int64
	CacheRead       int64
	CacheWrite      int64
	LastInput       int64
	LastRead        int64
	LastWrite       int64
	LastAtMs        int64
	CacheHistory    []cacheReq
	CompactedAtMs   int64
	CompactedFrom   int
	CompactedTo     int
	Working         bool
	Commands        []string
	Files           []string
	Skills          []skillEntry
	Shells          map[string]*shellEntry
	ShellOrder      []string
	trayDismissed   map[string]bool
}

// MaxDraftLines caps the composer height.
const MaxDraftLines = 8

// touchEntries marks the transcript dirty (render cache rebuild).
func (m *Model) touchEntries() {
	m.entriesSeq++
	m.dirtyFrom = 0
}

// touchEntriesFrom marks the transcript dirty from entry i on, so the
// render caches can keep their prefix.
func (m *Model) touchEntriesFrom(i int) {
	m.entriesSeq++
	if i < m.dirtyFrom {
		m.dirtyFrom = i
	}
}

// finishStreamingTail clears the streaming flag of the newest
// streaming entry, recording its finish time. Called whenever a new
// kind of entry begins, so an earlier reply segment never stays live
// after tools or thoughts take over.
func (m *Model) finishStreamingTail() {
	m.touchEntries()
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := &m.Entries[i]
		if e.Kind == EntryUser {
			return
		}
		if e.Streaming {
			e.Streaming = false
			if e.StartedMs > 0 && e.FinishedMs == 0 {
				e.FinishedMs = time.Now().UnixMilli()
			}
			return
		}
	}
}

// AppendChunk adds streamed text to the entry of kind and id, starting
// one if none exists. Entries appended since (notices, queued prompts,
// shell cards) stay after it, so one reply never splits in two.
func (m *Model) AppendChunk(kind, id, text string) {
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := &m.Entries[i]
		if e.Kind != kind || e.ID != id {
			continue
		}
		m.touchEntriesFrom(i)
		e.Text += text
		e.Streaming = true
		e.FinishedMs = 0
		return
	}
	m.finishStreamingTail()
	m.Entries = append(m.Entries, Entry{Kind: kind, ID: id, Text: text, Streaming: true, StartedMs: time.Now().UnixMilli()})
}

// AddUser adds the prompt echo with its attachments.
func (m *Model) AddUser(text string, atts []entryAttachment) {
	m.touchEntries()
	m.finishStreamingTail()
	m.Entries = append(m.Entries, Entry{Kind: EntryUser, Text: text, Attachments: atts})
}

// AddQueuedUser adds the bubble of a prompt queued behind a running turn
// without ending the reply it was queued behind.
func (m *Model) AddQueuedUser(text string, atts []entryAttachment, id string) {
	m.touchEntries()
	m.Entries = append(m.Entries, Entry{Kind: EntryUser, ID: id, Text: text, Attachments: atts})
}

// AddNotice adds a notice line.
func (m *Model) AddNotice(text string) {
	m.touchEntries()
	m.Entries = append(m.Entries, Entry{Kind: EntryNotice, Text: text})
}

// mergeReplayEntries folds a replayed transcript into the current
// one: when the replay's prefix matches what is on screen, only the
// new tail is appended (existing nodes and scroll position stay
// put); otherwise the replay replaces the transcript wholesale.
func mergeReplayEntries(current, replayed []Entry) []Entry {
	if len(replayed) < len(current) {
		return replayed
	}
	for i := range current {
		if !sameEntry(current[i], replayed[i]) {
			return replayed
		}
	}
	out := append([]Entry{}, current...)
	for i := range out {
		enrichEntryMedia(&out[i], &replayed[i])
	}
	return append(out, replayed[len(current):]...)
}

// enrichEntryMedia fills media an entry gained in the replay
// (a tool result read by another client, say) without touching
// the entry the transcript already shows.
func enrichEntryMedia(to, from *Entry) {
	if from.Interrupted && !to.Interrupted {
		to.Interrupted = true
	}
	if len(to.Attachments) == 0 && len(from.Attachments) > 0 {
		to.Attachments = from.Attachments
	}
	if to.Tool != nil && from.Tool != nil && len(from.Tool.Media) > 0 &&
		(len(to.Tool.Media) == 0 || to.Tool.Media[0].Blob == "") && from.Tool.Media[0].Blob != "" {
		to.Tool.Media = from.Tool.Media
	}
}

func sameEntry(a, b Entry) bool {
	if a.Kind != b.Kind || a.Text != b.Text || a.Title != b.Title {
		return false
	}
	if (a.Tool == nil) != (b.Tool == nil) {
		return false
	}
	if a.Tool != nil {
		x, y := a.Tool, b.Tool
		if x.ID != y.ID || x.Title != y.Title || x.Status != y.Status || x.Output != y.Output ||
			x.Diff != y.Diff || x.ChildID != y.ChildID || x.Agent != y.Agent || x.Approved != y.Approved || x.Awaiting != y.Awaiting {
			return false
		}
	}
	if len(a.Plan) != len(b.Plan) {
		return false
	}
	for i := range a.Plan {
		if a.Plan[i] != b.Plan[i] {
			return false
		}
	}
	return len(a.Attachments) == len(b.Attachments)
}

// SetPlan replaces the session plan in place, appending its entry on
// first use; later updates fold into the same transcript block.
func (m *Model) SetPlan(items []planItem) {
	m.finishStreamingTail()
	for i := range m.Entries {
		if m.Entries[i].Kind == EntryPlan {
			m.Entries[i].Plan = items
			return
		}
	}
	m.Entries = append(m.Entries, Entry{Kind: EntryPlan, Plan: items})
}

// AddCommand adds a local command card.
func (m *Model) AddCommand(title, text string) {
	m.touchEntries()
	m.Entries = append(m.Entries, Entry{Kind: EntryCommand, Title: title, Text: text})
}

// FinishStreaming clears every streaming flag, stamping finish
// times. Used at turn end and after session-load replay, which
// would otherwise leave historical replies streaming forever.
func (m *Model) FinishStreaming() {
	m.touchEntries()
	now := time.Now().UnixMilli()
	for i := range m.Entries {
		e := &m.Entries[i]
		if e.Streaming {
			e.Streaming = false
			if e.StartedMs > 0 && e.FinishedMs == 0 {
				e.FinishedMs = now
			}
		}
	}
}

// backgroundWaitTags are the markers upstream appends to a reply while
// background jobs keep running. They address the model, not the reader.
var backgroundWaitTags = []string{"<background-wait>", "</background-wait>"}

// stripBackgroundWait removes background-wait markers from reply text.
// While streaming, a marker cut mid-chunk is held back as well so it
// never flashes in the transcript.
func stripBackgroundWait(text string, streaming bool) string {
	original := text
	for _, tag := range backgroundWaitTags {
		text = strings.ReplaceAll(text, tag, "")
	}
	if streaming {
		if i := strings.LastIndexByte(text, '<'); i >= 0 {
			tail := text[i:]
			for _, tag := range backgroundWaitTags {
				if strings.HasPrefix(tag, tail) {
					text = text[:i]
					break
				}
			}
		}
	}
	if text == original {
		return text
	}
	return strings.TrimRight(text, " \t\r\n")
}

// FinishStreamingKey settles the entry of kind and id, taking text as its
// final content when non-empty. Later entries are untouched.
func (m *Model) FinishStreamingKey(kind, id, text string) {
	if kind == EntryReply {
		text = stripBackgroundWait(text, false)
	}
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := &m.Entries[i]
		if e.Kind != kind || e.ID != id {
			continue
		}
		changed := text != "" && text != e.Text
		if changed {
			e.Text = text
		}
		if e.Streaming {
			e.Streaming = false
			if e.StartedMs > 0 && e.FinishedMs == 0 {
				e.FinishedMs = time.Now().UnixMilli()
			}
			changed = true
		}
		if changed {
			m.touchEntriesFrom(i)
		}
		return
	}
}

// ApplyTool folds one tool_call or tool_call_update into its tool.
func (m *Model) ApplyTool(b acp.UpdateBody) {
	m.finishStreamingTail()
	var tool *Tool
	for i := len(m.Entries) - 1; i >= 0; i-- {
		if m.Entries[i].Kind == EntryTool && m.Entries[i].Tool != nil && m.Entries[i].Tool.ID == b.ToolCallID {
			tool = m.Entries[i].Tool
			break
		}
	}
	if tool == nil {
		tool = &Tool{ID: b.ToolCallID, StartedMs: time.Now().UnixMilli()}
		m.Entries = append(m.Entries, Entry{Kind: EntryTool, ID: b.ToolCallID, Tool: tool})
	}
	if b.Name != "" {
		tool.Name = b.Name
	}
	if b.Title != "" {
		tool.Title = b.Title
	}
	if b.ToolKind != "" {
		tool.Kind = b.ToolKind
	}
	if b.Status != "" {
		tool.setStatus(b.Status)
	}
	if items := tool.deriveTarget(m, b); len(items) > 0 {
		m.SetPlan(items)
	}
	if tool.DiffPath == "" && len(b.Locations) > 0 {
		tool.DiffPath = b.Locations[0].Path
	}
	for _, item := range b.Items() {
		switch item.Type {
		case "content":
			if item.Content != nil && item.Content.Text != "" {
				tool.Output += item.Content.Text
			}
			if att, ok := toolContentMedia(item.Content, tool); ok {
				tool.addMedia(att)
			}
		case "diff":
			tool.Diff = buildUnifiedDiff(item.OldText, item.NewText)
			tool.DiffPath = item.Path
		}
	}
	var out struct {
		Metadata struct {
			Exit      int    `json:"exit"`
			SessionID string `json:"sessionID"`
			Status    string `json:"status"`
			ShellID   string `json:"shellID"`
			PID       int    `json:"pid"`
		} `json:"metadata"`
	}
	if len(b.RawOutput) > 0 && json.Unmarshal(b.RawOutput, &out) == nil {
		if out.Metadata.Exit != 0 {
			tool.Exit = out.Metadata.Exit
			tool.HasExit = true
		}
		if out.Metadata.SessionID != "" {
			tool.ChildID = out.Metadata.SessionID
		}
		if out.Metadata.ShellID != "" {
			tool.ShellID = out.Metadata.ShellID
			tool.ShellPID = out.Metadata.PID
			tool.ShellRunning = out.Metadata.Status == "running"
			m.noteShellTool(tool)
		}
	}
}

// parseTodoList reads a todowrite call's todos array, if present.
func parseTodoList(raw map[string]any) []planItem {
	list, ok := raw["todos"].([]any)
	if !ok {
		return nil
	}
	items := make([]planItem, 0, len(list))
	for _, entry := range list {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		content, _ := obj["content"].(string)
		status, _ := obj["status"].(string)
		if content != "" {
			items = append(items, planItem{Text: content, Status: status})
		}
	}
	if len(items) == 0 {
		return nil
	}
	return items
}

// setStatus transitions a tool's status, stamping TookMs when a
// tool first seen open settles.
func (tool *Tool) setStatus(status string) {
	switch status {
	case "completed", "failed", "cancelled":
		if tool.sawOpen && tool.TookMs == 0 && tool.StartedMs > 0 {
			tool.TookMs = max(0, time.Now().UnixMilli()-tool.StartedMs)
		}
	default:
		tool.sawOpen = true
	}
	tool.Status = status
}

func (m *Model) findTool(id string) *Tool {
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := &m.Entries[i]
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
			return e.Tool
		}
	}
	return nil
}

// ApplyToolEvent folds one service tool event (called/progress)
// into its tool: target derivation from the raw input, plan
// extraction for todowrite. Caller holds mu via the app handler.
func (m *Model) ApplyToolEvent(id, name string, input []byte, status string) *Tool {
	m.finishStreamingTail()
	tool := m.findTool(id)
	if tool == nil {
		tool = &Tool{ID: id, StartedMs: time.Now().UnixMilli()}
		m.Entries = append(m.Entries, Entry{Kind: EntryTool, ID: id, Tool: tool})
	}
	if name != "" {
		tool.Name = name
	}
	if status != "" {
		tool.setStatus(status)
	}
	body := acp.UpdateBody{Name: tool.Name, ToolCallID: id, RawInput: input, Status: tool.Status}
	if items := tool.deriveTarget(m, body); len(items) > 0 {
		m.SetPlan(items)
	}
	return tool
}

// toolContentMedia reads one ACP tool content block's media, if
// it carries any: an image block, a file block, or a resource.
func toolContentMedia(blk *acp.Block, tool *Tool) (entryAttachment, bool) {
	if blk == nil {
		return entryAttachment{}, false
	}
	name := "image"
	if tool != nil {
		if p := tool.DiffPath; p != "" {
			name = filepath.Base(p)
		} else if tool.TargetKind == "path" && tool.Target != "" {
			name = filepath.Base(tool.Target)
		}
	}
	switch blk.Type {
	case "image":
		if blk.Data != "" {
			return entryAttachment{Name: name, Mime: blk.MimeType, Data: blk.Data}, true
		}
	case "file":
		return mediaFromURI(name, blk.URI, blk.MimeType)
	}
	if blk.Resource != nil {
		return mediaFromURI(name, blk.Resource.URI, blk.Resource.MimeType)
	}
	return entryAttachment{}, false
}

// addMedia appends one tool-result media record, skipping an
// identical repeat (replayed updates carry the same payload).
func (tool *Tool) addMedia(att entryAttachment) {
	for _, m := range tool.Media {
		if m.Data != "" && m.Data == att.Data && m.Mime == att.Mime {
			return
		}
		if m.Path != "" && m.Path == att.Path {
			return
		}
	}
	tool.Media = append(tool.Media, att)
}

// FinishToolEvent settles a tool from a service success/failure
// event: status, full output replacement, media, exit code.
func (m *Model) FinishToolEvent(id, status, output string, media []entryAttachment, exit int, hasExit bool) *Tool {
	m.touchEntries()
	tool := m.findTool(id)
	if tool == nil {
		tool = m.ApplyToolEvent(id, "", nil, "pending")
	}
	if output != "" {
		tool.Output = output
	}
	for _, att := range media {
		tool.addMedia(att)
	}
	if hasExit && exit != 0 {
		tool.Exit = exit
		tool.HasExit = true
	}
	tool.setStatus(status)
	return tool
}

// deriveTarget folds raw input and locations into the head target,
// its drawing kind, href and intent, returning the plan items of a
// todowrite call. A later update with richer input replaces an
// earlier derivation.
func (tool *Tool) deriveTarget(m *Model, b acp.UpdateBody) []planItem {
	var raw map[string]any
	if len(b.RawInput) > 0 {
		_ = json.Unmarshal(b.RawInput, &raw)
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := raw[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	if desc := str("description"); desc != "" {
		tool.Intent = desc
	}
	if isSubagentTool(tool) {
		if ag := str("agent", "subagent_type", "subagentType"); ag != "" {
			tool.Agent = ag
		}
	}
	if c := str("content"); c != "" && strings.EqualFold(tool.Name, "write") {
		tool.InputContent = c
	}
	var plan []planItem
	if strings.EqualFold(tool.Name, "todowrite") {
		plan = parseTodoList(raw)
	}
	target, kind := "", ""
	switch {
	case plan != nil:
		done := 0
		for _, it := range plan {
			if it.Status == "completed" {
				done++
			}
		}
		target, kind = fmt.Sprintf("%d todos · %d done", len(plan), done), "text"
	case str("command") != "":
		target, kind = str("command"), "command"
	case str("path", "filePath", "file_path", "filepath", "file") != "":
		target, kind = str("path", "filePath", "file_path", "filepath", "file"), "path"
	case str("pattern") != "":
		target, kind = str("pattern"), "pattern"
	case str("query") != "":
		target, kind = str("query"), "query"
	case str("url") != "":
		target, kind = str("url"), "text"
	case tool.Intent != "":
		target, kind = tool.Intent, "text"
	}
	if target == "" && len(b.Locations) > 0 && b.Locations[0].Path != "" {
		target, kind = b.Locations[0].Path, "path"
	}
	if target == "" {
		return plan
	}
	tool.Target, tool.TargetKind = target, kind
	switch kind {
	case "path":
		abs := target
		if !filepath.IsAbs(abs) && m != nil && m.Dir != "" {
			abs = filepath.Join(m.Dir, abs)
		}
		if filepath.IsAbs(abs) {
			tool.Href = fileURI(abs)
		}
	case "text":
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
			tool.Href = target
		}
	}
	return plan
}

// SetDraft replaces the composer text and puts the caret at its end.
func (m *Model) SetDraft(text string) {
	m.Draft = text
	m.Cursor = len([]rune(text))
}

// Runes returns the draft as runes.
func (m *Model) Runes() []rune { return []rune(m.Draft) }

// Insert types text at the caret.
func (m *Model) Insert(text string) {
	r := m.Runes()
	at := clamp(m.Cursor, 0, len(r))
	next := append(append(append([]rune{}, r[:at]...), []rune(text)...), r[at:]...)
	m.Draft = string(next)
	m.Cursor = at + len([]rune(text))
}

// Backspace deletes one rune before the caret.
func (m *Model) Backspace() {
	r := m.Runes()
	if m.Cursor <= 0 || m.Cursor > len(r) {
		return
	}
	m.Draft = string(append(r[:m.Cursor-1], r[m.Cursor:]...))
	m.Cursor--
}

// DeleteForward deletes one rune after the caret.
func (m *Model) DeleteForward() {
	r := m.Runes()
	if m.Cursor >= len(r) {
		return
	}
	m.Draft = string(append(r[:m.Cursor], r[m.Cursor+1:]...))
}

// Move moves the caret by delta runes.
func (m *Model) Move(delta int) {
	m.Cursor = clamp(m.Cursor+delta, 0, len(m.Runes()))
}

// isWordRune reports whether r belongs to a word for word-wise editing.
func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordBack returns the start of the word left of i, separators skipped.
func wordBack(r []rune, i int) int {
	i = clamp(i, 0, len(r))
	for i > 0 && !isWordRune(r[i-1]) {
		i--
	}
	for i > 0 && isWordRune(r[i-1]) {
		i--
	}
	return i
}

// wordForward returns the end of the word right of i, separators skipped.
func wordForward(r []rune, i int) int {
	i = clamp(i, 0, len(r))
	for i < len(r) && !isWordRune(r[i]) {
		i++
	}
	for i < len(r) && isWordRune(r[i]) {
		i++
	}
	return i
}

// WordLeft moves the caret to the start of the word before it.
func (m *Model) WordLeft() {
	m.Cursor = wordBack(m.Runes(), m.Cursor)
}

// WordRight moves the caret past the word after it.
func (m *Model) WordRight() {
	m.Cursor = wordForward(m.Runes(), m.Cursor)
}

// DeleteWordBackward deletes the word before the caret.
func (m *Model) DeleteWordBackward() {
	r := m.Runes()
	at := clamp(m.Cursor, 0, len(r))
	from := wordBack(r, at)
	m.Draft = string(append(r[:from], r[at:]...))
	m.Cursor = from
}

// DeleteWordForward deletes the word after the caret.
func (m *Model) DeleteWordForward() {
	r := m.Runes()
	at := clamp(m.Cursor, 0, len(r))
	to := wordForward(r, at)
	m.Draft = string(append(r[:at], r[to:]...))
}

// draftState is one undo step for the composer draft. Cursor is a
// rune index, the model's internal unit; UTF-16 offsets exist only
// at the editor wire boundary (cursor prop, edit events).
type draftState struct {
	text   string
	cursor int
}

// utf16Len counts UTF-16 code units in s.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// utf16Offset returns the UTF-16 offset of rune index r in s,
// clamped to the end of the text.
func utf16Offset(s string, r int) int {
	n := 0
	i := 0
	for _, ch := range s {
		if i >= r {
			break
		}
		if ch > 0xFFFF {
			n += 2
		} else {
			n++
		}
		i++
	}
	return n
}

// runeIndexAtUTF16 returns the rune index for UTF-16 offset u in s.
// An offset inside a surrogate pair rounds down to that rune; past
// the end clamps to the end.
func runeIndexAtUTF16(s string, u int) int {
	if u <= 0 {
		return 0
	}
	n := 0
	i := 0
	for _, ch := range s {
		w := 1
		if ch > 0xFFFF {
			w = 2
		}
		if n+w > u {
			return i
		}
		n += w
		i++
	}
	return i
}

// spliceUTF16 replaces UTF-16 range [from, to) of s with ins.
func spliceUTF16(s string, from, to int, ins string) string {
	fr := runeIndexAtUTF16(s, from)
	rr := runeIndexAtUTF16(s, to)
	if rr < fr {
		rr = fr
	}
	r := []rune(s)
	if fr > len(r) {
		fr = len(r)
	}
	if rr > len(r) {
		rr = len(r)
	}
	out := make([]rune, 0, len(r)-(rr-fr)+len([]rune(ins)))
	out = append(out, r[:fr]...)
	out = append(out, []rune(ins)...)
	out = append(out, r[rr:]...)
	return string(out)
}

// truncateRunes caps s at max runes.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// tailBytes keeps the last max bytes of s, backing off to a rune
// boundary so the cut never splits a character.
func tailBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	b := s[len(s)-max:]
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	return b
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type diffOp struct {
	kind byte // ' ', '-', '+'
	line string
}

// splitDiffLines splits text into lines without a trailing phantom.
func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// diffLineOps computes a minimal line edit script (LCS) from a to
// b. Oversized inputs fall back to one replace-all hunk.
func diffLineOps(a, b []string) []diffOp {
	if len(a)*len(b) > 1_000_000 {
		ops := make([]diffOp, 0, len(a)+len(b))
		for _, l := range a {
			ops = append(ops, diffOp{'-', l})
		}
		for _, l := range b {
			ops = append(ops, diffOp{'+', l})
		}
		return ops
	}
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := []diffOp{}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}

// buildUnifiedDiff renders oldText → newText as unified hunks with
// three lines of context and @@ headers.
func buildUnifiedDiff(oldText, newText string) string {
	if oldText == newText {
		return ""
	}
	ops := diffLineOps(splitDiffLines(oldText), splitDiffLines(newText))
	const ctx = 3
	// Line numbers before each op, for hunk headers.
	oldAt := make([]int, len(ops)+1)
	newAt := make([]int, len(ops)+1)
	oldAt[0], newAt[0] = 1, 1
	for i, op := range ops {
		oldAt[i+1], newAt[i+1] = oldAt[i], newAt[i]
		if op.kind != '+' {
			oldAt[i+1]++
		}
		if op.kind != '-' {
			newAt[i+1]++
		}
	}
	changes := []int{}
	for i, op := range ops {
		if op.kind != ' ' {
			changes = append(changes, i)
		}
	}
	if len(changes) == 0 {
		return ""
	}
	var b strings.Builder
	prevEnd := 0
	for ci := 0; ci < len(changes); {
		first := changes[ci]
		last := first
		for ci+1 < len(changes) && changes[ci+1]-last <= 2*ctx {
			ci++
			last = changes[ci]
		}
		ci++
		start := max(prevEnd, first-ctx)
		end := min(len(ops), last+ctx+1)
		oldCount, newCount := 0, 0
		for _, op := range ops[start:end] {
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
		}
		oldStart, newStart := oldAt[start], newAt[start]
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range ops[start:end] {
			b.WriteByte(op.kind)
			b.WriteString(op.line)
			b.WriteByte('\n')
		}
		prevEnd = end
	}
	return b.String()
}

// stripPatchPreamble drops an upstream patch's Index:/=== banner,
// keeping the standard unified diff from its --- header on.
func stripPatchPreamble(patch string) string {
	if idx := strings.Index(patch, "\n--- "); idx >= 0 {
		return patch[idx+1:]
	}
	if strings.HasPrefix(patch, "--- ") {
		return patch
	}
	return patch
}
