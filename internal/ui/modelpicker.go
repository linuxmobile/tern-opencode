package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// modelOption is one row of the model panel.
type modelOption struct {
	Value      string
	Label      string
	ProviderID string
	Provider   string
	Context    int64
	PriceIn    float64
	PriceOut   float64
	HasPrice   bool
	Free       bool
	Efforts    []string
}

// modelPickerView is the model panel snapshot the renderer draws.
type modelPickerView struct {
	items         []modelOption
	query         string
	selected      string
	effort        string
	current       string
	currentEffort string
	recent        []string
	favorites     []string
}

func (mv *modelPickerView) isFavorite(value string) bool {
	for _, f := range mv.favorites {
		if f == value {
			return true
		}
	}
	return false
}

type modelHistory struct {
	Recent    []string `json:"recent,omitempty"`
	Favorites []string `json:"favorites,omitempty"`
}

func (a *App) modelHistoryPath() string {
	if a.opts.DataDir == "" {
		return ""
	}
	return filepath.Join(a.dataDir(), "model-history.json")
}

func (a *App) loadModelHistory() {
	path := a.modelHistoryPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var h modelHistory
	if json.Unmarshal(data, &h) != nil {
		return
	}
	a.mu.Lock()
	a.histRecent = h.Recent
	a.histFavorites = h.Favorites
	a.mu.Unlock()
}

func (a *App) saveModelHistory() {
	path := a.modelHistoryPath()
	if path == "" {
		return
	}
	a.mu.Lock()
	h := modelHistory{Recent: append([]string{}, a.histRecent...), Favorites: append([]string{}, a.histFavorites...)}
	a.mu.Unlock()
	data, err := json.Marshal(h)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, data, 0o644)
}

const maxRecentModels = 12

func (a *App) recordRecent(value string) {
	if value == "" {
		return
	}
	a.mu.Lock()
	out := []string{value}
	for _, v := range a.histRecent {
		if v != value {
			out = append(out, v)
		}
	}
	if len(out) > maxRecentModels {
		out = out[:maxRecentModels]
	}
	a.histRecent = out
	if a.modelPicker != nil && !a.modelPicker.isFavorite(value) {
		rec := []string{value}
		for _, v := range a.modelPicker.recent {
			if v != value {
				rec = append(rec, v)
			}
		}
		if len(rec) > maxRecentModels {
			rec = rec[:maxRecentModels]
		}
		a.modelPicker.recent = rec
	}
	a.mu.Unlock()
	a.saveModelHistory()
}

func (a *App) toggleFavorite(value string) {
	if value == "" {
		return
	}
	a.mu.Lock()
	found := false
	var out []string
	for _, f := range a.histFavorites {
		if f == value {
			found = true
			continue
		}
		out = append(out, f)
	}
	if !found {
		out = append(out, value)
	}
	a.histFavorites = out
	if a.modelPicker != nil {
		if found {
			var favs []string
			for _, f := range a.modelPicker.favorites {
				if f != value {
					favs = append(favs, f)
				}
			}
			a.modelPicker.favorites = favs
		} else {
			a.modelPicker.favorites = append(a.modelPicker.favorites, value)
		}
	}
	a.mu.Unlock()
	a.saveModelHistory()
	a.render()
}

func (a *App) toggleFavoriteSelected() {
	a.mu.Lock()
	var sel string
	if a.modelPicker != nil {
		sel = effectiveModelSelected(a.modelPicker, filteredModels(a.modelPicker))
	}
	a.mu.Unlock()
	if sel != "" {
		a.toggleFavorite(sel)
	}
}

func (mv *modelPickerView) item(id string) *modelOption {
	for i := range mv.items {
		if mv.items[i].Value == id {
			return &mv.items[i]
		}
	}
	return nil
}

func (mv *modelPickerView) defaultEffort(it *modelOption) string {
	if it == nil || len(it.Efforts) == 0 {
		return ""
	}
	if it.Value == mv.current {
		for _, e := range it.Efforts {
			if e == mv.effort {
				return e
			}
		}
	}
	for _, e := range it.Efforts {
		if e == "default" {
			return "default"
		}
	}
	return it.Efforts[0]
}

// filteredModels applies the panel search query.
func filteredModels(mv *modelPickerView) []modelOption {
	if mv == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(mv.query))
	if q == "" {
		return mv.items
	}
	var out []modelOption
	for _, it := range mv.items {
		hay := strings.ToLower(it.Label + " " + it.Provider + " " + it.Value)
		if strings.Contains(hay, q) {
			out = append(out, it)
		}
	}
	return out
}

func effectiveModelSelected(mv *modelPickerView, items []modelOption) string {
	if mv != nil {
		for _, it := range items {
			if it.Value == mv.selected {
				return it.Value
			}
		}
	}
	if len(items) > 0 {
		return items[0].Value
	}
	return ""
}

// buildModelOptions snapshots the catalog (or the bar choices when
// only ACP config is available) into panel rows grouped by provider.
func (a *App) buildModelOptions() []modelOption {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.catalogModels) > 0 {
		models := enabledModels(a.catalogModels)
		sort.SliceStable(models, func(i, j int) bool {
			if models[i].ProviderID != models[j].ProviderID {
				return models[i].ProviderID < models[j].ProviderID
			}
			return models[i].Name < models[j].Name
		})
		var out []modelOption
		for _, m := range models {
			it := modelOption{
				Value:      advertisedModel(m),
				Label:      m.Name,
				ProviderID: m.ProviderID,
				Provider:   a.providerNames[m.ProviderID],
			}
			if it.Provider == "" {
				it.Provider = m.ProviderID
			}
			if it.Label == "" {
				it.Label = m.ID
			}
			if m.Limit != nil {
				it.Context = m.Limit.Context
			}
			if len(m.Cost) > 0 {
				it.HasPrice = true
				it.PriceIn = m.Cost[0].Input
				it.PriceOut = m.Cost[0].Output
				it.Free = m.Cost[0].Input == 0 && m.Cost[0].Output == 0
			}
			if opt, ok := effortOption(models, it.Value); ok {
				for _, o := range opt.Options {
					it.Efforts = append(it.Efforts, o.Value)
				}
			}
			out = append(out, it)
		}
		return out
	}
	current := a.model.Model
	var out []modelOption
	for _, ch := range a.model.ModelOpts {
		it := modelOption{Value: ch.Value, Label: ch.Label, Provider: ch.Detail}
		if it.Provider == "" {
			it.Provider = "Other"
		}
		if it.Value == current {
			for _, e := range a.model.EffortOpts {
				it.Efforts = append(it.Efforts, e.Value)
			}
		}
		out = append(out, it)
	}
	return out
}

// openModelPicker shows the model panel seeded from the current
// model and effort.
func (a *App) openModelPicker() {
	items := a.buildModelOptions()
	if len(items) == 0 {
		a.notice("model catalog still loading")
		return
	}
	a.mu.Lock()
	a.picker = nil
	mv := &modelPickerView{
		items:         items,
		current:       a.model.Model,
		currentEffort: a.model.Effort,
		selected:      a.model.Model,
		recent:        append([]string{}, a.histRecent...),
		favorites:     append([]string{}, a.histFavorites...),
	}
	if mv.item(mv.selected) == nil {
		mv.selected = items[0].Value
	}
	mv.effort = a.model.Effort
	mv.effort = mv.defaultEffort(mv.item(mv.selected))
	a.modelPicker = mv
	a.mu.Unlock()
	a.render()
}

func (a *App) closeModelPicker() {
	a.mu.Lock()
	a.modelPicker = nil
	a.mu.Unlock()
	a.render()
}

func (a *App) hasModelPicker() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.modelPicker != nil
}

// modelMove shifts the panel selection within the filtered rows.
func (a *App) modelMove(delta int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mv := a.modelPicker
	if mv == nil {
		return
	}
	items := filteredModels(mv)
	if len(items) == 0 {
		return
	}
	sel := effectiveModelSelected(mv, items)
	idx := 0
	for i, it := range items {
		if it.Value == sel {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(items) + len(items)) % len(items)
	mv.selected = items[idx].Value
	mv.effort = mv.defaultEffort(mv.item(mv.selected))
	a.render()
}

// modelType edits the panel search query.
func (a *App) modelType(text string, backspace bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mv := a.modelPicker
	if mv == nil {
		return
	}
	if backspace {
		r := []rune(mv.query)
		if len(r) > 0 {
			mv.query = string(r[:len(r)-1])
		}
	} else {
		mv.query += text
	}
	a.render()
}

// modelCycleEffort rotates the effort choice of the selected model.
func (a *App) modelCycleEffort(delta int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mv := a.modelPicker
	if mv == nil {
		return
	}
	it := mv.item(effectiveModelSelected(mv, filteredModels(mv)))
	if it == nil || len(it.Efforts) == 0 {
		return
	}
	idx := 0
	for i, e := range it.Efforts {
		if e == mv.effort {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(it.Efforts) + len(it.Efforts)) % len(it.Efforts)
	mv.effort = it.Efforts[idx]
	a.render()
}

func (a *App) modelSelect(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mv := a.modelPicker
	if mv == nil || mv.item(id) == nil {
		return
	}
	mv.selected = id
	mv.effort = mv.defaultEffort(mv.item(id))
	a.render()
}

// modelEffortPick applies the selected model with a clicked effort.
func (a *App) modelEffortPick(effort string) {
	a.mu.Lock()
	mv := a.modelPicker
	if mv == nil {
		a.mu.Unlock()
		return
	}
	sel := effectiveModelSelected(mv, filteredModels(mv))
	a.mu.Unlock()
	if sel != "" {
		a.applyModelEffort(sel, effort)
	}
}

// modelActivate applies the selected (or activated) model.
func (a *App) modelActivate(id string) {
	if strings.HasPrefix(id, "section:") {
		return
	}
	a.mu.Lock()
	mv := a.modelPicker
	if mv == nil {
		a.mu.Unlock()
		return
	}
	if id == "" {
		id = effectiveModelSelected(mv, filteredModels(mv))
	} else if id != effectiveModelSelected(mv, filteredModels(mv)) {
		if it := mv.item(id); it != nil {
			mv.effort = mv.defaultEffort(it)
		}
	}
	effort := mv.effort
	a.mu.Unlock()
	if id != "" {
		a.applyModelEffort(id, effort)
	}
}

// applyModelEffort switches model+effort together: queued as
// pending before a session, one REST call in service mode, two
// ordered ACP calls on the fallback path.
func (a *App) applyModelEffort(model, effort string) {
	a.recordRecent(model)
	a.closeModelPicker()
	sid := a.getSession()
	if sid == "" {
		a.mu.Lock()
		a.pendingModel = model
		a.model.Model = model
		a.rebuildEffortLocked()
		if effort != "" {
			a.pendingEffort = effort
			a.model.Effort = effort
		}
		a.mu.Unlock()
		a.render()
		return
	}
	if a.svcMode {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ref := a.modelRefFor(model, effort)
			if err := a.svc.SetModel(ctx, sid, ref); err != nil {
				a.notice("model failed: " + err.Error())
				return
			}
			a.mu.Lock()
			a.model.Model = model
			if effort != "" {
				a.model.Effort = effort
			} else if ref.Variant != "" {
				a.model.Effort = ref.Variant
			}
			a.effortChoicesFor()
			a.mu.Unlock()
			a.render()
			a.notice("model set to " + model)
		}()
		return
	}
	client := a.getClient()
	if client == nil {
		a.notice("model: no session yet — send a message first")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.SetConfigOption(ctx, sid, "model", model); err != nil {
			a.notice("model failed: " + err.Error())
			return
		}
		if effort != "" {
			if err := client.SetConfigOption(ctx, sid, "effort", effort); err != nil {
				a.notice("effort failed: " + err.Error())
				return
			}
		}
		a.mu.Lock()
		a.model.Model = model
		if effort != "" {
			a.model.Effort = effort
		}
		a.effortChoicesFor()
		a.mu.Unlock()
		a.render()
		a.notice("model set to " + model)
	}()
}
