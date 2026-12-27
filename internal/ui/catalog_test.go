package ui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	opserver "github.com/linuxmobile/tern-opencode/internal/server"
)

func catalogFixture() *catalogData {
	models := []catalogModel{
		{ProviderID: "zeta", ID: "new", Name: "Newest", Enabled: true, Variants: []catalogVariant{{ID: "low"}, {ID: "high"}}, Cost: []catalogCost{{Input: 3, Output: 15}}, Limit: &catalogLimit{Context: 200_000}},
		{ProviderID: "alpha", ID: "old", Name: "Oldest", Enabled: true, Cost: []catalogCost{{Input: 0, Output: 0}}, Limit: &catalogLimit{Context: 1_000_000}},
		{ProviderID: "alpha", ID: "off", Name: "Disabled", Enabled: false},
	}
	modes := primaryAgents([]catalogAgent{
		{ID: "build", Name: "Build", Mode: "primary"},
		{ID: "sub", Name: "Sub", Mode: "subagent"},
		{ID: "plan", Name: "Plan", Description: "read only", Mode: "primary"},
		{ID: "hidden", Name: "Hidden", Mode: "primary", Hidden: true},
	})
	return &catalogData{
		Models:    models,
		Default:   &models[0],
		Modes:     modes,
		Providers: []catalogProvider{{ID: "zeta", Name: "Zeta Inc"}, {ID: "alpha", Name: "Alpha"}},
	}
}

func TestCatalogConfigOptions(t *testing.T) {
	opts := catalogFixture().configOptions()
	if len(opts) != 3 {
		t.Fatalf("options = %+v", opts)
	}
	model := opts[0]
	if model.CurrentValue != "zeta/new" {
		t.Fatalf("model current = %q", model.CurrentValue)
	}
	if len(model.Options) != 2 || model.Options[0].Value != "alpha/old" || model.Options[0].Name != "Alpha / Oldest" || model.Options[1].Name != "Zeta Inc / Newest" {
		t.Fatalf("model options = %+v", model.Options)
	}
	if model.Options[0].Description != "Alpha · 1M ctx · Free" || model.Options[1].Description != "Zeta Inc · 200k ctx · $3/$15" {
		t.Fatalf("model details = %q, %q", model.Options[0].Description, model.Options[1].Description)
	}
	effort := opts[1]
	if effort.CurrentValue != "default" || len(effort.Options) != 3 || effort.Options[2].Value != "default" || effort.Options[0].Name != "Low" {
		t.Fatalf("effort = %+v", effort)
	}
	mode := opts[2]
	if mode.CurrentValue != "build" || len(mode.Options) != 2 || mode.Options[1].Description != "read only" {
		t.Fatalf("mode = %+v", mode)
	}
}

func TestApplyCatalogDefaultsAndSessionWins(t *testing.T) {
	app := testApp()
	app.applyCatalog(catalogFixture())
	if app.model.Model != "zeta/new" || app.model.Mode != "build" || app.model.Effort != "default" {
		t.Fatalf("defaults = model %q mode %q effort %q", app.model.Model, app.model.Mode, app.model.Effort)
	}
	if len(app.model.ModelOpts) != 2 || app.model.ModelOpts[0].Label != "Oldest" || app.model.ModelOpts[0].Detail != "Alpha · 1M ctx · Free" {
		t.Fatalf("model opts = %+v", app.model.ModelOpts)
	}
	if len(app.model.ModeOpts) != 2 || len(app.model.EffortOpts) != 3 {
		t.Fatalf("mode/effort opts = %+v %+v", app.model.ModeOpts, app.model.EffortOpts)
	}

	app2 := testApp()
	app2.sessionConfig = true
	app2.model.Model = "zeta/new"
	app2.model.Effort = "high"
	app2.model.Mode = "plan"
	app2.applyCatalog(catalogFixture())
	if app2.model.Model != "zeta/new" || app2.model.Effort != "high" || app2.model.Mode != "plan" {
		t.Fatalf("session preserved = model %q effort %q mode %q", app2.model.Model, app2.model.Effort, app2.model.Mode)
	}
	if len(app2.model.ModelOpts) != 2 || len(app2.model.EffortOpts) != 3 || len(app2.model.ModeOpts) != 2 {
		t.Fatalf("session opts = model %+v effort %+v mode %+v", app2.model.ModelOpts, app2.model.EffortOpts, app2.model.ModeOpts)
	}
}

func TestSessionRecordBackfillsUsage(t *testing.T) {
	app := testApp()
	app.catalogModels = catalogFixture().Models
	sess := &opserver.Session{Agent: "build", Cost: 0.42}
	sess.Model = &opserver.ModelRef{ID: "new", ProviderID: "zeta", Variant: "high"}
	sess.Tokens.Input = 1000
	sess.Tokens.Output = 500
	sess.Tokens.Reasoning = 100
	sess.Tokens.Cache.Read = 400
	app.mu.Lock()
	app.applySessionFieldsLocked(sess)
	app.mu.Unlock()
	if app.model.ContextUsed != 0 || app.model.ContextSize != 200_000 || app.model.Cost != 0.42 {
		t.Fatalf("usage = used %d size %d cost %v, want cumulative tokens ignored", app.model.ContextUsed, app.model.ContextSize, app.model.Cost)
	}
	if app.model.Effort != "high" || len(app.model.EffortOpts) != 3 {
		t.Fatalf("effort = %q opts %+v", app.model.Effort, app.model.EffortOpts)
	}
}

func TestModelSwitchRefreshesContextSize(t *testing.T) {
	app := testApp()
	app.catalogModels = []catalogModel{
		{ProviderID: "p", ID: "big", Enabled: true, Limit: &catalogLimit{Context: 4_194_304}},
		{ProviderID: "p", ID: "small", Enabled: true, Limit: &catalogLimit{Context: 200_000}},
	}
	app.model.Model = "p/big"
	app.model.ContextSize = 4_194_304
	app.model.ContextUsed = 900_000
	app.setConfigArg("model", "p/small")
	if app.model.ContextSize != 200_000 || app.model.ContextUsed != 200_000 {
		t.Fatalf("/model switch: size %d used %d, want 200000 clamped", app.model.ContextSize, app.model.ContextUsed)
	}

	app.model.ContextSize = 4_194_304
	app.model.ContextUsed = 150_000
	sess := &opserver.Session{Model: &opserver.ModelRef{ProviderID: "p", ID: "big"}}
	app.mu.Lock()
	app.applySessionFieldsLocked(sess)
	app.mu.Unlock()
	if app.model.ContextSize != 4_194_304 || app.model.ContextUsed != 150_000 {
		t.Fatalf("session record: size %d used %d, want 4194304", app.model.ContextSize, app.model.ContextUsed)
	}

	late := testApp()
	late.sessionConfig = true
	late.model.Model = "p/small"
	late.model.ContextSize = 999
	late.model.ContextUsed = 500_000
	late.applyCatalog(&catalogData{Models: app.catalogModels})
	if late.model.ContextSize != 200_000 || late.model.ContextUsed != 200_000 {
		t.Fatalf("catalog refresh: size %d used %d, want 200000 clamped", late.model.ContextSize, late.model.ContextUsed)
	}
}

func TestFetchCatalogSvc(t *testing.T) {
	var sawLocation string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawLocation = r.URL.Query().Get("location[directory]")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/model":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogModel{
				{ProviderID: "p", ID: "def", Name: "Def", Enabled: true, Variants: []catalogVariant{{ID: "high"}}},
			}})
		case "/api/agent":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogAgent{{ID: "build", Name: "Build", Mode: "primary"}}})
		case "/api/provider":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogProvider{{ID: "p", Name: "P"}}})
		case "/api/skill":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogSkill{{ID: "s1", Path: "/tmp/s1/SKILL.md"}}})
		case "/api/model/default":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": &catalogModel{ProviderID: "p", ID: "def", Enabled: true}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &opserver.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cat, err := fetchCatalogSvc(ctx, c, "/tmp/ws")
	if err != nil {
		t.Fatal(err)
	}
	if sawLocation != "/tmp/ws" {
		t.Fatalf("location = %q", sawLocation)
	}
	if cat.Default == nil || advertisedModel(*cat.Default) != "p/def" || len(cat.Skills) != 1 {
		t.Fatalf("catalog = %+v default %+v", cat, cat.Default)
	}
}

func TestEffortOptionNoVariants(t *testing.T) {
	models := []catalogModel{{ProviderID: "p", ID: "m", Enabled: true}}
	if _, ok := effortOption(models, "p/m"); ok {
		t.Fatal("effort option for variant-less model")
	}
	if _, ok := effortOption(models, "p/missing"); ok {
		t.Fatal("effort option for missing model")
	}
}

func TestPollCatalog(t *testing.T) {
	var sawLocation string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawLocation = r.URL.Query().Get("location[directory]")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/model":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogModel{
				{ProviderID: "off", ID: "x", Enabled: false},
				{ProviderID: "p", ID: "def", Name: "Def", Enabled: true, Variants: []catalogVariant{{ID: "high"}}},
			}})
		case "/api/agent":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogAgent{{ID: "build", Name: "Build", Mode: "primary"}}})
		case "/api/provider":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []catalogProvider{{ID: "p", Name: "P"}}})
		case "/api/model/default":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": nil})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cat, err := pollCatalog(ctx, srv.URL, "pw", "/tmp/ws")
	if err != nil {
		t.Fatal(err)
	}
	if sawLocation != "/tmp/ws" {
		t.Fatalf("location = %q", sawLocation)
	}
	if cat.Default == nil || advertisedModel(*cat.Default) != "p/def" {
		t.Fatalf("default = %+v", cat.Default)
	}
	if len(cat.Models) != 1 || len(cat.Modes) != 1 {
		t.Fatalf("catalog = %+v", cat)
	}
}

func TestSetConfigArgQueuesWithoutSession(t *testing.T) {
	app := testApp()
	app.catalogModels = []catalogModel{
		{ProviderID: "p", ID: "m", Name: "M", Enabled: true, Variants: []catalogVariant{{ID: "low"}, {ID: "high"}}},
		{ProviderID: "p", ID: "x", Name: "X", Enabled: true},
	}
	app.setConfigArg("model", "p/m")
	if app.model.Model != "p/m" || app.pendingModel != "p/m" {
		t.Fatalf("model = %q pending %q", app.model.Model, app.pendingModel)
	}
	if len(app.model.EffortOpts) != 3 || app.model.Effort != "default" {
		t.Fatalf("effort opts = %+v effort %q", app.model.EffortOpts, app.model.Effort)
	}
	app.setConfigArg("effort", "high")
	if app.pendingEffort != "high" || app.model.Effort != "high" {
		t.Fatalf("pending effort = %q model %q", app.pendingEffort, app.model.Effort)
	}
	app.setConfigArg("model", "p/x")
	if app.pendingEffort != "" || app.model.Effort != "" || len(app.model.EffortOpts) != 0 {
		t.Fatalf("after model switch pendingEffort=%q effort=%q opts=%+v", app.pendingEffort, app.model.Effort, app.model.EffortOpts)
	}
	app.setModeArg("plan")
	if app.pendingMode != "plan" || app.model.Mode != "plan" {
		t.Fatalf("mode = %q pending %q", app.model.Mode, app.pendingMode)
	}
}

func TestApplyCatalogDefaultsModeWithSessionConfig(t *testing.T) {
	app := testApp()
	app.sessionConfig = true
	cat := &catalogData{
		Models:  []catalogModel{{ProviderID: "p", ID: "def", Name: "Def", Enabled: true}},
		Default: &catalogModel{ProviderID: "p", ID: "def"},
		Modes: []catalogAgent{
			{ID: "build", Name: "Build", Mode: "primary"},
			{ID: "plan", Name: "Plan", Mode: "primary"},
		},
	}
	app.applyCatalog(cat)
	if app.model.Mode != "build" {
		t.Fatalf("mode = %q, want catalog default build", app.model.Mode)
	}
	app.model.Mode = "plan"
	app.applyCatalog(cat)
	if app.model.Mode != "plan" {
		t.Fatalf("mode = %q, want session mode plan kept", app.model.Mode)
	}
}

func TestCycleModeWithoutSession(t *testing.T) {
	app := testApp()
	app.model.Mode = "plan"
	app.model.ModeOpts = []configChoice{{Value: "build"}, {Value: "plan"}}
	app.cycleMode()
	if app.model.Mode != "build" || app.pendingMode != "build" {
		t.Fatalf("mode = %q pending %q", app.model.Mode, app.pendingMode)
	}
	if got := nextMode("build", nil); got != "build" {
		t.Fatalf("nextMode without opts = %q, want current unchanged", got)
	}
}

func TestCycleModeWithSessionDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{}}`)
	}))
	defer srv.Close()

	app := testApp()
	app.svcMode = true
	app.svc = &opserver.Client{Base: srv.URL, Username: "opencode", Password: "pw", HTTP: srv.Client()}
	app.setSession("ses_1")
	app.model.Mode = "build"
	app.model.ModeOpts = []configChoice{{Value: "build"}, {Value: "plan"}}

	done := make(chan struct{})
	go func() {
		app.cycleMode()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cycleMode blocked on the network call")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		mode := app.model.Mode
		app.mu.Unlock()
		if mode == "plan" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("mode never applied")
}
