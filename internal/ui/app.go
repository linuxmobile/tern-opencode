package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	opserver "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern"
)

// Launch is what the command line asked the surface to do.
type Launch struct {
	CWD        string
	Session    string
	Continue   bool
	OpenResume bool
	Auto       bool
}

var debugFile *os.File

func debugf(format string, args ...any) {
	if debugFile == nil {
		return
	}
	fmt.Fprintf(debugFile, format+"\n", args...)
}

func openDebug(path string) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		debugFile = f
	}
}

func openDebugDefault(dataDir string) {
	if path := os.Getenv("TOPENCODE_DEBUG"); path != "" {
		openDebug(path)
		return
	}
	if dataDir == "" {
		return
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dataDir, "topencode-debug.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		debugFile = f
	}
}

// Options configure Run.
type Options struct {
	Version      string
	OpencodeBin  string
	Launch       Launch
	DataDir      string
	SandboxRoots func() []string
}

// App owns the surface, the ACP client and the chat model.
type App struct {
	opts     Options
	sess     *tern.Session
	surface  *tern.Surface
	client   *acp.Client
	started  chan *acp.Client
	startErr chan error
	session  string
	cwd      string
	pending  []stagedAttachment
	pasteSeq int
	filesSeq int

	mu              sync.Mutex
	clientMu        sync.Mutex
	sessionBoot     *sessionBoot
	writerMu        sync.Mutex
	reportMu        sync.Mutex
	lastReport      string
	resumeToken     string
	reportedSession string
	exePath         string
	renderCh        chan struct{}
	model           Model
	approvals       []*pendingApproval
	questions       []*pendingQuestion
	picker          *resumeView
	modelPicker     *modelPickerView
	modeOpen        bool
	modeActive      string
	plusActive      string
	shellsOpen      bool
	shellsActive    string
	shellDetail     string
	shellFollow     int
	providerNames   map[string]string
	histRecent      []string
	histFavorites   []string

	childSurface       *tern.Surface
	detailToolID       string
	usageOpen          bool
	usageTitle         string
	cacheSig           string
	childModel         Model
	replay             *Model
	viewingChild       string
	resolving          map[string]bool
	reconnecting       bool
	appDead            bool
	lastRetry          string
	lastCompact        string
	checkoutShown      bool
	sendable           bool
	prompting          bool
	connLost           bool
	modeCycling        bool
	shellSeq           int
	undoStack          []draftState
	compSel            string
	compDismiss        string
	queue              []queuedPrompt
	queueSeq           int
	historyAll         map[string][]string
	historyIdx         int
	historySaved       string
	historySavedCursor int
	historyActive      bool
	turnSeq            int
	pumping            bool
	loadMu             sync.Mutex
	compMounted        bool
	compKind           string
	sentDraft          string
	sentCursor16       int
	fastDirty          bool
	draftTimer         *time.Timer
	thoughtOpen        map[string]bool
	lastTitle          string
	logoBlob           string
	catalogModels      []catalogModel
	catalogDone        bool
	sessionConfig      bool
	booted             chan struct{}
	bootOnce           sync.Once
	watchBaseline      string
	lastWatchLoad      time.Time
	svc                *opserver.Client
	svcMode            bool
	ownServe           *exec.Cmd
	toolInputs         map[string]string
	toolNames          map[string]string
	catalogReload      bool
	lastStepUsage      opserver.TokenUsage
	haveUsage          bool
	compactionBuf      string
	pendingModel       string
	pendingMode        string
	pendingEffort      string
	focusPending       bool
	plusOpen           bool
}

type pendingQuestion struct {
	message   string
	items     []QuestionPrompt
	answers   map[string]any
	other     map[string]string
	otherUndo map[string][]string
	step      int
	answer    chan questionAnswer
	formID    string
	sessionID string
}

type questionAnswer struct {
	content  map[string]any
	declined bool
}

type questionView struct {
	items   []QuestionPrompt
	answers map[string]any
	other   map[string]string
	step    int
}

func (pq *pendingQuestion) view() *questionView {
	return &questionView{items: pq.items, answers: pq.answers, other: pq.other, step: pq.step}
}

type pendingApproval struct {
	toolCallID string
	options    []ApprovalOption
	answer     chan approvalAnswer
	serverID   string
	sessionID  string
}

type approvalAnswer struct {
	optionID  string
	cancelled bool
}

// Run starts the ACP client in the background and runs the surface loop
// until the user quits or the input ends.
func Run(ctx context.Context, sess *tern.Session, opts Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	openDebugDefault(opts.DataDir)
	debugf("run: cwd=%s bin=%s pane=%q data=%s", opts.Launch.CWD, opts.OpencodeBin, paneKey(), opts.DataDir)
	app := &App{
		opts:         opts,
		started:      make(chan *acp.Client, 1),
		startErr:     make(chan error, 1),
		renderCh:     make(chan struct{}, 1),
		focusPending: true,
		booted:       make(chan struct{}),
	}
	app.cwd = opts.Launch.CWD
	if app.cwd == "" {
		app.cwd, _ = os.Getwd()
	}
	app.sess = sess
	app.model.Dir = app.cwd
	app.loadPaneConfig()
	app.loadModelHistory()
	app.historyAll = loadPromptHistory(opts.DataDir)
	app.captureResumeToken()
	if exe, err := os.Executable(); err == nil {
		app.exePath = exe
	}
	joinedSvc := app.tryDiscoveredService(ctx)
	if !joinedSvc {
		go app.startClient(ctx)
	}
	go app.loadFiles()
	go app.loadCatalog()

	if id, err := sess.Blob(openCodeIconPNG, "image/png"); err == nil {
		app.logoBlob = id
	}
	sf, err := sess.Open(tern.SurfaceOptions{
		Mode:  tern.Inline,
		Title: "OpenCode · " + filepath.Base(app.cwd),
		Role:  roleApp + ".chat",
		Chat:  true,
		Font:  tern.FontSans,
	})
	if err != nil {
		return err
	}
	app.surface = sf
	_ = sf.Stylesheet("topencode", surfaceCSS)
	if caps := sess.Caps(); len(caps.Features) > 0 {
		debugf("caps: features=%v kinds=%d tray=%v", caps.Features, len(caps.Kinds), caps.HasFeature("tray"))
	}
	app.reportCwd()
	go app.watchSession(ctx)
	go app.renderLoop(ctx)
	app.render()
	if joinedSvc {
		go app.startServiceLoops(ctx)
	}
	err = sess.Run(ctx, app.handle)
	app.deleteCacheState()
	app.mu.Lock()
	app.appDead = true
	app.mu.Unlock()
	cancel()
	if client := app.getClient(); client != nil {
		_ = client.Close()
	}
	if app.ownServe != nil && app.ownServe.Process != nil {
		_ = app.ownServe.Process.Kill()
		_ = app.ownServe.Wait()
	}
	app.reportState("clear", "", "")
	return err
}

// renderLoop is the only caller of Surface.Render: renders coalesce into one
// pending frame, and a frame blocked on flow-control credits never keeps the
// ACP read goroutine (which feeds onUpdate) waiting on the model lock.
func (a *App) renderLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.renderCh:
			if a.surface == nil {
				continue
			}
			a.mu.Lock()
			var qv *questionView
			if pq := a.frontQuestionLocked(); pq != nil {
				qv = pq.view()
			}
			pending := append([]stagedAttachment{}, a.pending...)
			var pv *resumeView
			if a.picker != nil {
				pv = a.picker
			}
			mv := a.modelPicker
			h := handlers{
				approve:       a.resolveApproval,
				change:        a.questionSetAnswer,
				act:           a.questionAction,
				selectQ:       a.questionSelect,
				pickCommand:   a.pickCommand,
				pickFile:      a.pickFile,
				unstage:       a.unstage,
				attach:        func() { go a.stageClipboardImage() },
				pickResume:    a.pickResume,
				resumeSelect:  a.resumeSelect,
				openChild:     a.openChild,
				openDetail:    a.openToolDetail,
				openShell:     a.openShellDetail,
				stopShell:     a.stopShell,
				closeChild:    a.closeChild,
				reconnect:     a.reconnect,
				compSel:       a.compSel,
				compDismiss:   a.compDismiss,
				compSelect:    a.compSelect,
				queue:         append([]queuedPrompt{}, a.queue...),
				dequeue:       a.dequeuePrompt,
				trayOpen:      a.trayOpen,
				trayStop:      a.trayStop,
				trayOK:        a.sess != nil && a.sess.Caps().HasFeature("tray"),
				suggest:       a.suggestPrompt,
				plusPick:      a.plusAction,
				plusOpen:      a.plusOpen,
				setModel:      func(v string) { a.setConfigArg("model", v) },
				setMode:       func(v string) { a.setModeArg(v) },
				openModels:    a.openModelPicker,
				modeOpen:      a.modeOpen,
				modeActive:    a.modeActive,
				plusActive:    a.plusActive,
				shellsOpen:    a.shellsOpen,
				shellsActive:  a.shellsActive,
				modelSelect:   a.modelSelect,
				modelPick:     a.modelActivate,
				sendNow:       func() { _ = a.submit() },
				stopTurn:      a.cancelPrompt,
				cycleMode:     a.cycleMode,
				focusEditor:   a.focusEditor,
				toggleThought: a.toggleThought,
				thoughtOpen:   a.thoughtOpen,
				openUsage:     func() { a.openUsage("usage") },
				usage:         a.usageNodeLocked(),
				detail:        a.detailNodeLocked(),
				version:       a.opts.Version,
				logoBlob:      a.logoBlob,
			}
			sentDraft, sentCursor16 := editorDisplay(&a.model, h)
			view := render(&a.model, qv, pv, mv, a.sendable && qv == nil && pv == nil && mv == nil, h, pending)
			var childView tern.View
			childSF := a.childSurface
			hasChild := childSF != nil
			if hasChild {
				childView = renderChild(&a.childModel, h)
			}
			title := a.model.Title
			changed := title != "" && title != a.lastTitle
			if changed {
				a.lastTitle = title
			}
			modalOpen := qv != nil || pv != nil || mv != nil || a.viewingChild != "" || a.detailToolID != "" || a.usageOpen
			wantFocus := !modalOpen && a.focusPending
			if wantFocus {
				a.focusPending = false
			}
			if sig := a.model.cacheSignature(); sig != a.cacheSig {
				a.cacheSig = sig
				a.publishCacheState()
			}
			surface := a.surface
			a.mu.Unlock()
			if err := surface.Render(view); err != nil {
				debugf("render: %v", err)
			}
			a.mu.Lock()
			// Fast-path text ops move the frontend buffer past
			// the SDK's sent tree, and a parted edit leaves it
			// somewhere else entirely. The render above may emit
			// nothing (submit-clear) or append the same text
			// again, so always end with one authoritative
			// replace of the draft as it stands now.
			curText, curCursor := editorDisplay(&a.model, h)
			_, _, compShown := completionShown(&a.model, h)
			if (a.fastDirty || curText != sentDraft) && !compShown && !a.compMounted {
				_ = surface.Send(
					tern.OpText(composerFocusID, "replace", curText),
					tern.OpSet(composerFocusID, map[string]any{"cursor": curCursor}),
				)
			}
			a.fastDirty = false
			if curText == sentDraft {
				a.sentDraft, a.sentCursor16 = sentDraft, sentCursor16
			} else {
				a.sentDraft, a.sentCursor16 = curText, curCursor
			}
			a.compMounted = false
			a.compKind = ""
			if qv == nil && pv == nil && mv == nil && completionPicker(&a.model, h) != nil {
				a.compMounted = true
				if c, ok := activeCompletion(&a.model); ok {
					a.compKind = c.kind
				}
			}
			a.mu.Unlock()
			if mv != nil && !mv.selReady {
				mv.selReady = true
				a.render()
			}
			if wantFocus {
				_ = surface.Focus(composerFocusID)
			}
			if hasChild {
				if err := childSF.Render(childView); err != nil {
					debugf("render child: %v", err)
				}
			}
			if changed {
				a.setTitle(title)
			}
		}
	}
}

func (a *App) markBooted() {
	a.bootOnce.Do(func() { close(a.booted) })
}

// tryDiscoveredService joins the already-running shared service and
// seeds the composer catalog from it synchronously, so the first
// frame already carries real model/mode/effort values. Bounded and
// only attempted with a discovered, healthy service; every other
// path falls through to the async boot.
func (a *App) tryDiscoveredService(ctx context.Context) bool {
	svc, err := opserver.Discover()
	if err != nil {
		return false
	}
	c := svc.NewClient()
	hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	healthy := c.Healthy(hctx)
	cancel()
	if !healthy {
		debugf("client: discovered service at %s not healthy", svc.URL)
		return false
	}
	cctx, ccancel := context.WithTimeout(ctx, 4*time.Second)
	cat, err := fetchCatalogSvc(cctx, c, a.cwd)
	ccancel()
	if err == nil {
		a.applyCatalog(cat)
	} else {
		debugf("catalog: service seed: %v", err)
	}
	a.joinService(c, nil)
	return true
}

// tryServiceMode joins the user's running opencode service when
// reachable, else spawns a private long-lived serve. Either way the
// REST+SSE client drives the surface; ACP is only the fallback when
// no server can be had at all.
func (a *App) tryServiceMode(ctx context.Context) bool {
	if svc, err := opserver.Discover(); err == nil {
		c := svc.NewClient()
		if c.Healthy(ctx) {
			a.joinService(c, nil)
			a.startServiceLoops(ctx)
			return true
		}
		debugf("client: discovered service at %s not healthy", svc.URL)
	}
	if a.opts.OpencodeBin != "" {
		if c, cmd, err := opserver.Spawn(ctx, a.opts.OpencodeBin, a.cwd); err == nil && c.Healthy(ctx) {
			a.joinService(c, cmd)
			a.startServiceLoops(ctx)
			return true
		} else if err != nil {
			debugf("client: own serve failed: %v", err)
		}
	}
	return false
}

func (a *App) joinService(c *opserver.Client, own *exec.Cmd) {
	debugf("client: service mode %s", c.Base)
	a.svc = c
	a.svcMode = true
	a.ownServe = own
	a.toolInputs = map[string]string{}
	a.toolNames = map[string]string{}
	a.started <- nil
	a.mu.Lock()
	a.sendable = true
	a.mu.Unlock()
	a.markBooted()
}

func (a *App) startServiceLoops(ctx context.Context) {
	a.attachService(ctx)
	go a.subscribeEvents(ctx, a.svc)
	go a.watchChildSessions(ctx)
	a.render()
}

func (a *App) startClient(ctx context.Context) {
	if a.tryServiceMode(ctx) {
		return
	}
	debugf("client: start %s acp", a.opts.OpencodeBin)
	client, err := acp.Start(ctx, a.opts.OpencodeBin, a.opts.Version)
	if err != nil {
		debugf("client: start error: %v", err)
		a.reportState("error", "", err.Error())
		a.showReconnectCard("OpenCode ACP could not start: " + err.Error())
		a.markBooted()
		a.startErr <- err
		return
	}
	a.setClient(client)
	client.SetUpdateHandler(a.onUpdate)
	client.SetReverseHandler(a.onReverse)
	client.SetCloseHandler(func() { a.onClientClosed(client) })
	if debugFile != nil {
		client.Record(debugFile)
	}
	debugf("client: initialize")
	if _, err := client.Initialize(ctx); err != nil {
		debugf("client: initialize error: %v", err)
		_ = client.Close()
		a.reportState("error", "", err.Error())
		a.showReconnectCard("OpenCode ACP could not initialize: " + err.Error())
		a.markBooted()
		a.startErr <- err
		return
	}
	debugf("client: ready")
	a.markBooted()
	a.started <- client
	a.mu.Lock()
	a.sendable = true
	a.mu.Unlock()
	go a.subscribeService(ctx)
	a.render()
	a.attach(ctx, client)
}

// refreshContextSizeLocked sets the window size for the current model
// from the catalog and clamps used tokens to it. Caller holds mu.
func (a *App) refreshContextSizeLocked() {
	size := 0
	if a.model.Model != "" {
		if cm := findCatalogModel(a.catalogModels, providerOf(a.model.Model), modelIDOf(a.model.Model)); cm != nil && cm.Limit != nil && cm.Limit.Context > 0 {
			size = int(cm.Limit.Context)
		}
	}
	a.model.ContextSize = size
	if size > 0 && a.model.ContextUsed > size {
		a.model.ContextUsed = size
	}
}

// backfillContextLocked folds a session record's token/cost totals
// into the usage fields, taking the window size from the catalog
// model's limit. Caller holds mu.
func (a *App) backfillContextLocked(sess *opserver.Session) {
	if sess != nil && sess.Cost > 0 {
		a.model.Cost = sess.Cost
	}
	if sess != nil {
		a.model.seedTokens(sess.Tokens)
	}
	a.refreshContextSizeLocked()
}

func providerOf(advertised string) string {
	if i := strings.Index(advertised, "/"); i > 0 {
		return advertised[:i]
	}
	return ""
}

func modelIDOf(advertised string) string {
	if i := strings.Index(advertised, "/"); i > 0 {
		return advertised[i+1:]
	}
	return advertised
}

// applySessionFieldsLocked folds a service session record into
// the composer config fields. Caller holds mu.
func (a *App) applySessionFieldsLocked(sess *opserver.Session) {
	if sess == nil {
		return
	}
	if sess.Model != nil {
		a.model.Model = sess.Model.String()
		if sess.Model.Variant != "" {
			a.model.Effort = sess.Model.Variant
		}
		if opt, ok := effortOption(a.catalogModels, a.model.Model); ok {
			a.model.EffortOpts = optionChoices(opt)
			if a.model.Effort == "" {
				a.model.Effort = opt.CurrentValue
			}
		}
	}
	if sess.Agent != "" {
		a.model.Mode = sess.Agent
	}
	a.backfillContextLocked(sess)
	a.sessionConfig = true
}

// modelRefFor builds a service model ref from a bar value plus the
// desired effort variant (defaulting to the catalog's variant).
func (a *App) modelRefFor(value, variant string) opserver.ModelRef {
	ref := opserver.ModelRef{ID: value, Variant: variant}
	if i := strings.Index(value, "/"); i > 0 {
		ref.ProviderID = value[:i]
		ref.ID = value[i+1:]
	}
	if ref.Variant == "" {
		a.mu.Lock()
		opt, ok := effortOption(a.catalogModels, value)
		a.mu.Unlock()
		if ok {
			ref.Variant = opt.CurrentValue
		}
	}
	return ref
}

// workDir returns the current working directory. Callers must not hold mu.
func (a *App) workDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cwd
}

// skillsCopy returns a copy of the skill list. Callers must not hold mu.
func (a *App) skillsCopy() []skillEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]skillEntry{}, a.model.Skills...)
}

// ensureSessionSvc creates the pane's session on the service.
// Caller owns the session boot.
func (a *App) ensureSessionSvc(ctx context.Context) (string, error) {
	sess, err := a.svc.CreateSession(ctx, a.cwd)
	if err != nil {
		debugf("prompt: session create error: %v", err)
		return "", err
	}
	sid := sess.ID
	debugf("prompt: session create ok %s", sid)
	a.setSession(sid)
	a.mu.Lock()
	a.applySessionFieldsLocked(sess)
	pendingModel, pendingEffort, pendingMode := a.pendingModel, a.pendingEffort, a.pendingMode
	a.pendingModel, a.pendingEffort, a.pendingMode = "", "", ""
	a.mu.Unlock()
	a.render()
	if pendingModel == "" && pendingEffort == "" && pendingMode == "" {
		return sid, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if pendingModel != "" {
		if err := a.svc.SetModel(rctx, sid, a.modelRefFor(pendingModel, pendingEffort)); err != nil {
			debugf("pending model: %v", err)
		} else {
			a.mu.Lock()
			a.model.Model = pendingModel
			if pendingEffort != "" {
				a.model.Effort = pendingEffort
			}
			a.refreshContextSizeLocked()
			a.mu.Unlock()
		}
	} else if pendingEffort != "" {
		a.mu.Lock()
		current := a.model.Model
		a.mu.Unlock()
		if err := a.svc.SetModel(rctx, sid, a.modelRefFor(current, pendingEffort)); err != nil {
			debugf("pending effort: %v", err)
		} else {
			a.mu.Lock()
			a.model.Effort = pendingEffort
			a.mu.Unlock()
		}
	}
	if pendingMode != "" {
		if err := a.svc.SetAgent(rctx, sid, pendingMode); err != nil {
			debugf("pending mode: %v", err)
		} else {
			a.mu.Lock()
			a.model.Mode = pendingMode
			a.mu.Unlock()
		}
	}
	a.render()
	return sid, nil
}

// attachService opens the session the command line named, the
// latest here, or this pane's recorded session (service mode).
func (a *App) attachService(ctx context.Context) {
	l := a.opts.Launch
	if l.OpenResume {
		a.openPicker()
		return
	}
	id := l.Session
	if id == "" && l.Continue {
		if items, err := a.fetchResumeItems(ctx); err == nil && len(items) > 0 {
			id = items[0].ID
		}
	}
	if id == "" {
		id = a.paneStateSession()
	}
	if id == "" {
		return
	}
	debugf("attach: load %s (service)", id)
	a.loadSessionByID(id)
}

// ensureSession returns the current session, creating one when absent.
func (a *App) ensureSession(ctx context.Context, client *acp.Client) (string, error) {
	a.mu.Lock()
	if sid := a.getSession(); sid != "" {
		a.mu.Unlock()
		return sid, nil
	}
	if boot := a.sessionBoot; boot != nil {
		a.mu.Unlock()
		select {
		case <-boot.done:
			return boot.id, boot.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	boot := &sessionBoot{done: make(chan struct{})}
	a.sessionBoot = boot
	a.mu.Unlock()
	var sid string
	var err error
	if a.svcMode {
		sid, err = a.ensureSessionSvc(ctx)
	} else {
		sid, err = a.ensureSessionACP(ctx, client)
	}
	a.mu.Lock()
	boot.id, boot.err = sid, err
	a.sessionBoot = nil
	close(boot.done)
	a.mu.Unlock()
	return sid, err
}

// sessionBoot is one in-flight session creation other callers wait on.
type sessionBoot struct {
	done chan struct{}
	id   string
	err  error
}

func (a *App) ensureSessionACP(ctx context.Context, client *acp.Client) (string, error) {
	debugf("prompt: session/new")
	sid, opts, err := client.NewSession(ctx, a.cwd, nil)
	if err != nil {
		debugf("prompt: session/new error: %v", err)
		return "", err
	}
	debugf("prompt: session/new ok %s", sid)
	a.setSession(sid)
	a.mu.Lock()
	a.applyConfig(opts)
	pendingModel, pendingEffort, pendingMode := a.pendingModel, a.pendingEffort, a.pendingMode
	a.pendingModel, a.pendingEffort, a.pendingMode = "", "", ""
	currentModel, currentMode := a.model.Model, a.model.Mode
	a.mu.Unlock()
	a.render()
	a.replayPendingConfig(ctx, client, sid, pendingModel, pendingEffort, pendingMode, currentModel, currentMode)
	return sid, nil
}

// replayPendingConfig applies choices made before the session existed.
func (a *App) replayPendingConfig(ctx context.Context, client *acp.Client, sid, model, effort, mode, currentModel, currentMode string) {
	if model == "" && effort == "" && mode == "" {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if model != "" && model != currentModel {
		if err := client.SetConfigOption(rctx, sid, "model", model); err != nil {
			debugf("pending model: %v", err)
		}
	}
	if effort != "" {
		if err := client.SetConfigOption(rctx, sid, "effort", effort); err != nil {
			debugf("pending effort: %v", err)
		}
	}
	if mode != "" && mode != currentMode {
		if err := client.SetMode(rctx, sid, mode); err != nil {
			debugf("pending mode: %v", err)
		}
	}
	a.mu.Lock()
	if model != "" {
		a.model.Model = model
	}
	if effort != "" {
		a.model.Effort = effort
	}
	if mode != "" {
		a.model.Mode = mode
	}
	a.refreshContextSizeLocked()
	a.mu.Unlock()
	a.render()
}

// attach opens the session the command line named, the latest here, or
// this pane's recorded session.
func (a *App) attach(ctx context.Context, client *acp.Client) {
	l := a.opts.Launch
	if l.OpenResume {
		a.openPicker()
		return
	}
	id := l.Session
	if id == "" && l.Continue {
		sessions, _, err := client.ListSessions(ctx, a.cwd, "")
		if err == nil {
			if items := resumeItems(sessions); len(items) > 0 {
				id = items[0].ID
			}
		}
	}
	if id == "" {
		id = a.paneStateSession()
	}
	if id == "" {
		return
	}
	debugf("attach: load %s", id)
	a.setSession(id)
	opts, err := client.LoadSession(ctx, id, a.cwd, nil)
	if err != nil {
		debugf("attach: load error: %v", err)
		a.mu.Lock()
		a.model.FinishStreaming()
		a.mu.Unlock()
		a.notice("could not resume " + id + ": " + err.Error())
		a.setSession("")
		return
	}
	a.mu.Lock()
	a.applyConfig(opts)
	a.model.FinishStreaming()
	a.mu.Unlock()
	a.refreshBaseline()
	a.render()
}

func (a *App) setClient(c *acp.Client) {
	a.clientMu.Lock()
	a.client = c
	a.clientMu.Unlock()
}

func (a *App) getClient() *acp.Client {
	a.clientMu.Lock()
	defer a.clientMu.Unlock()
	return a.client
}

func (a *App) setSession(id string) {
	a.clientMu.Lock()
	a.session = id
	a.clientMu.Unlock()
	a.savePaneState()
	a.reportResumeFor(id)
	if a.surface != nil {
		a.reportSessionVar()
	}
}

func (a *App) getSession() string {
	a.clientMu.Lock()
	defer a.clientMu.Unlock()
	return a.session
}

func (a *App) onUpdate(u acp.Update) {
	if a.svcMode {
		return
	}
	if raw, err := json.Marshal(u.Body); err == nil {
		debugf("update: %s %s", u.Body.Kind, truncate(string(raw), 240))
	}
	a.mu.Lock()
	b := u.Body
	m := &a.model
	isChild := false
	if u.SessionID != "" {
		switch {
		case a.viewingChild != "" && u.SessionID == a.viewingChild:
			m = &a.childModel
			isChild = true
		case u.SessionID != a.getSession():
			a.mu.Unlock()
			return
		}
	}
	if a.replay != nil && !isChild {
		m = a.replay
	}
	resolveTool := ""
	var blobModel *Model
	var blobToolID string
	switch b.Kind {
	case "agent_message_chunk":
		if !isChild {
			a.lastRetry = ""
			a.lastCompact = ""
		}
		if blk := b.Chunk(); blk != nil {
			m.AppendChunk(EntryReply, b.MessageID, blk.Text)
		}
	case "agent_thought_chunk":
		if blk := b.Chunk(); blk != nil {
			m.AppendChunk(EntryThought, b.MessageID, blk.Text)
		}
	case "user_message_chunk":
		if blk := b.Chunk(); blk != nil {
			m.AddUser(blk.Text, a.chunkAttachments(blk))
		}
	case "tool_call", "tool_call_update":
		m.ApplyTool(b)
		blobModel, blobToolID = m, b.ToolCallID
		if meta := u.ChildSession(); meta != nil && b.ToolCallID != "" {
			if tool := findToolIn(m, b.ToolCallID); tool != nil {
				tool.ChildID = meta.ID
				tool.ChildTitle = meta.Title
			}
		}
		m.touchEntries()
		if !isChild && b.ToolCallID != "" {
			if tool := findToolIn(m, b.ToolCallID); tool != nil && (tool.Status == "completed" || tool.Status == "failed") {
				resolveTool = b.ToolCallID
			}
		}
	case "plan":
		items := make([]planItem, 0, len(b.Plan))
		for _, p := range b.Plan {
			items = append(items, planItem{Text: p.Content, Status: p.Status})
		}
		m.SetPlan(items)
	case "available_commands_update":
		m.Commands = m.Commands[:0]
		for _, c := range b.AvailableCommands {
			m.Commands = append(m.Commands, c.Name)
		}
	case "config_option_update":
		if !isChild {
			a.sessionConfig = true
			applyConfigTo(m, b.ConfigOptions)
			a.refreshContextSizeLocked()
		}
	case "current_mode_update":
		if !isChild && b.CurrentModeID != "" {
			m.Mode = b.CurrentModeID
		}
	case "session_info_update":
		if b.Title != "" {
			m.Title = b.Title
			if !isChild {
				defer a.savePaneState()
			}
		}
		if !isChild {
			if text := retryNotice(b.Meta); text != "" && text != a.lastRetry {
				a.lastRetry = text
				m.AddNotice("Retrying: " + text)
			}
		}
	case "usage_update":
		m.ContextUsed = b.Used
		m.ContextSize = b.Size
		if m.ContextSize > 0 && m.ContextUsed > m.ContextSize {
			m.ContextUsed = m.ContextSize
		}
		if b.Cost != nil {
			m.Cost = b.Cost.Amount
		}
	default:
		if isCompactionKind(b.Kind) {
			summary := ""
			if blk := b.Chunk(); blk != nil {
				summary = blk.Text
			}
			if summary == "" && len(b.ContentRaw) > 0 {
				var s struct {
					Summary string `json:"summary"`
				}
				if json.Unmarshal(b.ContentRaw, &s) == nil {
					summary = s.Summary
				}
			}
			k := strings.ToLower(b.Kind)
			if strings.Contains(k, "complete") || strings.Contains(k, "done") || strings.Contains(k, "end") {
				m.ContextUsed = 0
			}
			if text := compactionNotice(m, b.Kind, summary); text != a.lastCompact {
				a.lastCompact = text
				m.AddNotice(text)
			}
		}
	}
	a.mu.Unlock()
	if blobToolID != "" {
		a.registerToolBlobsOffLock(blobModel, blobToolID)
	}
	if resolveTool != "" {
		a.maybeResolveChild(resolveTool)
	}
	a.render()
}

// findToolIn locates a tool entry in a model, or nil.
func findToolIn(m *Model, id string) *Tool {
	for i := len(m.Entries) - 1; i >= 0; i-- {
		e := m.Entries[i]
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
			return e.Tool
		}
	}
	return nil
}

// chunkAttachments maps a replayed user chunk's media to a card record.
func (a *App) chunkAttachments(blk *acp.Block) []entryAttachment {
	switch blk.Type {
	case "image":
		att := entryAttachment{Name: "image", Mime: blk.MimeType}
		if data, err := base64.StdEncoding.DecodeString(blk.Data); err == nil {
			att.Size = int64(len(data))
			if a.sess != nil {
				if id, err := a.sess.Blob(data, blk.MimeType); err == nil {
					att.Blob = id
				}
			}
		}
		return []entryAttachment{att}
	case "resource":
		if blk.Resource != nil {
			name := blk.Resource.URI
			if i := strings.LastIndex(name, "/"); i >= 0 {
				name = name[i+1:]
			}
			if un, err := url.PathUnescape(name); err == nil {
				name = un
			}
			return []entryAttachment{{Name: name, Mime: blk.Resource.MimeType, Size: int64(len(blk.Resource.Text))}}
		}
	}
	return nil
}

func (a *App) findToolLocked(id string) *Tool {
	if a.viewingChild != "" {
		for i := len(a.childModel.Entries) - 1; i >= 0; i-- {
			e := a.childModel.Entries[i]
			if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
				return e.Tool
			}
		}
	}
	for i := len(a.model.Entries) - 1; i >= 0; i-- {
		e := a.model.Entries[i]
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
			return e.Tool
		}
	}
	return nil
}

// chooseOption maps an approval act to the ACP option it answers with.
func chooseOption(options []ApprovalOption, act, scope string) string {
	want := []string{}
	switch act {
	case "allow":
		want = []string{"allow_once", "allow_always"}
	case "always":
		want = []string{"allow_always", "allow_once"}
	case "deny":
		want = []string{"reject_once", "reject_always"}
	}
	for _, kind := range want {
		for _, o := range options {
			if o.Kind == kind {
				return o.ID
			}
		}
	}
	if len(options) > 0 {
		return options[0].ID
	}
	return ""
}

// resolveApproval answers the pending approval of a tool and updates its card.
func (a *App) resolveApproval(toolCallID, act, scope string) {
	a.mu.Lock()
	idx := -1
	var ap *pendingApproval
	for i, p := range a.approvals {
		if p.toolCallID == toolCallID {
			idx = i
			ap = p
			break
		}
	}
	if ap == nil {
		a.mu.Unlock()
		return
	}
	a.approvals = append(a.approvals[:idx], a.approvals[idx+1:]...)
	optionID := chooseOption(ap.options, act, scope)
	if tool := a.findToolLocked(toolCallID); tool != nil {
		tool.Awaiting = false
		switch {
		case act == "deny":
			tool.Approved = "denied"
		case act == "always":
			if scope == "session" {
				tool.Approved = "session"
			} else {
				tool.Approved = "always"
			}
		default:
			tool.Approved = "once"
		}
		a.model.touchEntries()
	}
	a.mu.Unlock()
	if ap.serverID != "" {
		decision := "once"
		switch act {
		case "always":
			decision = "always"
		case "deny":
			decision = "reject"
		}
		sid, reqID := ap.sessionID, ap.serverID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := a.svc.ReplyPermission(ctx, sid, reqID, decision); err != nil {
				a.notice("permission reply failed: " + err.Error())
			}
		}()
		a.reportComputed()
		a.render()
		return
	}
	select {
	case ap.answer <- approvalAnswer{optionID: optionID}:
	default:
	}
	a.reportComputed()
	a.render()
}

// frontApproval resolves the oldest pending approval.
func (a *App) frontApproval(act, scope string) bool {
	a.mu.Lock()
	var id string
	if len(a.approvals) > 0 {
		id = a.approvals[0].toolCallID
	}
	a.mu.Unlock()
	if id == "" {
		return false
	}
	a.resolveApproval(id, act, scope)
	return true
}

func (a *App) frontQuestionLocked() *pendingQuestion {
	if len(a.questions) == 0 {
		return nil
	}
	return a.questions[0]
}

func (a *App) frontQuestion() *pendingQuestion {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frontQuestionLocked()
}

// otherItemID resolves a question other-field id (path-qualified
// "<id>.other") to its question id.
func otherItemID(items []QuestionPrompt, id string) string {
	if !strings.HasSuffix(id, ".other") {
		return ""
	}
	stem := strings.TrimSuffix(id, ".other")
	for _, it := range items {
		if stem == it.ID || strings.HasSuffix(stem, "."+it.ID) {
			return it.ID
		}
	}
	if i := strings.LastIndex(stem, "."); i >= 0 {
		return stem[i+1:]
	}
	return stem
}

func (a *App) questionSetAnswer(item string, value any) {
	a.mu.Lock()
	if pq := a.frontQuestionLocked(); pq != nil {
		pq.answers[item] = value
	}
	a.mu.Unlock()
	a.render()
}

func (a *App) questionPick(index int) {
	a.mu.Lock()
	pq := a.frontQuestionLocked()
	if pq != nil && pq.step < len(pq.items) {
		item := pq.items[pq.step]
		if index >= 0 && index < len(item.Choices) {
			pq.answers[item.ID] = item.Choices[index].Value
		}
	}
	a.mu.Unlock()
	a.render()
}

func (a *App) questionAction(act, item string, values map[string]any) {
	a.mu.Lock()
	pq := a.frontQuestionLocked()
	if pq == nil {
		a.mu.Unlock()
		return
	}
	for k, v := range values {
		if id := otherItemID(pq.items, k); id != "" {
			if pq.other == nil {
				pq.other = map[string]string{}
			}
			if s, ok := v.(string); ok {
				pq.other[id] = s
			}
			continue
		}
		pq.answers[k] = v
	}
	if item != "" {
		for i, it := range pq.items {
			if it.ID == item {
				pq.step = i
				break
			}
		}
	}
	submit := act == "submit"
	switch act {
	case "next":
		if pq.step < len(pq.items)-1 {
			pq.step++
		}
	case "back":
		if pq.step > 0 {
			pq.step--
		}
	case "skip":
		if pq.step < len(pq.items)-1 {
			pq.step++
		}
	}
	a.mu.Unlock()
	if submit {
		a.questionSubmit()
		return
	}
	a.render()
}

func (a *App) questionSelect(item string) {
	a.mu.Lock()
	if pq := a.frontQuestionLocked(); pq != nil {
		for i, it := range pq.items {
			if it.ID == item {
				pq.step = i
				break
			}
		}
	}
	a.mu.Unlock()
	a.render()
}

// questionSubmit answers the front question with every collected answer.
func (a *App) questionSubmit() {
	a.mu.Lock()
	pq := a.frontQuestionLocked()
	if pq == nil {
		a.mu.Unlock()
		return
	}
	content := map[string]any{}
	answer := map[string]any{}
	for _, it := range pq.items {
		if v, ok := pq.answers[it.ID]; ok {
			content[it.ID] = v
			answer[it.ID] = v
		}
		if txt := pq.other[it.ID]; txt != "" {
			content[it.ID+"_custom"] = txt
			answer[it.ID] = txt
		}
	}
	formID, sid := pq.formID, pq.sessionID
	a.mu.Unlock()
	if formID != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := a.svc.ReplyForm(ctx, sid, formID, answer); err != nil {
				a.notice("question reply failed: " + err.Error())
			}
		}()
		a.mu.Lock()
		for i, q := range a.questions {
			if q == pq {
				a.questions = append(a.questions[:i], a.questions[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		return
	}
	select {
	case pq.answer <- questionAnswer{content: content}:
	default:
	}
	a.reportComputed()
	a.render()
}

// questionDecline cancels the front question.
func (a *App) questionDecline() {
	pq := a.frontQuestion()
	if pq == nil {
		return
	}
	if pq.formID != "" {
		sid, formID := pq.sessionID, pq.formID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = a.svc.CancelForm(ctx, sid, formID)
		}()
		a.mu.Lock()
		for i, q := range a.questions {
			if q == pq {
				a.questions = append(a.questions[:i], a.questions[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		return
	}
	select {
	case pq.answer <- questionAnswer{declined: true}:
	default:
	}
	a.reportComputed()
	a.render()
}

// suggestPrompt puts a starter prompt into the composer.
func (a *App) suggestPrompt(text string) {
	a.mu.Lock()
	a.pushUndoLocked()
	a.model.SetDraft(text)
	a.mu.Unlock()
	a.render()
}

func (a *App) hasPicker() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.picker != nil
}

func (a *App) hasQuestion() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.questions) > 0
}

func (a *App) cancelQuestions() {
	a.mu.Lock()
	pending := a.questions
	a.questions = nil
	a.mu.Unlock()
	for _, pq := range pending {
		select {
		case pq.answer <- questionAnswer{declined: true}:
		default:
		}
	}
	a.reportComputed()
}

func (a *App) hasApprovals() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.approvals) > 0
}

func (a *App) cancelApprovals() {
	a.mu.Lock()
	pending := a.approvals
	a.approvals = nil
	for _, p := range pending {
		if tool := a.findToolLocked(p.toolCallID); tool != nil {
			tool.Awaiting = false
			a.model.touchEntries()
		}
	}
	a.mu.Unlock()
	for _, p := range pending {
		select {
		case p.answer <- approvalAnswer{cancelled: true}:
		default:
		}
	}
	a.reportComputed()
	a.render()
}

// optionChoices converts one config option's items to picker choices.
func optionChoices(o acp.ConfigOption) []configChoice {
	out := make([]configChoice, 0, len(o.Options))
	for _, it := range o.Options {
		label := it.Name
		if label == "" {
			label = it.Value
		}
		detail := it.Description
		if o.ID == "mode" {
			detail = ""
		} else {
			if i := strings.LastIndex(label, " / "); i > 0 {
				provider := label[:i]
				label = label[i+len(" / "):]
				if detail == "" {
					detail = provider
				} else if !strings.HasPrefix(detail, provider) {
					detail = provider + " · " + detail
				}
			} else if i := strings.Index(label, "/"); i > 0 && !strings.Contains(label, " ") {
				provider := label[:i]
				label = label[i+1:]
				if detail == "" {
					detail = provider
				} else {
					detail = provider + " · " + detail
				}
			}
			if detail == "" || !strings.Contains(detail, "Free") {
				if strings.Contains(it.Name, "Free") && !strings.Contains(detail, "Free") {
					if detail != "" {
						detail += " · "
					}
					detail += "Free"
				}
			}
		}
		out = append(out, configChoice{Value: it.Value, Label: label, Detail: detail})
	}
	return out
}

// applyConfigTo folds config options into a model. Caller holds mu.
func applyConfigTo(m *Model, opts []acp.ConfigOption) {
	choices := optionChoices
	for _, o := range opts {
		switch o.ID {
		case "model":
			m.Model = o.CurrentValue
			if len(o.Options) > 0 {
				m.ModelOpts = choices(o)
			}
		case "effort":
			m.Effort = o.CurrentValue
			if len(o.Options) > 0 {
				m.EffortOpts = choices(o)
			}
		case "mode":
			m.Mode = o.CurrentValue
			if len(o.Options) > 0 {
				m.ModeOpts = choices(o)
			}
		}
	}
}

// plusAction runs one item of the composer's + menu.
func (a *App) plusAction(act string) {
	debugf("plus: %s", act)
	a.mu.Lock()
	a.plusOpen = false
	a.mu.Unlock()
	switch act {
	case "attach":
		go a.pickFiles()
	case "commands":
		a.insertText("/")
	case "context":
		a.insertText("@")
	case "shell":
		a.insertText("!")
	}
}

// insertText inserts text at the caret unless a modal dock is open.
const maxUndoSteps = 100

// pushUndoLocked records the current draft as one undo step.
// Caller holds a.mu and is about to mutate the draft.
func (a *App) pushUndoLocked() {
	cur := draftState{text: a.model.Draft, cursor: a.model.Cursor}
	if n := len(a.undoStack); n > 0 && a.undoStack[n-1] == cur {
		return
	}
	a.undoStack = append(a.undoStack, cur)
	if len(a.undoStack) > maxUndoSteps {
		a.undoStack = a.undoStack[len(a.undoStack)-maxUndoSteps:]
	}
}

func (a *App) insertText(s string) {
	a.mu.Lock()
	if a.frontQuestionLocked() != nil || a.picker != nil {
		a.mu.Unlock()
		return
	}
	a.pushUndoLocked()
	a.model.Insert(s)
	a.mu.Unlock()
	a.renderDraft()
}

func (a *App) applyConfig(opts []acp.ConfigOption) {
	a.sessionConfig = true
	applyConfigTo(&a.model, opts)
	a.refreshContextSizeLocked()
}

// rebuildEffortLocked re-derives the effort choices for the current
// model from the session-less catalog. Caller holds mu.
func (a *App) rebuildEffortLocked() {
	opt, ok := effortOption(a.catalogModels, a.model.Model)
	if !ok {
		a.model.EffortOpts = nil
		a.model.Effort = ""
		return
	}
	a.model.EffortOpts = optionChoices(opt)
	a.model.Effort = opt.CurrentValue
}

// effortChoicesFor rebuilds the effort choices for the current
// model, preserving a still-valid current effort. Caller holds mu.
func (a *App) effortChoicesFor() {
	opt, ok := effortOption(a.catalogModels, a.model.Model)
	if !ok {
		return
	}
	a.model.EffortOpts = optionChoices(opt)
	if a.model.Effort == "" {
		a.model.Effort = opt.CurrentValue
		return
	}
	for _, o := range a.model.EffortOpts {
		if o.Value == a.model.Effort {
			return
		}
	}
	a.model.Effort = opt.CurrentValue
}

// applyCatalog folds a catalog snapshot into the composer: option
// lists always populate; current values come from the catalog only
// until a session's own config lands (session always wins).
func (a *App) applyCatalog(cat *catalogData) {
	opts := cat.configOptions()
	var catalogSkills []skillEntry
	for _, s := range cat.Skills {
		if s.ID != "" && s.Path != "" {
			catalogSkills = append(catalogSkills, skillEntry{ID: s.ID, Desc: s.Description, Path: s.Path})
		}
	}
	a.mu.Lock()
	a.catalogDone = true
	a.catalogModels = cat.Models
	if len(cat.Providers) > 0 {
		a.providerNames = make(map[string]string, len(cat.Providers))
		for _, p := range cat.Providers {
			a.providerNames[p.ID] = p.Name
		}
	}
	a.model.Skills = mergeSkills(a.model.Skills, catalogSkills)
	if names := mergeCommandNames(cat.Commands); len(names) > 0 {
		a.model.Commands = names
	}
	for _, o := range opts {
		switch o.ID {
		case "model":
			if len(o.Options) > 0 {
				a.model.ModelOpts = optionChoices(o)
			}
		case "mode":
			if len(o.Options) > 0 {
				a.model.ModeOpts = optionChoices(o)
			}
		}
	}
	if !a.sessionConfig {
		applyConfigTo(&a.model, opts)
		if a.pendingModel != "" {
			a.model.Model = a.pendingModel
			a.rebuildEffortLocked()
		}
		if a.pendingEffort != "" {
			a.model.Effort = a.pendingEffort
		}
		if a.pendingMode != "" {
			a.model.Mode = a.pendingMode
		}
	} else {
		a.effortChoicesFor()
	}
	a.refreshContextSizeLocked()
	a.mu.Unlock()
	a.render()
}

// loadCatalog fills model/mode/effort options without creating a
// session. In service mode it reads the joined service directly;
// the ephemeral private serve runs only on the ACP fallback path.
func (a *App) loadCatalog() {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if a.booted != nil {
		select {
		case <-a.booted:
		case <-ctx.Done():
			return
		}
	}
	a.mu.Lock()
	done := a.catalogDone
	a.mu.Unlock()
	if done {
		return
	}
	var cat *catalogData
	var err error
	if a.svcMode && a.svc != nil {
		cat, err = fetchCatalogSvc(ctx, a.svc, a.cwd)
	} else if a.opts.OpencodeBin != "" {
		cat, err = fetchCatalog(ctx, a.opts.OpencodeBin, a.cwd)
	} else {
		return
	}
	if err != nil {
		debugf("catalog: %v", err)
		return
	}
	a.applyCatalog(cat)
}

// reloadCatalogSoon debounces catalog refreshes after a server catalog
// event; the fetch runs off the event goroutine.
func (a *App) reloadCatalogSoon() {
	a.mu.Lock()
	if a.catalogReload {
		a.mu.Unlock()
		return
	}
	a.catalogReload = true
	a.catalogDone = false
	a.mu.Unlock()
	time.AfterFunc(time.Second, func() {
		a.mu.Lock()
		a.catalogReload = false
		a.mu.Unlock()
		go a.loadCatalog()
	})
}

func (a *App) onReverse(method string, params json.RawMessage) (any, error) {
	debugf("reverse: %s %s", method, truncate(string(params), 240))
	switch method {
	case "session/request_permission":
		var req struct {
			ToolCall struct {
				ToolCallID string `json:"toolCallId"`
				Title      string `json:"title"`
			} `json:"toolCall"`
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
				Name     string `json:"name"`
			} `json:"options"`
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return acp.PermissionCancelled(), nil
		}
		if a.opts.Launch.Auto {
			for _, o := range req.Options {
				if o.Kind == "allow_once" || o.Kind == "allow_always" {
					a.notice("auto-approved: " + req.ToolCall.Title)
					return acp.PermissionSelected(o.OptionID), nil
				}
			}
			return acp.PermissionCancelled(), nil
		}
		ap := &pendingApproval{
			toolCallID: req.ToolCall.ToolCallID,
			answer:     make(chan approvalAnswer, 1),
		}
		for _, o := range req.Options {
			ap.options = append(ap.options, ApprovalOption{ID: o.OptionID, Kind: o.Kind, Name: o.Name})
		}
		a.mu.Lock()
		a.approvals = append(a.approvals, ap)
		tool := a.findToolLocked(req.ToolCall.ToolCallID)
		if tool == nil {
			tool = &Tool{ID: req.ToolCall.ToolCallID, Title: req.ToolCall.Title, Status: "pending"}
			a.model.Entries = append(a.model.Entries, Entry{Kind: EntryTool, ID: req.ToolCall.ToolCallID, Tool: tool})
		}
		a.model.touchEntries()
		if tool.Title == "" {
			tool.Title = req.ToolCall.Title
		}
		tool.Awaiting = true
		tool.AskOptions = ap.options
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		ans := <-ap.answer
		if ans.cancelled || ans.optionID == "" {
			return acp.PermissionCancelled(), nil
		}
		return acp.PermissionSelected(ans.optionID), nil
	case "elicitation/create":
		var req struct {
			Message         string `json:"message"`
			RequestedSchema struct {
				Properties map[string]struct {
					Title       string   `json:"title"`
					Description string   `json:"description"`
					Enum        []string `json:"enum"`
					Type        string   `json:"type"`
					OneOf       []struct {
						Const       string `json:"const"`
						Title       string `json:"title"`
						Description string `json:"description"`
					} `json:"oneOf"`
				} `json:"properties"`
			} `json:"requestedSchema"`
		}
		_ = json.Unmarshal(params, &req)
		pq := &pendingQuestion{
			message: req.Message,
			answers: map[string]any{},
			other:   map[string]string{},
			answer:  make(chan questionAnswer, 1),
		}
		props := req.RequestedSchema.Properties
		for key, spec := range props {
			if strings.HasSuffix(key, "_custom") {
				continue
			}
			item := QuestionPrompt{
				ID:          key,
				Prompt:      spec.Title,
				Description: spec.Description,
				HasOther:    props[key+"_custom"].Type != "",
			}
			if item.Prompt == "" {
				item.Prompt = key
			}
			for _, o := range spec.OneOf {
				item.Choices = append(item.Choices, Choice{Value: o.Const, Label: o.Title, Detail: o.Description})
			}
			for _, v := range spec.Enum {
				item.Choices = append(item.Choices, Choice{Value: v, Label: v})
			}
			pq.items = append(pq.items, item)
		}
		if a.opts.Launch.Auto {
			content := map[string]any{}
			for _, item := range pq.items {
				if len(item.Choices) > 0 {
					content[item.ID] = item.Choices[0].Value
				}
			}
			return acp.ElicitationAccept(content), nil
		}
		a.mu.Lock()
		a.questions = append(a.questions, pq)
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		ans := <-pq.answer
		a.mu.Lock()
		for i, q := range a.questions {
			if q == pq {
				a.questions = append(a.questions[:i], a.questions[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		if ans.declined {
			return acp.ElicitationDecline(), nil
		}
		return acp.ElicitationAccept(ans.content), nil
	case "fs/read_text_file":
		var req struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(params, &req)
		if !a.allowed(req.Path) {
			return nil, errors.New("outside workspace")
		}
		info, err := os.Stat(req.Path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("not a regular file")
		}
		if info.Size() > maxReverseFile {
			return nil, errors.New("file too large")
		}
		data, err := os.ReadFile(req.Path)
		if err != nil {
			return nil, err
		}
		return map[string]any{"content": string(data)}, nil
	case "fs/write_text_file":
		var req struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(params, &req)
		if !a.allowed(req.Path) {
			return nil, errors.New("outside workspace")
		}
		if len(req.Content) > maxReverseFile {
			return nil, errors.New("file too large")
		}
		if info, err := os.Lstat(req.Path); err == nil && !info.Mode().IsRegular() {
			return nil, errors.New("not a regular file")
		}
		if err := os.MkdirAll(filepath.Dir(req.Path), 0o755); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(req.Path, []byte(req.Content), 0o644)
	}
	return nil, acp.ErrMethodNotFound
}

// maxReverseFile caps a reverse fs read.
const maxReverseFile = 16 << 20

// resolvePath canonicalizes path even when its tail does not exist yet:
// the deepest existing ancestor is symlink-resolved and the rest
// re-appended, so a symlinked parent cannot smuggle a path out.
func resolvePath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	rest := ""
	cur := abs
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// sandboxRoots is the launch directory plus the pane's live one (/cd).
func (a *App) sandboxRoots() []string {
	var roots []string
	if a.opts.SandboxRoots != nil {
		roots = a.opts.SandboxRoots()
	}
	if cwd := a.workDir(); cwd != "" && !slices.Contains(roots, cwd) {
		roots = append(roots, cwd)
	}
	return roots
}

func (a *App) allowed(path string) bool {
	resolved := resolvePath(path)
	for _, root := range a.sandboxRoots() {
		if rel, err := filepath.Rel(resolvePath(root), resolved); err == nil && rel != ".." && !filepath.IsAbs(rel) && !hasDotDot(rel) {
			return true
		}
	}
	return false
}

func (a *App) notice(text string) {
	a.mu.Lock()
	a.model.AddNotice(text)
	a.mu.Unlock()
	a.render()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func hasDotDot(rel string) bool {
	for _, part := range filepath.SplitList(rel) {
		if part == ".." {
			return true
		}
	}
	for _, part := range splitPath(rel) {
		if part == ".." {
			return true
		}
	}
	return false
}

func splitPath(p string) []string {
	var out []string
	for p != "" && p != "." {
		dir, file := filepath.Split(p)
		if file != "" {
			out = append(out, file)
		}
		p = filepath.Clean(dir)
	}
	return out
}

func (a *App) closePopups() {
	changed := false
	if a.modelPicker != nil {
		a.closeModelPicker()
		changed = true
	}
	a.mu.Lock()
	shellDetail := a.shellDetail
	a.mu.Unlock()
	if shellDetail != "" {
		a.closeShellDetail()
		changed = true
	}
	a.mu.Lock()
	if a.plusOpen || a.modeOpen || a.shellsOpen {
		changed = true
	}
	a.plusOpen, a.modeOpen, a.shellsOpen = false, false, false
	a.mu.Unlock()
	if changed {
		a.render()
	}
}

// focusEditor answers a field click's focus event with the focus op,
// unless a picker or the child drill-in owns the keys.
// toggleThought flips one thought's disclosure and redraws it.
func (a *App) toggleThought(key string) {
	a.mu.Lock()
	if a.thoughtOpen == nil {
		a.thoughtOpen = map[string]bool{}
	}
	a.thoughtOpen[key] = !a.thoughtOpen[key]
	a.model.touchEntries()
	a.mu.Unlock()
	a.render()
}

func (a *App) focusEditor(id string) {
	if id == "" {
		return
	}
	a.mu.Lock()
	blocked := a.picker != nil || a.modelPicker != nil || a.viewingChild != ""
	sf := a.surface
	a.mu.Unlock()
	if blocked || sf == nil || sf.Closed() {
		return
	}
	_ = sf.Focus(id)
}

func (a *App) handle(input tern.Input) error {
	switch ev := input.(type) {
	case tern.Key:
		return a.onKey(ev)
	case *tern.Send:
		if a.hasPicker() || a.hasModelPicker() {
			return nil
		}
		a.mu.Lock()
		a.model.SetDraft(ev.Text)
		a.mu.Unlock()
		return a.submit()
	case *tern.Edit:
		resync := false
		a.mu.Lock()
		if pq := a.frontQuestionLocked(); pq != nil && strings.HasSuffix(ev.ID, ".other") {
			key := otherItemID(pq.items, ev.ID)
			if pq.other == nil {
				pq.other = map[string]string{}
			}
			cur := pq.other[key]
			if ev.Len == utf16Len(cur) {
				next := spliceUTF16(cur, ev.From, ev.To, ev.Text)
				if next != cur {
					if pq.otherUndo == nil {
						pq.otherUndo = map[string][]string{}
					}
					pq.otherUndo[key] = append(pq.otherUndo[key], cur)
					pq.other[key] = next
				}
			}
		} else if (a.picker != nil || a.modelPicker != nil) && (ev.ID == composerID || strings.HasSuffix(ev.ID, "."+composerID)) {
			// Keys belong to the open picker's search, not the draft.
		} else if ev.Len == utf16Len(a.model.Draft) {
			next := spliceUTF16(a.model.Draft, ev.From, ev.To, ev.Text)
			if next != a.model.Draft {
				a.pushUndoLocked()
			}
			a.model.Draft = next
			a.model.Cursor = runeIndexAtUTF16(next, ev.Cursor)
		} else if c, _, shown := completionShown(&a.model, handlers{compDismiss: a.compDismiss}); shown {
			// The editor shows the token-spliced text (D40), so map the
			// edit's display range back onto the draft.
			display, _ := editorDisplay(&a.model, handlers{compDismiss: a.compDismiss})
			if ev.Len == utf16Len(display) && !(ev.From < c.from && ev.To > c.from) {
				hidden := c.to - c.from
				from, to := ev.From, ev.To
				shifted := from >= c.from
				if shifted {
					from += hidden
					to += hidden
				}
				next := spliceUTF16(a.model.Draft, from, to, ev.Text)
				if next != a.model.Draft {
					a.pushUndoLocked()
				}
				a.model.Draft = next
				cursor := ev.Cursor
				if cursor > c.from {
					cursor += hidden
				}
				a.model.Cursor = runeIndexAtUTF16(next, cursor)
			} else {
				resync = true
			}
		} else {
			// The frontend edited text we no longer hold: its buffer
			// and ours have parted, so take the model's text back.
			resync = true
		}
		if resync {
			a.fastDirty = true
		}
		a.mu.Unlock()
		if resync {
			a.render()
		} else {
			a.renderDraft()
		}
	case *tern.Undo:
		a.mu.Lock()
		if pq := a.frontQuestionLocked(); pq != nil && strings.HasSuffix(ev.ID, ".other") {
			key := otherItemID(pq.items, ev.ID)
			if stack := pq.otherUndo[key]; len(stack) > 0 {
				pq.other[key] = stack[len(stack)-1]
				pq.otherUndo[key] = stack[:len(stack)-1]
			}
		} else if n := len(a.undoStack); n > 0 {
			prev := a.undoStack[n-1]
			a.undoStack = a.undoStack[:n-1]
			a.model.Draft = prev.text
			a.model.Cursor = clamp(prev.cursor, 0, len(a.model.Runes()))
		}
		a.mu.Unlock()
		a.renderDraft()
	case *tern.Focus:
		debugf("focus: %q", ev.ID)
		if ev.ID == composerID || strings.HasSuffix(ev.ID, "."+composerID) {
			a.mu.Lock()
			if a.plusOpen {
				a.plusOpen = false
				a.mu.Unlock()
				a.render()
			} else {
				a.mu.Unlock()
			}
		}
		a.focusEditor(ev.ID)
		return nil
	case *tern.Checkout:
		debugf("checkout: shown=%v", ev.Shown)
		a.mu.Lock()
		a.checkoutShown = ev.Shown
		a.mu.Unlock()
		return nil
	case *tern.Action:
		debugf("action: act=%q item=%q value=%v id=%q", ev.Act, ev.Item, ev.Value, ev.ID)
		if ev.Act == "scope" {
			if id, ok := ev.Value.(string); ok {
				a.modelSelect(id)
			}
		}
		if ev.Act == "close" {
			a.closePopups()
		}
		switch {
		case strings.HasSuffix(ev.ID, "model-picker"):
			if ev.Act == "level" {
				if v, ok := ev.Value.(string); ok {
					a.setModelEffort(v)
				}
			}
		case strings.HasSuffix(ev.ID, "omp.composer.effort"):
			a.openModelPicker()
		case strings.HasSuffix(ev.ID, "omp.composer.mode"):
			a.mu.Lock()
			a.modeOpen = false
			a.mu.Unlock()
			a.setModeArg(ev.Act)
		case strings.HasSuffix(ev.ID, "bar-plus"):
			a.mu.Lock()
			a.plusOpen = false
			a.mu.Unlock()
			a.plusAction(ev.Act)
		case strings.HasSuffix(ev.ID, "omp.composer.shells"):
			a.mu.Lock()
			a.shellsOpen = false
			a.mu.Unlock()
			if ev.Act != "" {
				a.openShellDetail(ev.Act)
			}
		}
		return nil
	case *tern.Toggle:
		debugf("toggle: id=%q open=%v item=%q", ev.ID, ev.Open, ev.Item)
		a.mu.Lock()
		changed := false
		switch {
		case strings.HasSuffix(ev.ID, "omp.composer.mode"):
			if a.modeOpen != ev.Open {
				a.modeOpen = ev.Open
				changed = true
			}
			if ev.Open {
				a.plusOpen = false
				if a.modeActive == "" {
					a.modeActive = a.model.Mode
				}
			}
		case strings.HasSuffix(ev.ID, "bar-plus"):
			if a.plusOpen != ev.Open {
				a.plusOpen = ev.Open
				changed = true
			}
			if ev.Open {
				a.modeOpen = false
				if a.plusActive == "" {
					a.plusActive = "attach"
				}
			}
		case strings.HasSuffix(ev.ID, "omp.composer.shells"):
			if a.shellsOpen != ev.Open {
				a.shellsOpen = ev.Open
				changed = true
			}
			if ev.Open {
				a.modeOpen = false
				a.plusOpen = false
				a.settleShellMenuLocked()
			}
		}
		a.mu.Unlock()
		if changed {
			a.render()
		}
		return nil
	case *tern.Features:
		debugf("features: %v", ev.Features)
		a.render()
		return nil
	case *tern.ErrorEvent:
		debugf("surface error: sheet=%q msg=%q", ev.Sheet, ev.Msg)
		return nil
	case *tern.Gone:
		a.reportClearResume()
		a.cancelApprovals()
		a.cancelQuestions()
		return tern.ErrStop
	}
	return nil
}

// compSelect records a pointer selection in the completion picker.
func (a *App) compSelect(id string) {
	a.mu.Lock()
	a.compSel = id
	a.mu.Unlock()
	a.render()
}

// handleCompletionKey drives the completion picker while it is
// open: arrows move, Enter/Tab accept, Escape dismisses until the
// token changes. Other keys fall through to the editor.
func (a *App) handleCompletionKey(name string) bool {
	if name != "up" && name != "down" && name != "enter" && name != "tab" && name != "escape" {
		return false
	}
	a.mu.Lock()
	c, ok := activeCompletion(&a.model)
	if !ok || (a.compDismiss != "" && a.compDismiss == c.dismissKey()) {
		a.mu.Unlock()
		return false
	}
	items := completionItems(&a.model, c)
	if len(items) == 0 {
		a.mu.Unlock()
		return false
	}
	sel := completionSelected(a.compSel, items)
	kind := c.kind
	switch name {
	case "escape":
		a.compDismiss = c.dismissKey()
		a.mu.Unlock()
		a.render()
		return true
	case "up", "down":
		idx := 0
		for i, it := range items {
			if it.ID == sel {
				idx = i
				break
			}
		}
		if name == "up" {
			idx--
			if idx < 0 {
				idx = len(items) - 1
			}
		} else {
			idx = (idx + 1) % len(items)
		}
		a.compSel = items[idx].ID
		a.mu.Unlock()
		a.render()
		return true
	default: // enter, tab
		a.mu.Unlock()
		if kind == "command" {
			a.pickCommand(sel)
		} else {
			a.pickFile(sel)
		}
		return true
	}
}

func (a *App) onKey(k tern.Key) error {
	a.mu.Lock()
	text := k.Text
	ctrl := k.Ctrl
	shift := k.Shift
	alt := k.Alt
	meta := k.Meta
	name := k.Name
	a.mu.Unlock()
	debugf("key: name=%q ctrl=%v shift=%v text=%q", name, ctrl, shift, text)

	a.mu.Lock()
	viewing := a.viewingChild != ""
	detailing := a.detailToolID != "" || a.shellDetail != ""
	toolDetail := a.detailToolID != ""
	usageSheet := a.usageOpen
	a.mu.Unlock()
	if usageSheet && !detailing {
		if name == "escape" {
			a.closeUsage()
		}
		return nil
	}
	if detailing {
		if name == "escape" {
			if toolDetail {
				a.closeToolDetail()
			} else {
				a.closeShellDetail()
			}
		}
		return nil
	}
	if viewing {
		if name == "escape" {
			a.closeChild()
		}
		return nil
	}

	if a.hasApprovals() {
		switch name {
		case "y", "enter":
			a.frontApproval("allow", "once")
		case "a":
			a.frontApproval("always", "always")
		case "n", "escape":
			a.frontApproval("deny", "")
		}
		return nil
	}

	if a.anyMenuOpen() {
		if kind := a.activeMenuKindLocked(); kind == "plus" && !ctrl && len(name) == 1 && name[0] >= '1' && name[0] <= '9' {
			ids := a.menuItemIDsLocked("plus")
			if idx := int(name[0] - '1'); idx < len(ids) {
				a.mu.Lock()
				a.plusOpen = false
				a.mu.Unlock()
				a.plusAction(ids[idx])
				return nil
			}
		}
		switch name {
		case "escape":
			a.closeMenus()
		case "up":
			a.menuMove(-1)
		case "down":
			a.menuMove(1)
		case "enter":
			a.menuActivate()
		}
		return nil
	}

	if a.hasModelPicker() {
		switch name {
		case "escape":
			a.closeModelPicker()
		case "up":
			a.modelMove(-1)
		case "down":
			a.modelMove(1)
		case "enter":
			a.modelActivate("")
		case "left":
			a.modelEffortMove(-1)
		case "right":
			a.modelEffortMove(1)
		case "tab":
		case "f":
			if ctrl {
				a.toggleFavoriteSelected()
			} else if text != "" {
				a.modelType(text, false)
			}
		case "backspace":
			a.modelType("", true)
		default:
			if text != "" && !ctrl {
				a.modelType(text, false)
			}
		}
		return nil
	}

	if a.hasPicker() {
		switch name {
		case "escape":
			a.closePicker()
		case "up":
			a.resumeMove(-1)
		case "down":
			a.resumeMove(1)
		case "enter":
			a.mu.Lock()
			var id string
			if a.picker != nil {
				id = effectiveResumeSelected(a.picker, filteredResumeItems(a.picker))
			}
			a.mu.Unlock()
			if id != "" {
				a.pickResume(id)
			}
		case "backspace":
			a.resumeType("", true)
		default:
			if text != "" && !ctrl {
				a.resumeType(text, false)
			}
		}
		return nil
	}

	if a.hasQuestion() {
		if n, err := strconv.Atoi(name); err == nil && n >= 1 && n <= 9 {
			a.questionPick(n - 1)
			return nil
		}
		switch name {
		case "enter":
			a.mu.Lock()
			pq := a.frontQuestionLocked()
			last := pq != nil && pq.step >= len(pq.items)-1
			a.mu.Unlock()
			if last {
				a.questionSubmit()
			} else {
				a.questionAction("next", "", nil)
			}
		case "escape":
			a.questionDecline()
		case "right", "tab":
			a.questionAction("next", "", nil)
		case "left":
			a.questionAction("back", "", nil)
		}
		return nil
	}

	if !ctrl && a.handleCompletionKey(name) {
		return nil
	}

	if alt && !ctrl {
		switch name {
		case "backspace":
			a.editDraft((*Model).DeleteWordBackward)
			return nil
		case "delete", "d":
			a.editDraft((*Model).DeleteWordForward)
			return nil
		case "left", "b":
			a.editDraft((*Model).WordLeft)
			return nil
		case "right", "f":
			a.editDraft((*Model).WordRight)
			return nil
		}
	}

	if ctrl {
		switch name {
		case "c":
			if a.isPrompting() {
				a.cancelPrompt()
				return nil
			}
			a.reportClearResume()
			return tern.ErrStop
		case "j":
			a.mu.Lock()
			a.pushUndoLocked()
			a.model.Insert("\n")
			a.mu.Unlock()
			a.renderDraft()
			return nil
		case "enter":
			return a.queueSubmit()
		case "v":
			go a.pasteClipboard()
		case "u":
			go a.stageClipboardImage()
			return nil
		case "backspace", "w":
			a.editDraft((*Model).DeleteWordBackward)
			return nil
		case "delete":
			a.editDraft((*Model).DeleteWordForward)
			return nil
		case "left":
			a.editDraft((*Model).WordLeft)
			return nil
		case "right":
			a.editDraft((*Model).WordRight)
			return nil
		case "home":
			a.editDraft(func(m *Model) { m.Cursor = 0 })
			return nil
		case "end":
			a.editDraft(func(m *Model) { m.Cursor = len(m.Runes()) })
			return nil
		}
		return nil
	}
	switch name {
	case "escape":
		a.mu.Lock()
		wasPlusOpen := a.plusOpen
		a.plusOpen = false
		a.mu.Unlock()
		if wasPlusOpen {
			a.render()
			return nil
		}
		if a.isPrompting() {
			a.cancelPrompt()
		}
		return nil
	case "enter":
		if shift || alt || meta {
			a.mu.Lock()
			a.pushUndoLocked()
			a.model.Insert("\n")
			a.mu.Unlock()
			a.renderDraft()
			return nil
		}
		return a.submit()
	case "backspace":
		a.mu.Lock()
		a.pushUndoLocked()
		a.model.Backspace()
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "delete":
		a.mu.Lock()
		a.pushUndoLocked()
		a.model.DeleteForward()
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "up":
		a.historyStep(-1)
		return nil
	case "down":
		a.historyStep(1)
		return nil
	case "left":
		a.mu.Lock()
		a.model.Move(-1)
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "right":
		a.mu.Lock()
		a.model.Move(1)
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "home":
		a.mu.Lock()
		a.model.Cursor = 0
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "end":
		a.mu.Lock()
		a.model.Move(len(a.model.Runes()))
		a.mu.Unlock()
		a.renderDraft()
		return nil
	case "tab":
		a.cycleMode()
		return nil
	}
	if text != "" {
		a.mu.Lock()
		a.plusOpen = false
		a.pushUndoLocked()
		a.model.Insert(text)
		a.mu.Unlock()
		a.renderDraft()
	}
	return nil
}

// editDraft applies one composer edit as an undoable step and redraws.
func (a *App) editDraft(f func(m *Model)) {
	a.mu.Lock()
	a.pushUndoLocked()
	f(&a.model)
	a.mu.Unlock()
	a.renderDraft()
}

// turnGen is the generation of the prompt now running.
func (a *App) turnGen() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.turnSeq
}

func (a *App) isPrompting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prompting
}

func (a *App) cancelPrompt() {
	a.mu.Lock()
	for i := len(a.model.Entries) - 1; i >= 0; i-- {
		e := &a.model.Entries[i]
		if e.Kind == EntryReply && e.Streaming {
			e.Interrupted = true
			a.model.touchEntries()
			break
		}
	}
	a.mu.Unlock()
	a.render()
	if a.svcMode {
		sid := a.getSession()
		if sid == "" || a.svc == nil {
			return
		}
		svc := a.svc
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = svc.Interrupt(ctx, sid)
		}()
		return
	}
	client := a.getClient()
	if sid := a.getSession(); client != nil && sid != "" {
		_ = client.Cancel(sid)
	}
}

// nextMode cycles through the known mode choices.
func nextMode(current string, opts []configChoice) string {
	if len(opts) == 0 {
		return current
	}
	for i, o := range opts {
		if o.Value == current {
			return opts[(i+1)%len(opts)].Value
		}
	}
	return opts[0].Value
}

func (a *App) cycleMode() {
	sid := a.getSession()
	a.mu.Lock()
	next := nextMode(a.model.Mode, a.model.ModeOpts)
	if sid == "" {
		a.model.Mode = next
		a.pendingMode = next
		a.mu.Unlock()
		a.render()
		return
	}
	if a.modeCycling {
		a.mu.Unlock()
		return
	}
	a.modeCycling = true
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.modeCycling = false
			a.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if a.svcMode {
			if a.svc == nil {
				return
			}
			if err := a.svc.SetAgent(ctx, sid, next); err != nil {
				return
			}
		} else {
			client := a.getClient()
			if client == nil {
				return
			}
			if err := client.SetMode(ctx, sid, next); err != nil {
				return
			}
		}
		a.mu.Lock()
		a.model.Mode = next
		a.pendingMode = ""
		a.mu.Unlock()
		a.render()
	}()
}

func (a *App) submit() error {
	return a.submitTurn(true)
}

func (a *App) queueSubmit() error {
	return a.submitTurn(false)
}

func (a *App) submitTurn(interrupt bool) error {
	a.mu.Lock()
	a.plusOpen = false
	text := a.model.Draft
	if text == "" {
		a.mu.Unlock()
		return nil
	}
	name, args, local := parseCommand(text)
	cmdName, cmdArgs, isCmd := a.serverCommand(text)
	if !local {
		a.recordHistoryLocked(text)
	}
	if !local && a.prompting {
		a.pushUndoLocked()
		a.model.SetDraft("")
		a.mu.Unlock()
		blocks, atts := a.collectAttachments(text)
		if !isCmd {
			blocks = append(blocks, acp.TextBlock(text))
		}
		a.mu.Lock()
		if a.prompting {
			a.queueSeq++
			q := queuedPrompt{text: text, blocks: blocks, atts: atts, command: cmdName, args: cmdArgs, entryID: fmt.Sprintf("queued-%d", a.queueSeq)}
			a.queue = append(a.queue, q)
			a.model.AddQueuedUser(text, atts, q.entryID)
			a.mu.Unlock()
			a.render()
			if interrupt {
				a.cancelPrompt()
			}
			return nil
		}
		a.model.AddUser(text, atts)
		a.model.Working = true
		a.prompting = true
		a.mu.Unlock()
		a.reportComputed()
		a.render()
		if isCmd {
			go a.runCommandSvc(cmdName, cmdArgs, blocks)
		} else {
			go a.runPrompt(blocks)
		}
		return nil
	}
	if !local && !a.sendable {
		a.mu.Unlock()
		return nil
	}
	if local {
		prompting := a.prompting
		if (name == "clear" || name == "new") && prompting {
			a.mu.Unlock()
			a.notice("/" + name + ": wait for the current turn to finish")
			return nil
		}
		a.pushUndoLocked()
		a.model.SetDraft("")
		a.mu.Unlock()
		return a.runLocal(name, args)
	}
	a.pushUndoLocked()
	a.model.SetDraft("")
	a.mu.Unlock()
	blocks, atts := a.collectAttachments(text)
	if !isCmd {
		blocks = append(blocks, acp.TextBlock(text))
	}
	a.mu.Lock()
	a.model.AddUser(text, atts)
	a.model.Working = true
	a.prompting = true
	a.turnSeq++
	a.mu.Unlock()
	a.reportComputed()
	a.render()
	if isCmd {
		go a.runCommandSvc(cmdName, cmdArgs, blocks)
	} else {
		go a.runPrompt(blocks)
	}
	return nil
}

// waitClient returns the live client, waiting out the initial start.
func (a *App) waitClient() (*acp.Client, error) {
	if c := a.getClient(); c != nil {
		return c, nil
	}
	select {
	case c := <-a.started:
		select {
		case a.started <- c:
		default:
		}
		if live := a.getClient(); live != nil {
			return live, nil
		}
		return c, nil
	case err := <-a.startErr:
		select {
		case a.startErr <- err:
		default:
		}
		return nil, err
	case <-time.After(30 * time.Second):
		return nil, errors.New("ACP start timed out")
	}
}

// convertPromptBlocks splits ACP-style prompt blocks into the
// service prompt shape: text, inline/URI files, native skills.
func convertPromptBlocks(blocks []acp.Block, skills []skillEntry) (string, []opserver.PromptFile, []string) {
	var (
		text      string
		files     []opserver.PromptFile
		skillIDs  []string
		seenSkill = map[string]bool{}
	)
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			text = blk.Text
		case "image":
			files = append(files, opserver.PromptFile{Data: blk.Data, Mime: blk.MimeType, Name: blk.Name, MentionText: blk.Mention})
		case "resource":
			if blk.Resource == nil {
				continue
			}
			uri := blk.Resource.URI
			matched := false
			if blk.Resource.MimeType == "text/markdown" {
				if path, err := fileURIToPath(uri); err == nil {
					for _, sk := range skills {
						if sk.Path == path && !seenSkill[sk.ID] {
							seenSkill[sk.ID] = true
							skillIDs = append(skillIDs, sk.ID)
							matched = true
							break
						}
					}
				}
			}
			if !matched {
				pf := opserver.PromptFile{URI: uri, Name: blk.Name, MentionText: blk.Mention}
				if blk.Resource.Text != "" && blk.Resource.MimeType != "" {
					pf.Data = base64.StdEncoding.EncodeToString([]byte(blk.Resource.Text))
					pf.Mime = blk.Resource.MimeType
					pf.URI = ""
				}
				files = append(files, pf)
			}
		}
	}
	return text, files, skillIDs
}

func (a *App) runCommandSvc(name, args string, blocks []acp.Block) {
	if !a.svcMode {
		a.runPrompt(append(blocks, acp.TextBlock("/"+name+" "+args)))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sid, err := a.ensureSession(ctx, nil)
	if err != nil {
		cancel()
		a.finishPrompt("session error: " + err.Error())
		return
	}
	_, files, skills := convertPromptBlocks(blocks, a.skillsCopy())
	debugf("command: service send %s %d files %d skills", name, len(files), len(skills))
	if err := a.svc.Command(ctx, sid, name, args, files, skills); err != nil {
		cancel()
		a.finishPrompt("command error: " + err.Error())
		return
	}
	go func() {
		defer cancel()
		a.watchPromptDone(ctx, sid)
	}()
}

func (a *App) runPromptSvc(blocks []acp.Block) {
	ctx, cancel := context.WithCancel(context.Background())
	sid, err := a.ensureSession(ctx, nil)
	if err != nil {
		cancel()
		a.finishPrompt("session error: " + err.Error())
		return
	}
	text, files, skills := convertPromptBlocks(blocks, a.skillsCopy())
	debugf("prompt: service send %d files %d skills", len(files), len(skills))
	if err := a.svc.Prompt(ctx, sid, text, files, skills); err != nil {
		cancel()
		a.finishPrompt("prompt error: " + err.Error())
		return
	}
	go func() {
		defer cancel()
		a.watchPromptDone(ctx, sid)
	}()
}

// watchChildSessions reconciles ChildRunning flags against live
// session statuses while any subagent child is still running. A
// subagent tool completes in the parent as soon as its child is
// backgrounded (metadata status "running"); the child session
// keeps working after that, which is what the tray must show.
func (a *App) watchChildSessions(ctx context.Context) {
	if a.svc == nil {
		return
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		a.mu.Lock()
		running := false
		for _, e := range a.model.Entries {
			if e.Kind == EntryTool && e.Tool != nil && e.Tool.ChildRunning {
				running = true
				break
			}
		}
		a.mu.Unlock()
		if !running {
			continue
		}
		ids := []string{}
		a.mu.Lock()
		for _, e := range a.model.Entries {
			if e.Kind == EntryTool && e.Tool != nil && e.Tool.ChildRunning && e.Tool.ChildID != "" {
				ids = append(ids, e.Tool.ChildID)
			}
		}
		a.mu.Unlock()
		idle := map[string]bool{}
		for _, id := range ids {
			if sess, err := a.svc.GetSession(ctx, id); err == nil && !sess.Busy() {
				idle[id] = true
			}
		}
		changed := false
		a.mu.Lock()
		for _, e := range a.model.Entries {
			if e.Kind == EntryTool && e.Tool != nil && e.Tool.ChildRunning && idle[e.Tool.ChildID] {
				e.Tool.ChildRunning = false
				changed = true
			}
		}
		a.mu.Unlock()
		if changed {
			a.render()
		}
	}
}

// watchPromptDone finishes a local turn if its completion event was
// missed (SSE drop): poll session status until not busy.
func (a *App) watchPromptDone(ctx context.Context, sid string) {
	gen := a.turnGen()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if a.turnGen() != gen || !a.isPrompting() {
			return
		}
		sess, err := a.svc.GetSession(ctx, sid)
		if err != nil {
			continue
		}
		if !sess.Busy() {
			a.mu.Lock()
			notice := a.svcUsageNoticeLocked()
			a.mu.Unlock()
			a.finishPrompt(notice)
			return
		}
	}
}

func (a *App) runPrompt(blocks []acp.Block) {
	if a.svcMode {
		a.runPromptSvc(blocks)
		return
	}
	client, err := a.waitClient()
	if err != nil {
		if err.Error() == "ACP start timed out" {
			a.finishPrompt(err.Error())
		} else {
			a.finishPrompt("ACP unavailable: " + err.Error())
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sid, err := a.ensureSession(ctx, client)
	if err != nil {
		a.finishPrompt("session error: " + err.Error())
		return
	}
	debugf("prompt: send %d blocks", len(blocks))
	res, err := client.Prompt(ctx, sid, blocks)
	debugf("prompt: result stop=%v err=%v", res != nil, err)
	if err != nil && ctx.Err() == nil {
		a.finishPrompt("prompt error: " + err.Error())
		return
	}
	msg := usageNotice(res)
	if res != nil && res.Usage != nil {
		u := res.Usage
		var tu opserver.TokenUsage
		tu.Input = int64(u.InputTokens)
		tu.Output = int64(u.OutputTokens)
		tu.Reasoning = int64(u.ThoughtTokens)
		tu.Cache.Read = int64(u.CachedReadTokens)
		a.mu.Lock()
		a.model.addStepTokens(tu, 0)
		a.mu.Unlock()
	}
	a.finishPrompt(msg)
}

// queuedPrompt is a prompt captured while a turn was running,
// sent when the current turn finishes.
type queuedPrompt struct {
	text    string
	blocks  []acp.Block
	atts    []entryAttachment
	command string
	args    string
	entryID string
}

// hasEntryID reports whether entries still holds the entry with id.
func hasEntryID(entries []Entry, id string) bool {
	if id == "" {
		return false
	}
	for i := range entries {
		if entries[i].ID == id {
			return true
		}
	}
	return false
}

// dequeuePrompt drops the queued prompt with the given entry id (pill
// click) and its already-shown transcript bubble.
func (a *App) dequeuePrompt(ref string) {
	a.mu.Lock()
	for i := range a.queue {
		if a.queue[i].entryID != ref {
			continue
		}
		a.queue = append(a.queue[:i], a.queue[i+1:]...)
		for j := range a.model.Entries {
			if ref != "" && a.model.Entries[j].ID == ref {
				a.model.Entries = append(a.model.Entries[:j], a.model.Entries[j+1:]...)
				a.model.touchEntries()
				break
			}
		}
		break
	}
	a.mu.Unlock()
	a.render()
}

func (a *App) finishPrompt(notice string) {
	a.mu.Lock()
	if !a.prompting {
		a.mu.Unlock()
		return
	}
	a.prompting = false
	a.model.Working = false
	a.model.FinishStreaming()
	if notice != "" {
		a.model.AddNotice(notice)
	}
	sid := a.getSession()
	a.mu.Unlock()
	if isErrorNotice(notice) {
		a.reportState("error", "", notice)
	} else {
		a.reportState("done", "", "")
		a.reportComputed()
	}
	a.render()
	a.refreshBaseline()
	go a.loadFiles()
	a.pumpQueue(sid)
}

// pumpQueue sends the next queued prompt once the session is idle. It
// runs off the event goroutine and never re-arms prompting until it
// actually sends, so a duplicate terminal event cannot drain two.
func (a *App) pumpQueue(sid string) {
	a.mu.Lock()
	if a.pumping || len(a.queue) == 0 || a.prompting {
		a.mu.Unlock()
		return
	}
	svc := a.svc
	a.pumping = true
	a.mu.Unlock()
	send := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(a.queue) == 0 || a.prompting {
			return false
		}
		q := a.queue[0]
		a.queue = a.queue[1:]
		if !hasEntryID(a.model.Entries, q.entryID) {
			a.model.AddUser(q.text, q.atts)
		}
		a.model.Working = true
		a.prompting = true
		a.turnSeq++
		go func() {
			if q.command != "" {
				a.runCommandSvc(q.command, q.args, q.blocks)
			} else {
				a.runPrompt(q.blocks)
			}
		}()
		return true
	}
	if sid == "" || svc == nil {
		sent := send()
		a.mu.Lock()
		a.pumping = false
		a.mu.Unlock()
		if sent {
			a.render()
		}
		return
	}
	go func() {
		defer func() {
			a.mu.Lock()
			a.pumping = false
			a.mu.Unlock()
		}()
		for i := 0; i < 20; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			sess, err := svc.GetSession(ctx, sid)
			cancel()
			if err != nil || !sess.Busy() {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if send() {
			a.render()
		}
	}()
}

// sessionDBPath locates OpenCode's session database file.
func sessionDBPath() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "opencode", "opencode.db")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

// dbSignature fingerprints the session DB and its WAL by size and
// mtime; any external client's writes move it. The private ACP
// server's in-memory session list does not (verified: updatedAt
// stays frozen across external writes), so the files are the signal
// and ACP load remains the reload channel.
func dbSignature() string {
	path := sessionDBPath()
	if path == "" {
		return ""
	}
	parts := make([]string, 0, 4)
	for _, p := range []string{path, path + "-wal"} {
		info, err := os.Stat(p)
		if err != nil {
			parts = append(parts, "-")
			continue
		}
		parts = append(parts, fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()))
	}
	return strings.Join(parts, "|")
}

// refreshBaseline re-reads the DB signature baseline in the
// background (after loads and local turns, whose own writes must not
// look like external changes). A short delay lets load-time writes
// land first.
func (a *App) refreshBaseline() {
	a.mu.Lock()
	svc := a.svcMode
	a.mu.Unlock()
	if svc {
		return
	}
	go func() {
		time.Sleep(800 * time.Millisecond)
		if sig := dbSignature(); sig != "" {
			a.mu.Lock()
			a.watchBaseline = sig
			a.mu.Unlock()
		}
	}()
}

// subscribeService mirrors the shared service server's SSE feed in
// ACP fallback mode: session events trigger an immediate
// merge-reload (the DB watch remains the fallback).
func (a *App) subscribeService(ctx context.Context) {
	svc, err := opserver.Discover()
	if err != nil {
		debugf("sse: no service: %v", err)
		return
	}
	client := svc.NewClient()
	if !client.Healthy(ctx) {
		debugf("sse: service at %s not answering", svc.URL)
		return
	}
	debugf("sse: subscribed %s pid=%d version=%s", svc.URL, svc.PID, svc.Version)
	a.subscribeEvents(ctx, client)
}

// subscribeEvents streams one server's feed into the model. In
// service mode events fold directly into entries; in ACP fallback
// mode they only trigger merge-reloads.
func (a *App) subscribeEvents(ctx context.Context, client *opserver.Client) {
	client.Subscribe(ctx, func(ev opserver.Event) {
		if debugFile != nil {
			debugf("sse: %s sid=%s", ev.Type, ev.SessionID())
		}
		if a.svcMode {
			if ev.Type == "server.connected" {
				// (Re)connect may have missed events: resync the
				// snapshot (idle-only, throttled, append-merge)
				// and release a turn whose completion was lost.
				a.connectionRestored()
				a.triggerWatchReload()
				a.resyncAfterReconnect()
				go a.refreshShells()
				return
			}
			if ev.Type == "client.error" {
				a.connectionLost()
				return
			}
			a.applyServiceEvent(ev)
			return
		}
		if ev.Type == "server.connected" {
			a.triggerWatchReload()
			return
		}
		if sid := ev.SessionID(); sid != "" && sid == a.getSession() {
			a.triggerWatchReload()
		}
	})
}

// connectionLost notes a dropped event stream once per outage.
func (a *App) connectionLost() {
	a.mu.Lock()
	if a.connLost {
		a.mu.Unlock()
		return
	}
	a.connLost = true
	a.model.AddNotice("OpenCode connection lost; reconnecting…")
	a.mu.Unlock()
	a.render()
}

// connectionRestored clears the outage note.
func (a *App) connectionRestored() {
	a.mu.Lock()
	lost := a.connLost
	a.connLost = false
	if lost {
		a.model.AddNotice("Reconnected.")
	}
	a.mu.Unlock()
	if lost {
		a.render()
	}
}

// resyncAfterReconnect resets per-turn notices and finishes a turn whose
// completion event was lost across an SSE gap, using the session record's
// own busy/idle stamps (never a record with neither).
func (a *App) resyncAfterReconnect() {
	a.mu.Lock()
	a.lastRetry = ""
	a.lastCompact = ""
	a.compactionBuf = ""
	prompting := a.prompting
	sid := a.getSession()
	a.mu.Unlock()
	if sid == "" || a.svc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		a.syncPendingRequests(ctx, sid)
		if !prompting {
			return
		}
		sess, err := a.svc.GetSession(ctx, sid)
		if err != nil || (sess.Time.Busy == 0 && sess.Time.Idle == 0) || sess.Busy() {
			return
		}
		a.mu.Lock()
		notice := a.svcUsageNoticeLocked()
		a.mu.Unlock()
		a.finishPrompt(notice)
	}()
}

// syncPendingRequests refetches permissions and forms the event stream
// may have dropped, adding the ones the surface does not know yet.
func (a *App) syncPendingRequests(ctx context.Context, sid string) {
	if perms, err := a.svc.ListPermissions(ctx, sid); err == nil {
		for _, raw := range perms {
			a.mu.Lock()
			a.applyPermissionAskedLocked(&a.model, raw)
			a.mu.Unlock()
		}
	}
	if forms, err := a.svc.ListForms(ctx, sid); err == nil {
		for _, raw := range forms {
			var f formInfo
			if json.Unmarshal(raw, &f) == nil {
				a.mu.Lock()
				a.applyFormInfoLocked(f)
				a.mu.Unlock()
			}
		}
	}
	a.reportComputed()
	a.render()
}

// triggerWatchReload reloads the attached session when idle,
// throttled, and never while a local turn, question, picker, or
// child drill-in owns the surface. Shared by the DB watch and SSE.
func (a *App) triggerWatchReload() {
	sid := a.getSession()
	if sid == "" || a.isPrompting() || a.hasPicker() || a.hasModelPicker() || a.hasQuestion() {
		return
	}
	a.mu.Lock()
	viewingChild := a.viewingChild != ""
	recent := time.Since(a.lastWatchLoad) < 6*time.Second
	a.mu.Unlock()
	if viewingChild || recent {
		return
	}
	a.mu.Lock()
	a.lastWatchLoad = time.Now()
	a.mu.Unlock()
	debugf("watch: reloading %s", sid)
	go a.loadSessionByID(sid)
}

// watchSession notices when the shared session DB moves under an
// idle pane (another client drove the session; ACP does not
// broadcast across server instances) and reloads through ACP.
// Idle-only, throttled, and never while a local turn, question, or
// picker owns the surface.
func (a *App) watchSession(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// Service mode folds SSE directly; the DB watch exists
		// only for the ACP fallback (private server hides writes).
		a.mu.Lock()
		svc := a.svcMode
		a.mu.Unlock()
		if svc {
			continue
		}
		sid := a.getSession()
		if sid == "" {
			continue
		}
		sig := dbSignature()
		if sig == "" {
			continue
		}
		a.mu.Lock()
		base := a.watchBaseline
		a.mu.Unlock()
		if base == "" {
			a.mu.Lock()
			a.watchBaseline = sig
			a.mu.Unlock()
			continue
		}
		if sig == base {
			continue
		}
		debugf("watch: session DB changed externally (sid %s)", sid)
		a.triggerWatchReload()
	}
}

func (a *App) render() {
	select {
	case a.renderCh <- struct{}{}:
	default:
	}
}

func (a *App) setTitle(title string) {
	a.writerMu.Lock()
	defer a.writerMu.Unlock()
	fmt.Fprintf(os.Stdout, "\x1b]0;%s\x1b\\", title)
}
