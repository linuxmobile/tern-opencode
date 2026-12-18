package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ContextRef points one usage item or raw part at its source record
// (a prompt slot or a message part).
type ContextRef struct {
	Kind      string `json:"kind"`
	Source    string `json:"source"`
	Name      string `json:"name"`
	MessageID string `json:"messageID"`
	PartID    string `json:"partID"`
	ToolName  string `json:"toolName"`
	Index     *int   `json:"index"`
	Idx       *int   `json:"idx"`
}

// ContextItem is one measured entry inside a usage bucket.
type ContextItem struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Tokens int64       `json:"tokens"`
	Chars  int64       `json:"chars"`
	InTok  *int64      `json:"inTok"`
	OutTok *int64      `json:"outTok"`
	Ref    *ContextRef `json:"ref"`
}

// ContextBucket is one category of the assembled prompt's cost.
type ContextBucket struct {
	ID     string        `json:"id"`
	Tokens int64         `json:"tokens"`
	Count  int64         `json:"count"`
	InTok  *int64        `json:"inTok"`
	OutTok *int64        `json:"outTok"`
	Items  []ContextItem `json:"items"`
}

// ContextPromptPart is one system-prompt or tool-definition part;
// Text is present only with includeText/includePrompt.
type ContextPromptPart struct {
	Label  string `json:"label"`
	Source string `json:"source"`
	Chars  int64  `json:"chars"`
	Tokens int64  `json:"tokens"`
	Text   string `json:"text"`
}

// ContextStep is one provider request's prompt accounting.
type ContextStep struct {
	Seq        int64  `json:"seq"`
	MessageID  string `json:"messageID"`
	Prompt     int64  `json:"prompt"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	Reasoning  int64  `json:"reasoning"`
	CacheRead  int64  `json:"cacheRead"`
	CacheWrite int64  `json:"cacheWrite"`
	Delta      int64  `json:"delta"`
	Primary    string `json:"primary"`
	Label      string `json:"label"`
}

// ContextWindow is the measured prompt against its limit.
type ContextWindow struct {
	Measured          int64     `json:"measured"`
	Limit             int64     `json:"limit"`
	CompactionTrigger int64     `json:"compactionTrigger"`
	Reserve           int64     `json:"reserve"`
	LastOutput        int64     `json:"lastOutput"`
	LastReasoning     int64     `json:"lastReasoning"`
	Model             *ModelRef `json:"model"`
}

// ContextCacheSplit is one request scope's prompt-cache accounting.
type ContextCacheSplit struct {
	Input      int64 `json:"input"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
}

// ContextMediaDim is one media part's dimensions.
type ContextMediaDim struct {
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
	Mime   string `json:"mime"`
}

// ContextUsage is the experimental per-session context breakdown:
// buckets, per-step growth, window/cache facts, and the assembled
// prompt's system and tool parts (anomalyco/opencode#68429).
type ContextUsage struct {
	SessionID       string        `json:"sessionID"`
	ThroughSeq      int64         `json:"throughSeq"`
	Compacted       bool          `json:"compacted"`
	CompactionCount int64         `json:"compactionCount"`
	EstimatedTotal  int64         `json:"estimatedTotal"`
	Window          ContextWindow `json:"window"`
	Cache           struct {
		Last    ContextCacheSplit `json:"last"`
		Session ContextCacheSplit `json:"session"`
		Misses  int64             `json:"misses"`
	} `json:"cache"`
	Media struct {
		Count int64             `json:"count"`
		Bytes int64             `json:"bytes"`
		Dims  []ContextMediaDim `json:"dims"`
	} `json:"media"`
	Prompt struct {
		Source string              `json:"source"`
		System []ContextPromptPart `json:"system"`
		Tools  []ContextPromptPart `json:"tools"`
	} `json:"prompt"`
	Buckets []ContextBucket `json:"buckets"`
	Steps   []ContextStep   `json:"steps"`
}

// ContextRawPart is one part of the assembled prompt in wire order.
type ContextRawPart struct {
	Index        int64       `json:"index"`
	Slot         string      `json:"slot"`
	Wire         string      `json:"wire"`
	Role         string      `json:"role"`
	Category     string      `json:"category"`
	Title        string      `json:"title"`
	Chars        int64       `json:"chars"`
	Tokens       int64       `json:"tokens"`
	OffsetTokens int64       `json:"offsetTokens"`
	Meta         string      `json:"meta"`
	Ref          *ContextRef `json:"ref"`
	Text         string      `json:"text"`
}

// ContextRaw is the experimental raw prompt index: every part of the
// assembled prompt with offsets (system/tools text inline when asked).
type ContextRaw struct {
	SessionID      string           `json:"sessionID"`
	ThroughSeq     int64            `json:"throughSeq"`
	Source         string           `json:"source"`
	Model          json.RawMessage  `json:"model"`
	MeasuredPrompt int64            `json:"measuredPrompt"`
	Parts          []ContextRawPart `json:"parts"`
}

// ContextUsage fetches the session's context breakdown.
func (c *Client) ContextUsage(ctx context.Context, id string, includeText bool) (*ContextUsage, error) {
	path := "/api/experimental/session/" + id + "/context/usage"
	if includeText {
		path += "?includeText=true"
	}
	var resp oneResponse[ContextUsage]
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// ContextRaw fetches the session's raw prompt index.
func (c *Client) ContextRaw(ctx context.Context, id string, includePrompt bool) (*ContextRaw, error) {
	path := "/api/experimental/session/" + id + "/context/raw"
	if includePrompt {
		path += "?includePrompt=true"
	}
	var resp oneResponse[ContextRaw]
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}

// SessionMessage fetches one message by id (lazy raw-context reads).
func (c *Client) SessionMessage(ctx context.Context, id, messageID string) (*Message, error) {
	var resp oneResponse[Message]
	if err := c.getJSON(ctx, fmt.Sprintf("/api/session/%s/message/%s", id, strings.ReplaceAll(messageID, "/", "%2F")), &resp); err != nil {
		return nil, err
	}
	return &resp.Data, nil
}
