package ui

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

type catalogVariant struct {
	ID string `json:"id"`
}

type catalogModel struct {
	ProviderID string           `json:"providerID"`
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Enabled    bool             `json:"enabled"`
	Variants   []catalogVariant `json:"variants"`
}

type catalogAgent struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Hidden      bool   `json:"hidden"`
}

type catalogProvider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type catalogSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

// catalogData is the session-less config snapshot from the server API.
type catalogData struct {
	Models    []catalogModel
	Default   *catalogModel
	Modes     []catalogAgent
	Providers []catalogProvider
	Skills    []catalogSkill
}

var serveURLPattern = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)

// fetchCatalog starts a private `opencode serve` on an ephemeral port,
// reads the model/agent/provider catalog the ACP layer itself uses, and
// stops the server before returning. It never creates a session.
func fetchCatalog(ctx context.Context, bin, cwd string) (*catalogData, error) {
	if bin == "" {
		return nil, fmt.Errorf("catalog: no opencode binary")
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	password := hex.EncodeToString(secret)

	sctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(sctx, bin, "serve", "--port", "0", "--hostname", "127.0.0.1", "--log-level", "warn")
	cmd.Env = append(os.Environ(), "OPENCODE_SERVER_PASSWORD="+password)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()

	base, err := readServeURL(sctx, stdout)
	if err != nil {
		return nil, err
	}
	return pollCatalog(sctx, base, password, cwd)
}

func readServeURL(ctx context.Context, stdout interface{ Read([]byte) (int, error) }) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadString('\n')
			if loc := serveURLPattern.FindString(line); loc != "" {
				ch <- result{line: loc}
				return
			}
			if err != nil {
				ch <- result{err: err}
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return "", fmt.Errorf("catalog: server output ended: %w", r.err)
		}
		return r.line, nil
	}
}

func pollCatalog(ctx context.Context, base, password, cwd string) (*catalogData, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	user := os.Getenv("OPENCODE_SERVER_USERNAME")
	if user == "" {
		user = "opencode"
	}
	get := func(path string, out any) error {
		q := url.Values{"location[directory]": {cwd}}.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path+"?"+q, nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(user, password)
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("catalog: GET %s: %s", path, resp.Status)
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}

	deadline := time.Now().Add(20 * time.Second)
	var models []catalogModel
	var agents []catalogAgent
	for {
		var modelResp struct {
			Data []catalogModel `json:"data"`
		}
		var agentResp struct {
			Data []catalogAgent `json:"data"`
		}
		_ = get("/api/model", &modelResp)
		_ = get("/api/agent", &agentResp)
		models = enabledModels(modelResp.Data)
		agents = primaryAgents(agentResp.Data)
		if len(models) > 0 && len(agents) > 0 {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("catalog: models/agents not ready")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	var providerResp struct {
		Data []catalogProvider `json:"data"`
	}
	_ = get("/api/provider", &providerResp)

	var skillResp struct {
		Data []catalogSkill `json:"data"`
	}
	_ = get("/api/skill", &skillResp)

	var preferred *catalogModel
	defDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(defDeadline) {
		var defResp struct {
			Data *catalogModel `json:"data"`
		}
		if err := get("/api/model/default", &defResp); err == nil && defResp.Data != nil {
			preferred = defResp.Data
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	def := preferred
	if def == nil {
		def = &models[0]
	} else if found := findCatalogModel(models, def.ProviderID, def.ID); found != nil {
		def = found
	}
	return &catalogData{Models: models, Default: def, Modes: agents, Providers: providerResp.Data, Skills: skillResp.Data}, nil
}

func enabledModels(models []catalogModel) []catalogModel {
	out := make([]catalogModel, 0, len(models))
	for _, m := range models {
		if m.Enabled {
			out = append(out, m)
		}
	}
	return out
}

func primaryAgents(agents []catalogAgent) []catalogAgent {
	out := make([]catalogAgent, 0, len(agents))
	for _, a := range agents {
		if a.Mode != "subagent" && !a.Hidden {
			out = append(out, a)
		}
	}
	return out
}

func findCatalogModel(models []catalogModel, providerID, id string) *catalogModel {
	for i := range models {
		if models[i].ProviderID == providerID && models[i].ID == id {
			return &models[i]
		}
	}
	return nil
}

func advertisedModel(m catalogModel) string {
	return m.ProviderID + "/" + m.ID
}

func variantTitle(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '_' || r == '-' })
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

// effortOption builds the effort config option for one model, mirroring
// the ACP layer: variant ids in order, "default" deduplicated in place.
func effortOption(models []catalogModel, advertised string) (acp.ConfigOption, bool) {
	sep := strings.LastIndex(advertised, "/")
	if sep < 0 {
		return acp.ConfigOption{}, false
	}
	model := findCatalogModel(models, advertised[:sep], advertised[sep+1:])
	if model == nil {
		return acp.ConfigOption{}, false
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(model.Variants)+1)
	for _, v := range model.Variants {
		if !seen[v.ID] {
			seen[v.ID] = true
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return acp.ConfigOption{}, false
	}
	if !seen["default"] {
		ids = append(ids, "default")
	}
	opt := acp.ConfigOption{
		ID:           "effort",
		Name:         "Effort",
		Category:     "thought_level",
		Type:         "select",
		CurrentValue: "default",
	}
	for _, id := range ids {
		opt.Options = append(opt.Options, acp.OptionItem{Value: id, Name: variantTitle(id)})
	}
	return opt, true
}

// configOptions mirrors the ACP layer's session config options for a
// fresh selection: model (+effort when the default model has variants)
// and mode, with catalog defaults as current values.
func (c *catalogData) configOptions() []acp.ConfigOption {
	if c == nil || c.Default == nil {
		return nil
	}
	models := enabledModels(c.Models)
	if len(models) == 0 {
		return nil
	}
	def := findCatalogModel(models, c.Default.ProviderID, c.Default.ID)
	if def == nil {
		def = &models[0]
	}
	names := make(map[string]string, len(c.Providers))
	for _, p := range c.Providers {
		names[p.ID] = p.Name
	}
	sorted := append([]catalogModel{}, models...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].ProviderID != sorted[j].ProviderID {
			return sorted[i].ProviderID < sorted[j].ProviderID
		}
		return sorted[i].Name < sorted[j].Name
	})
	modelOpt := acp.ConfigOption{
		ID:           "model",
		Name:         "Model",
		Category:     "model",
		Type:         "select",
		CurrentValue: advertisedModel(*def),
	}
	for _, m := range sorted {
		name := m.Name
		if pn := names[m.ProviderID]; pn != "" {
			name = pn + " / " + m.Name
		}
		modelOpt.Options = append(modelOpt.Options, acp.OptionItem{Value: advertisedModel(m), Name: name})
	}
	opts := []acp.ConfigOption{modelOpt}
	if eff, ok := effortOption(models, advertisedModel(*def)); ok {
		opts = append(opts, eff)
	}
	if len(c.Modes) > 0 {
		modeOpt := acp.ConfigOption{
			ID:           "mode",
			Name:         "Session Mode",
			Category:     "mode",
			Type:         "select",
			CurrentValue: c.Modes[0].ID,
		}
		for _, a := range c.Modes {
			modeOpt.Options = append(modeOpt.Options, acp.OptionItem{Value: a.ID, Name: a.Name, Description: a.Description})
		}
		opts = append(opts, modeOpt)
	}
	return opts
}
