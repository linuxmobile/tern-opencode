package acp

import "encoding/json"

// Resource is the embedded-resource payload of a resource block.
type Resource struct {
	URI      string `json:"uri"`
	Text     string `json:"text"`
	MimeType string `json:"mimeType,omitempty"`
}

// Block is one ACP content block (prompt input or chunk payload).
type Block struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	Data     string    `json:"data,omitempty"`
	MimeType string    `json:"mimeType,omitempty"`
	URI      string    `json:"uri,omitempty"`
	Resource *Resource `json:"resource,omitempty"`
	// Name and Mention are local annotations (never marshaled): the
	// display name and the "@token" the block came from, for the
	// service prompt shape.
	Name    string `json:"-"`
	Mention string `json:"-"`
}

// TextBlock builds a plain text prompt block.
func TextBlock(s string) Block { return Block{Type: "text", Text: s} }

// ResourceBlock builds an embedded file-resource prompt block.
func ResourceBlock(uri, text, mime string) Block {
	return Block{Type: "resource", Resource: &Resource{URI: uri, Text: text, MimeType: mime}}
}

// ImageBlock builds a base64 image prompt block.
func ImageBlock(data, mime string) Block {
	return Block{Type: "image", Data: data, MimeType: mime}
}

// ConfigOption is one session/new|load|resume|fork config option.
type ConfigOption struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Type         string       `json:"type"`
	Category     string       `json:"category,omitempty"`
	CurrentValue string       `json:"currentValue"`
	Options      []OptionItem `json:"options"`
}

// OptionItem is one value of a ConfigOption.
type OptionItem struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SessionInfo is one session/list entry.
type SessionInfo struct {
	ID        string          `json:"sessionId"`
	CWD       string          `json:"cwd"`
	Title     string          `json:"title"`
	UpdatedAt string          `json:"updatedAt"`
	Meta      json.RawMessage `json:"_meta,omitempty"`
}

// ChildSessionMeta is the _meta["opencode/child-session"] payload.
type ChildSessionMeta struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID"`
	Depth    int    `json:"depth"`
	Title    string `json:"title,omitempty"`
}

// Child returns the child-session meta of a session/list entry, if any.
func (s SessionInfo) Child() *ChildSessionMeta {
	if len(s.Meta) == 0 {
		return nil
	}
	var meta struct {
		Child *ChildSessionMeta `json:"opencode/child-session"`
	}
	if json.Unmarshal(s.Meta, &meta) != nil {
		return nil
	}
	return meta.Child
}

// ChildSession returns the child-session meta carried by this update, if any.
func (u Update) ChildSession() *ChildSessionMeta {
	if len(u.Body.Meta) == 0 {
		return nil
	}
	var meta struct {
		Child *ChildSessionMeta `json:"opencode/child-session"`
	}
	if err := json.Unmarshal(u.Body.Meta, &meta); err != nil {
		return nil
	}
	return meta.Child
}

// Location is a file/tool location on an update.
type Location struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// ToolContent is one content item of a tool_call(_update).
type ToolContent struct {
	Type    string `json:"type"`
	Content *Block `json:"content,omitempty"`
	Path    string `json:"path,omitempty"`
	OldText string `json:"oldText,omitempty"`
	NewText string `json:"newText,omitempty"`
}

// PlanEntry is one entry of a plan update.
type PlanEntry struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
}

// AvailableCommand is one available_commands_update entry.
type AvailableCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Cost is a monetary amount in an update or prompt result.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// UpdateBody is the `update` object of a session/update notification.
type UpdateBody struct {
	Kind              string             `json:"sessionUpdate"`
	MessageID         string             `json:"messageId,omitempty"`
	ContentRaw        json.RawMessage    `json:"content,omitempty"`
	ToolCallID        string             `json:"toolCallId,omitempty"`
	Name              string             `json:"name,omitempty"`
	Title             string             `json:"title,omitempty"`
	ToolKind          string             `json:"kind,omitempty"`
	Status            string             `json:"status,omitempty"`
	Locations         []Location         `json:"locations,omitempty"`
	RawInput          json.RawMessage    `json:"rawInput,omitempty"`
	RawOutput         json.RawMessage    `json:"rawOutput,omitempty"`
	Plan              []PlanEntry        `json:"plan,omitempty"`
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
	ConfigOptions     []ConfigOption     `json:"configOptions,omitempty"`
	CurrentModeID     string             `json:"currentModeId,omitempty"`
	Used              int                `json:"used,omitempty"`
	Size              int                `json:"size,omitempty"`
	Cost              *Cost              `json:"cost,omitempty"`
	Meta              json.RawMessage    `json:"_meta,omitempty"`
}

// Chunk returns the content block of a chunk update, if present.
func (b UpdateBody) Chunk() *Block {
	if len(b.ContentRaw) == 0 {
		return nil
	}
	var blk Block
	if err := json.Unmarshal(b.ContentRaw, &blk); err != nil {
		return nil
	}
	return &blk
}

// Items returns the tool content items of a tool_call update, if present.
func (b UpdateBody) Items() []ToolContent {
	if len(b.ContentRaw) == 0 {
		return nil
	}
	var items []ToolContent
	if err := json.Unmarshal(b.ContentRaw, &items); err != nil {
		return nil
	}
	return items
}

// Update is one session/update notification.
type Update struct {
	SessionID string     `json:"sessionId"`
	Body      UpdateBody `json:"update"`
}

// PromptUsage is the usage object of a prompt response.
type PromptUsage struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	TotalTokens      int `json:"totalTokens"`
	ThoughtTokens    int `json:"thoughtTokens"`
	CachedReadTokens int `json:"cachedReadTokens"`
}

// PromptResult is the result of session/prompt.
type PromptResult struct {
	StopReason string       `json:"stopReason"`
	Usage      *PromptUsage `json:"usage,omitempty"`
}

// InitializeResult is the result of initialize.
type InitializeResult struct {
	ProtocolVersion int             `json:"protocolVersion"`
	AgentInfo       json.RawMessage `json:"agentInfo,omitempty"`
	Capabilities    json.RawMessage `json:"agentCapabilities,omitempty"`
	AuthMethods     json.RawMessage `json:"authMethods,omitempty"`
	Meta            json.RawMessage `json:"_meta,omitempty"`
}

// PermissionSelected builds the reverse-request result for a chosen option.
func PermissionSelected(optionID string) any {
	return map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": optionID},
	}
}

// PermissionCancelled builds a cancelled permission result.
func PermissionCancelled() any {
	return map[string]any{
		"outcome": map[string]any{"outcome": "cancelled"},
	}
}

// ElicitationAccept builds an accepted form elicitation result.
func ElicitationAccept(content map[string]any) any {
	return map[string]any{"action": "accept", "content": content}
}

// ElicitationDecline builds a declined elicitation result.
func ElicitationDecline() any {
	return map[string]any{"action": "decline"}
}
