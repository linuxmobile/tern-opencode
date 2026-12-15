package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
)

func ternKeyDigit(d string) tern.Key { return tern.Key{Name: d, Text: d} }

func TestAtToken(t *testing.T) {
	cases := []struct {
		draft  string
		cursor int
		start  int
		query  string
		ok     bool
	}{
		{"hi @DOC", 7, 3, "DOC", true},
		{"hi @DOC file", 7, 3, "DOC", true},
		{"@x", 2, 0, "x", true},
		{"no at here", 10, 0, "", false},
		{"mail a@b", 8, 0, "", false},
		{"done @a.go ", 11, 0, "", false},
	}
	for _, tc := range cases {
		start, query, ok := atToken(tc.draft, tc.cursor)
		if start != tc.start || query != tc.query || ok != tc.ok {
			t.Errorf("atToken(%q,%d) = %d,%q,%v want %d,%q,%v", tc.draft, tc.cursor, start, query, ok, tc.start, tc.query, tc.ok)
		}
	}
}

func TestParseAtTokens(t *testing.T) {
	got := parseAtTokens("see @a.go and @docs/x.md, plus @missing.txt; mail x@y")
	want := []string{"a.go", "docs/x.md", "missing.txt"}
	if len(got) != len(want) {
		t.Fatalf("tokens = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens = %v want %v", got, want)
		}
	}
}

func TestFileCompletions(t *testing.T) {
	files := []string{"src/main.go", "docs/roadmap.md", "main_test.go"}
	got := fileCompletions("main", files)
	if len(got) != 2 || got[0] != "main_test.go" || got[1] != "src/main.go" {
		t.Fatalf("completions = %v", got)
	}
	if got := fileCompletions("road", files); len(got) != 1 || got[0] != "docs/roadmap.md" {
		t.Fatalf("road completions = %v", got)
	}
}

func TestPickFile(t *testing.T) {
	app := testApp()
	app.model.SetDraft("open @do")
	app.pickFile("docs/x.md")
	if app.model.Draft != "open @docs/x.md " {
		t.Fatalf("draft = %q", app.model.Draft)
	}
	if app.model.Cursor != len([]rune("open @docs/x.md ")) {
		t.Fatalf("cursor = %d", app.model.Cursor)
	}
}

func TestCollectAttachments(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), make([]byte, maxTextAttach+1), 0o644); err != nil {
		t.Fatal(err)
	}
	app := testApp()
	app.cwd = dir
	blocks, atts := app.collectAttachments("look @note.txt and @pic.png and @big.txt and @gone.txt and @../escape.txt")
	if len(blocks) != 2 || blocks[0].Type != "image" || blocks[1].Type != "resource" {
		t.Fatalf("blocks = %+v", blocks)
	}
	if blocks[1].Resource == nil || blocks[1].Resource.Text != "hello file" {
		t.Fatalf("resource block = %+v", blocks[1])
	}
	if len(atts) != 2 || atts[0].Name != "note.txt" {
		t.Fatalf("atts = %+v", atts)
	}
}

func TestCollectStagedImage(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.pending = []stagedAttachment{{Name: "clipboard.png", Mime: "image/png", Data: []byte{1, 2, 3}}}
	blocks, atts := app.collectAttachments("describe this")
	if len(blocks) != 1 || blocks[0].Type != "image" || len(atts) != 1 {
		t.Fatalf("blocks=%+v atts=%+v", blocks, atts)
	}
	if len(app.pending) != 0 {
		t.Fatal("pending not drained")
	}
}

func TestStageClipboardDataDistinctNames(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.model.SetDraft("describe")
	app.stageClipboardData([]byte{1, 2, 3})
	app.stageClipboardData([]byte{4, 5, 6})
	if len(app.pending) != 2 {
		t.Fatalf("pending = %+v", app.pending)
	}
	if app.pending[0].Name != "pasted-image-1.png" || app.pending[1].Name != "pasted-image-2.png" {
		t.Fatalf("names = %q, %q", app.pending[0].Name, app.pending[1].Name)
	}
	want := "describe @pasted-image-1.png @pasted-image-2.png "
	if app.model.Draft != want {
		t.Fatalf("draft = %q want %q", app.model.Draft, want)
	}
	blocks, atts := app.collectAttachments(app.model.Draft)
	if len(blocks) != 2 || blocks[0].Type != "image" || blocks[1].Type != "image" || len(atts) != 2 {
		t.Fatalf("blocks=%+v atts=%+v", blocks, atts)
	}
	if blocks[0].Name != "pasted-image-1.png" || blocks[0].Mention != "@pasted-image-1.png" {
		t.Fatalf("block0 = %+v", blocks[0])
	}
	if blocks[1].Name != "pasted-image-2.png" || blocks[1].Mention != "@pasted-image-2.png" {
		t.Fatalf("block1 = %+v", blocks[1])
	}
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice {
			t.Fatalf("unexpected notice entry: %+v", e)
		}
	}
}

func TestStageClipboardDataSkipsStagedName(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.pending = []stagedAttachment{{Name: "pasted-image-1.png", Mime: "image/png", Data: []byte{9}, Path: "/ws/pasted-image-1.png"}}
	app.stageClipboardData([]byte{1})
	if len(app.pending) != 2 || app.pending[1].Name != "pasted-image-2.png" {
		t.Fatalf("pending = %+v", app.pending)
	}
}

func TestUnstageClipboardStripsToken(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.stageClipboardData([]byte{1})
	app.stageClipboardData([]byte{2})
	app.unstage(1)
	if len(app.pending) != 1 || app.pending[0].Name != "pasted-image-1.png" {
		t.Fatalf("pending = %+v", app.pending)
	}
	if strings.Contains(app.model.Draft, "pasted-image-2") {
		t.Fatalf("draft still holds removed token: %q", app.model.Draft)
	}
	if !strings.Contains(app.model.Draft, "@pasted-image-1.png") {
		t.Fatalf("draft lost kept token: %q", app.model.Draft)
	}
	app.stageClipboardData([]byte{3})
	if len(app.pending) != 2 || app.pending[1].Name != "pasted-image-3.png" {
		t.Fatalf("pending after restage = %+v", app.pending)
	}
}

func TestStripDraftToken(t *testing.T) {
	cases := []struct {
		draft  string
		cursor int
		name   string
		want   string
		wcur   int
	}{
		{"hi @pasted-image-1.png there", 26, "pasted-image-1.png", "hi there", 6},
		{"@pasted-image-1.png ", 20, "pasted-image-1.png", "", 0},
		{"mail a@pasted-image-1.png", 25, "pasted-image-1.png", "mail a@pasted-image-1.png", 25},
		{"@pasted-image-11.png", 20, "pasted-image-1.png", "@pasted-image-11.png", 20},
	}
	for _, tc := range cases {
		got, cur := stripDraftToken(tc.draft, tc.cursor, tc.name)
		if got != tc.want || cur != tc.wcur {
			t.Errorf("stripDraftToken(%q,%d,%q) = %q,%d want %q,%d", tc.draft, tc.cursor, tc.name, got, cur, tc.want, tc.wcur)
		}
	}
}

func TestStagePickedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("# notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{0, 1, 2, 0}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), make([]byte, maxTextAttach+1), 0o644); err != nil {
		t.Fatal(err)
	}
	app := testApp()
	app.cwd = dir
	app.stagePickedFiles([]string{
		filepath.Join(dir, "pic.png"),
		filepath.Join(dir, "note.md"),
		filepath.Join(dir, "blob.bin"),
		filepath.Join(dir, "big.txt"),
		filepath.Join(dir, "missing.txt"),
		filepath.Join(dir, "pic.png"),
	})
	if len(app.pending) != 2 {
		t.Fatalf("pending = %+v", app.pending)
	}
	blocks, atts := app.collectAttachments("look")
	if len(blocks) != 2 || blocks[0].Type != "image" || blocks[1].Type != "resource" || blocks[1].Resource.Text != "# notes" {
		t.Fatalf("blocks = %+v atts = %+v", blocks, atts)
	}
}

func TestPickCompletionDigit(t *testing.T) {
	app := testApp()
	app.model.Commands = []string{"help", "usage"}
	app.model.SetDraft("/h")
	app.onKey(tern.Key{Name: "tab"})
	if app.model.Draft != "/help " {
		t.Fatalf("draft after tab command pick = %q", app.model.Draft)
	}
	app.model.Files = []string{"docs/roadmap.md", "main.go"}
	app.model.SetDraft("see @ma")
	app.onKey(tern.Key{Name: "tab"})
	if app.model.Draft != "see @main.go " {
		t.Fatalf("draft after tab file pick = %q", app.model.Draft)
	}
	app.plusOpen = true
	app.model.SetDraft("")
	app.onKey(ternKeyDigit("2"))
	if app.model.Draft != "/" || app.plusOpen {
		t.Fatalf("digit plus pick draft = %q plusOpen %v", app.model.Draft, app.plusOpen)
	}
	app.model.SetDraft("plain 1 text")
	app.onKey(ternKeyDigit("1"))
	if app.model.Draft != "plain 1 text1" {
		t.Fatalf("digit without completion = %q, want typed normally", app.model.Draft)
	}
}

func TestSkillCompletionAndAttach(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".agents", "skills", "material-3-expressive")
	if err := os.MkdirAll(filepath.Join(skillDir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: material-3-expressive\ndescription: Material 3 Expressive design rules\n---\n# Skill body\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "references", "color.md"), []byte("color"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []string{".agents/skills/material-3-expressive/SKILL.md", ".agents/skills/material-3-expressive/references/color.md", "main.go"}
	skills := scanSkills(files, dir)
	if len(skills) != 1 || skills[0].ID != "material-3-expressive" || skills[0].Desc != "Material 3 Expressive design rules" {
		t.Fatalf("skills = %+v", skills)
	}
	items := atCompletionItems("expressive", files, skills)
	if len(items) != 1 || items[0].Insert != "material-3-expressive" || items[0].Text != "@material-3-expressive" {
		t.Fatalf("items = %+v", items)
	}
	items = atCompletionItems("color", files, skills)
	for _, it := range items {
		if strings.Contains(it.Insert, "skills/") {
			t.Fatalf("skill-internal file leaked into completion: %+v", items)
		}
	}

	app := testApp()
	app.cwd = dir
	app.model.Skills = skills
	blocks, atts := app.collectAttachments("use @material-3-expressive here")
	if len(blocks) != 1 || blocks[0].Type != "resource" || !strings.Contains(blocks[0].Resource.Text, "# Skill body") {
		t.Fatalf("skill-by-name blocks = %+v", blocks)
	}
	if len(atts) != 1 || atts[0].Name != "material-3-expressive" || atts[0].Mime != "text/markdown" {
		t.Fatalf("skill atts = %+v", atts)
	}
	blocks, atts = app.collectAttachments("use @.agents/skills/material-3-expressive here")
	if len(blocks) != 1 || len(atts) != 1 || atts[0].Name != "material-3-expressive" {
		t.Fatalf("skill-by-dir blocks = %+v atts = %+v", blocks, atts)
	}
}

func TestMergeSkillsKeepsScanned(t *testing.T) {
	scanned := []skillEntry{{ID: "alpha", Path: "/ws/skills/alpha/SKILL.md"}, {ID: "beta", Desc: "scanned", Path: "/ws/skills/beta/SKILL.md"}}
	catalog := []skillEntry{{ID: "beta", Desc: "catalog", Path: "/cfg/skills/beta/SKILL.md"}}
	got := mergeSkills(scanned, catalog)
	if len(got) != 2 || got[0].ID != "beta" || got[0].Desc != "catalog" || got[1].ID != "alpha" {
		t.Fatalf("merged = %+v", got)
	}
	if got := mergeSkills(scanned, nil); len(got) != 2 {
		t.Fatalf("empty catalog merged = %+v", got)
	}
}

func TestFileURIToPath(t *testing.T) {
	got, err := fileURIToPath("file:///home/u/my%20file.png")
	if err != nil || got != "/home/u/my file.png" {
		t.Fatalf("fileURIToPath = %q,%v", got, err)
	}
	if _, err := fileURIToPath("https://example.com/x"); err == nil {
		t.Fatal("non-file URI accepted")
	}
}

func TestFindDialogToolAbsoluteFallback(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "faketool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "plainfile")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldDirs := dialogToolDirs
	dialogToolDirs = []string{dir}
	defer func() { dialogToolDirs = oldDirs }()
	t.Setenv("PATH", "")
	if got, ok := findDialogTool("faketool"); !ok || got != tool {
		t.Fatalf("findDialogTool(faketool) = %q,%v", got, ok)
	}
	if _, ok := findDialogTool("plainfile"); ok {
		t.Fatal("non-executable file resolved as tool")
	}
	if _, ok := findDialogTool("missing-tool-xyz"); ok {
		t.Fatal("missing tool resolved")
	}
}

func TestListWorkspaceFilesGit(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := listWorkspaceFiles(dir)
	found := false
	for _, f := range files {
		if f == "sub/f.txt" {
			found = true
		}
	}
	if !found || !strings.Contains(strings.Join(files, ","), "sub/f.txt") {
		t.Fatalf("files = %v", files)
	}
}

func TestCollectAttachmentsConfinesTokens(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "ws")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "skilldir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "skilldir", "SKILL.md"), []byte("# skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	app := testApp()
	app.cwd = root
	for _, tok := range []string{"@link.txt", "@../outside/skilldir"} {
		blocks, atts := app.collectAttachments(tok)
		if len(blocks) != 0 || len(atts) != 0 {
			t.Fatalf("%s: blocks=%d atts=%d, want rejected", tok, len(blocks), len(atts))
		}
	}
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("fine"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks, atts := app.collectAttachments("@ok.txt")
	if len(blocks) != 1 || len(atts) != 1 {
		t.Fatalf("inside file: blocks=%d atts=%d", len(blocks), len(atts))
	}
}

func TestPickFilePushesUndo(t *testing.T) {
	app := testApp()
	app.model.Files = []string{"a.go"}
	app.model.SetDraft("@a")
	before := app.model.Draft
	app.pickFile("a.go")
	if len(app.undoStack) != 1 {
		t.Fatalf("undo stack = %d, want 1", len(app.undoStack))
	}
	if app.model.Draft != "@a.go " {
		t.Fatalf("draft = %q", app.model.Draft)
	}
	if app.undoStack[0].text != before {
		t.Fatalf("undo draft = %q, want %q", app.undoStack[0].text, before)
	}
}

func TestPasteClipboardInsertsTextAtCaret(t *testing.T) {
	old := clipboardText
	clipboardText = func() (string, bool) { return "pasted", true }
	defer func() { clipboardText = old }()
	app := testApp()
	app.model.SetDraft("ab")
	app.model.Cursor = 1
	app.pasteClipboard()
	if app.model.Draft != "apastedb" || app.model.Cursor != 7 {
		t.Fatalf("draft = %q cursor %d, want the clipboard at the caret", app.model.Draft, app.model.Cursor)
	}
	if len(app.undoStack) != 1 {
		t.Fatalf("undo stack = %d, want one step", len(app.undoStack))
	}
}

func TestClipboardTextValueRejectsBinaryAndOversize(t *testing.T) {
	if _, ok := clipboardTextValue([]byte{0x89, 'P', 'N', 'G', 0, 0x0d}); ok {
		t.Fatal("binary clipboard accepted as text")
	}
	if _, ok := clipboardTextValue([]byte(strings.Repeat("a", maxPasteText+1))); ok {
		t.Fatal("oversized clipboard accepted as text")
	}
	got, ok := clipboardTextValue([]byte("line one\nline two\t"))
	if !ok || got != "line one\nline two\t" {
		t.Fatalf("text = %q ok=%v", got, ok)
	}
}
