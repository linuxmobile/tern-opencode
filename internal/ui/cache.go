package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
)

// cacheReq is one request's prompt-cache split.
type cacheReq struct {
	AtMs  int64
	Input int64
	Read  int64
	Write int64
}

func timeNowMs() int64 { return time.Now().UnixMilli() }

// hitPct is the share of prompt tokens served from cache.
func (r cacheReq) hitPct() float64 {
	total := r.Input + r.Read + r.Write
	if total <= 0 {
		return 0
	}
	return 100 * float64(r.Read) / float64(total)
}

// addStepTokens folds one settled step into the session cache totals.
func (m *Model) addStepTokens(u server.TokenUsage, atMs int64) {
	if atMs <= 0 {
		atMs = time.Now().UnixMilli()
	}
	m.TokInput += u.Input
	m.TokOutput += u.Output
	m.TokReasoning += u.Reasoning
	m.CacheRead += u.Cache.Read
	m.CacheWrite += u.Cache.Write
	m.LastInput = u.Input
	m.LastRead = u.Cache.Read
	m.LastWrite = u.Cache.Write
	if atMs > 0 {
		m.LastAtMs = atMs
	}
	req := cacheReq{AtMs: m.LastAtMs, Input: u.Input, Read: u.Cache.Read, Write: u.Cache.Write}
	m.CacheHistory = append(m.CacheHistory, req)
	if len(m.CacheHistory) > 8 {
		m.CacheHistory = m.CacheHistory[len(m.CacheHistory)-8:]
	}
	if m.CompactedAtMs > 0 && m.CompactedTo == 0 && atMs >= m.CompactedAtMs {
		m.CompactedTo = m.ContextUsed
	}
}

// seedTokens replaces the cumulative totals from a session record.
func (m *Model) seedTokens(u server.TokenUsage) {
	m.TokInput = u.Input
	m.TokOutput = u.Output
	m.TokReasoning = u.Reasoning
	m.CacheRead = u.Cache.Read
	m.CacheWrite = u.Cache.Write
}

// resetCache clears the session cache accounting.
func (m *Model) resetCache() {
	m.TokInput, m.TokOutput, m.TokReasoning = 0, 0, 0
	m.CacheRead, m.CacheWrite = 0, 0
	m.LastInput, m.LastRead, m.LastWrite, m.LastAtMs = 0, 0, 0, 0
	m.CacheHistory = nil
	m.CompactedAtMs, m.CompactedFrom, m.CompactedTo = 0, 0, 0
}

// copyCacheFrom adopts another model's cache accounting on session load.
func (m *Model) copyCacheFrom(src *Model) {
	if src == nil {
		return
	}
	m.TokInput, m.TokOutput, m.TokReasoning = src.TokInput, src.TokOutput, src.TokReasoning
	m.CacheRead, m.CacheWrite = src.CacheRead, src.CacheWrite
	m.LastInput, m.LastRead, m.LastWrite, m.LastAtMs = src.LastInput, src.LastRead, src.LastWrite, src.LastAtMs
	m.CacheHistory = append([]cacheReq{}, src.CacheHistory...)
	m.CompactedAtMs, m.CompactedFrom, m.CompactedTo = src.CompactedAtMs, src.CompactedFrom, src.CompactedTo
}

// sessionHitPct is the session-wide cache hit rate.
func (m *Model) sessionHitPct() float64 {
	req := cacheReq{Input: m.TokInput, Read: m.CacheRead, Write: m.CacheWrite}
	return req.hitPct()
}

// cacheTTLSeconds resolves the assumed prompt-cache lifetime for a model:
// the env override wins, anthropic models default to the 5-minute tier,
// anything else is unknown (0).
func cacheTTLSeconds(model, override string) int {
	if s := strings.TrimSpace(override); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 {
			return n
		}
	}
	if providerOf(model) == "anthropic" || strings.HasPrefix(modelIDOf(model), "claude") || strings.Contains(modelIDOf(model), "/claude") {
		return 300
	}
	return 0
}

// cacheStage classifies the cache at nowMs: compacted reset, cold expiry,
// expiring soon, warm, or unknown when no TTL is known.
func cacheStage(m *Model, ttlSeconds int64, nowMs int64) (stage string, leftMs int64) {
	if m.CompactedAtMs > 0 && m.LastAtMs < m.CompactedAtMs {
		return "compacted", 0
	}
	if ttlSeconds <= 0 || m.LastAtMs <= 0 {
		return "unknown", 0
	}
	leftMs = m.LastAtMs + ttlSeconds*1000 - nowMs
	switch {
	case leftMs <= 0:
		return "cold", leftMs
	case leftMs <= 60_000:
		return "expiring", leftMs
	default:
		return "warm", leftMs
	}
}

// cacheClock formats a millisecond span as m:ss, or h:mm past an hour.
func cacheClock(ms int64) string {
	sec := ms / 1000
	if sec < 0 {
		sec = -sec
	}
	if sec < 3600 {
		return fmt.Sprintf("%d:%02d", sec/60, sec%60)
	}
	return fmt.Sprintf("%dh %02dm", sec/3600, (sec%3600)/60)
}

// modelPrices returns the current model's list prices per million tokens.
func (a *App) modelPrices() (in, out, cacheRead, cacheWrite float64, ok bool) {
	if a.model.Model == "" {
		return 0, 0, 0, 0, false
	}
	cm := findCatalogModel(a.catalogModels, providerOf(a.model.Model), modelIDOf(a.model.Model))
	if cm == nil || len(cm.Cost) == 0 {
		return 0, 0, 0, 0, false
	}
	c := cm.Cost[0]
	return c.Input, c.Output, c.cacheReadPrice(), c.cacheWritePrice(), true
}

// cacheSavedUSD estimates list-price savings from cache reads so far.
func (m *Model) cacheSavedUSD(inPrice, cacheReadPrice float64) float64 {
	if m.CacheRead <= 0 || inPrice <= cacheReadPrice {
		return 0
	}
	return float64(m.CacheRead) * (inPrice - cacheReadPrice) / 1_000_000
}

// rebuildUSD estimates rewriting the current prefix into a cold cache.
func (a *App) rebuildUSD() (float64, bool) {
	_, _, _, writePrice, ok := a.modelPrices()
	if !ok {
		return 0, false
	}
	if writePrice <= 0 {
		writePrice = func() float64 { p, _, _, _, _ := a.modelPrices(); return p }()
	}
	prefix := int64(a.model.ContextUsed)
	if a.model.LastAtMs > 0 {
		if prompt := a.model.LastInput + a.model.LastRead + a.model.LastWrite; prompt > prefix {
			prefix = prompt
		}
	}
	if prefix <= 0 || writePrice <= 0 {
		return 0, false
	}
	return float64(prefix) * writePrice / 1_000_000, true
}

// usagePaneDir locates the tern-opencode-usage plugin's per-pane state dir.
func (a *App) usagePaneDir() string {
	if v := strings.TrimSpace(os.Getenv("TOPENCODE_USAGE_PANE_DIR")); v != "" {
		return v
	}
	dir := a.dataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), "opencode-usage", "panes")
}

type cacheStateFile struct {
	V            int             `json:"v"`
	Pane         string          `json:"pane"`
	Session      string          `json:"session"`
	Label        string          `json:"label"`
	Model        string          `json:"model"`
	Stage        string          `json:"stage"`
	ColdAdvice   string          `json:"coldAdvice"`
	Last         cacheStateReq   `json:"last"`
	Totals       cacheStateReq   `json:"totals"`
	PrefixTokens int64           `json:"prefixTokens"`
	TTLms        int64           `json:"ttlMs"`
	ExpiresAt    int64           `json:"expiresAt"`
	RewriteCost  float64         `json:"rewriteCost,omitempty"`
	Saved        float64         `json:"saved,omitempty"`
	CompactedAt  int64           `json:"compactedAt,omitempty"`
	Priced       bool            `json:"priced"`
	History      []cacheStateReq `json:"history,omitempty"`
	UpdatedAt    int64           `json:"updatedAt"`
}

type cacheStateReq struct {
	Read     int64   `json:"read"`
	Write    int64   `json:"write"`
	Uncached int64   `json:"uncached"`
	Total    int64   `json:"total"`
	HitPct   float64 `json:"hitPct"`
	At       int64   `json:"at,omitempty"`
}

// publishCacheState writes this pane's cache facts for the usage plugin.
func (a *App) publishCacheState() {
	m := &a.model
	if m.LastAtMs <= 0 && m.CacheRead == 0 && m.CacheWrite == 0 {
		return
	}
	dir := a.usagePaneDir()
	pane := paneKey()
	if dir == "" || pane == "" {
		return
	}
	now := time.Now().UnixMilli()
	ttl := int64(cacheTTLSeconds(m.Model, os.Getenv("TOPENCODE_CACHE_TTL"))) * 1000
	stage, _ := cacheStage(m, ttl/1000, now)
	last := cacheReq{AtMs: m.LastAtMs, Input: m.LastInput, Read: m.LastRead, Write: m.LastWrite}
	totals := cacheReq{Input: m.TokInput, Read: m.CacheRead, Write: m.CacheWrite}
	state := cacheStateFile{
		V: 1, Pane: pane, Session: a.getSession(), Label: m.Title, Model: m.Model, Stage: stage,
		Last:   stateReq(last),
		Totals: stateReq(totals),
		TTLms:  ttl, UpdatedAt: now,
	}
	if ttl > 0 && m.LastAtMs > 0 {
		state.ExpiresAt = m.LastAtMs + ttl
	}
	if state.PrefixTokens = int64(m.ContextUsed); state.PrefixTokens <= 0 {
		state.PrefixTokens = last.Input + last.Read + last.Write
	}
	if cost, ok := a.rebuildUSD(); ok {
		state.RewriteCost, state.Priced = cost, true
	}
	if inP, _, readP, _, ok := a.modelPrices(); ok && m.CacheRead > 0 {
		state.Saved = m.cacheSavedUSD(inP, readP)
	}
	if stage == "cold" {
		state.ColdAdvice = "compact"
	}
	state.CompactedAt = m.CompactedAtMs
	if state.Label == "" {
		state.Label = filepath.Base(m.Dir)
	}
	for _, r := range m.CacheHistory {
		state.History = append(state.History, stateReq(r))
	}
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp := filepath.Join(dir, pane+".json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, filepath.Join(dir, pane+".json")); err != nil {
		_ = os.Remove(tmp)
	}
}

// deleteCacheState removes this pane's published state file.
func (a *App) deleteCacheState() {
	dir, pane := a.usagePaneDir(), paneKey()
	if dir == "" || pane == "" {
		return
	}
	_ = os.Remove(filepath.Join(dir, pane+".json"))
}

func stateReq(r cacheReq) cacheStateReq {
	return cacheStateReq{
		Read: r.Read, Write: r.Write, Uncached: r.Input,
		Total: r.Input + r.Read + r.Write, HitPct: r.hitPct(), At: r.AtMs,
	}
}

// cacheSignature fingerprints the cache facts for publish-on-change.
func (m *Model) cacheSignature() string {
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d/%d/%s",
		m.TokInput, m.CacheRead, m.CacheWrite, m.LastAtMs, m.CompactedAtMs, m.ContextUsed, len(m.CacheHistory), m.Model)
}
