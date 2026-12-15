package ui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

// maxTextAttach caps an embedded text resource.
const maxTextAttach = 128 << 10

// maxImageAttach caps an embedded image.
const maxImageAttach = 5 << 20

// stagedAttachment is a pasted or picked file waiting for the next prompt.
type stagedAttachment struct {
	Name string
	Mime string
	Data []byte
	Blob string
	Path string
}

var imageMimes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
}

var textMimes = map[string]string{
	".md":   "text/markdown",
	".txt":  "text/plain",
	".go":   "text/plain",
	".rs":   "text/plain",
	".py":   "text/plain",
	".js":   "text/plain",
	".ts":   "text/plain",
	".json": "text/plain",
	".toml": "text/plain",
	".yaml": "text/plain",
	".yml":  "text/plain",
	".html": "text/plain",
	".css":  "text/plain",
	".sh":   "text/plain",
	".c":    "text/plain",
	".h":    "text/plain",
	".cpp":  "text/plain",
	".java": "text/plain",
	".rb":   "text/plain",
	".lua":  "text/plain",
	".sql":  "text/plain",
	".csv":  "text/plain",
}

// listWorkspaceFiles lists workspace files for @ completion: git-tracked
// and untracked-but-not-ignored files, else a bounded directory walk.
func listWorkspaceFiles(cwd string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", cwd, "ls-files", "--cached", "--others", "--exclude-standard")
	if out, err := cmd.Output(); err == nil {
		var files []string
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if line != "" {
				files = append(files, line)
			}
		}
		if len(files) > 0 {
			return files
		}
	}
	skip := map[string]bool{".git": true, "node_modules": true, "target": true, "vendor": true, ".venv": true, "__pycache__": true}
	var files []string
	_ = filepath.WalkDir(cwd, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip[d.Name()] && path != cwd {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(cwd, path); err == nil {
			files = append(files, rel)
		}
		if len(files) >= 5000 {
			return filepath.SkipAll
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// loadFiles refreshes the @ completion file list in the background.
// The newest call wins: a scan for an older cwd is discarded.
func (a *App) loadFiles() {
	a.mu.Lock()
	a.filesSeq++
	seq := a.filesSeq
	cwd := a.cwd
	a.mu.Unlock()
	files := listWorkspaceFiles(cwd)
	a.mu.Lock()
	if seq != a.filesSeq {
		a.mu.Unlock()
		return
	}
	a.model.Files = files
	known := map[string]bool{}
	for _, sk := range a.model.Skills {
		known[sk.ID] = true
	}
	for _, sk := range scanSkills(files, cwd) {
		if !known[sk.ID] {
			a.model.Skills = append(a.model.Skills, sk)
			known[sk.ID] = true
		}
	}
	a.mu.Unlock()
	a.render()
	debugf("files: %d listed", len(files))
}

// skillDirOf reports the skill directory and name for a SKILL.md path
// of the form .../skills/<name>/SKILL.md.
func skillDirOf(p string) (dir, name string, ok bool) {
	clean := filepath.ToSlash(filepath.Clean(p))
	parts := strings.Split(clean, "/")
	if len(parts) < 3 || parts[len(parts)-1] != "SKILL.md" || parts[len(parts)-3] != "skills" {
		return "", "", false
	}
	name = parts[len(parts)-2]
	if name == "" || name == "." || name == ".." {
		return "", "", false
	}
	return strings.Join(parts[:len(parts)-1], "/"), name, true
}

// mergeSkills prefers catalog entries, keeping scanned skills the
// catalog does not know (an empty catalog must not erase them).
func mergeSkills(existing, catalog []skillEntry) []skillEntry {
	out := append([]skillEntry{}, catalog...)
	seen := map[string]bool{}
	for _, sk := range catalog {
		seen[sk.ID] = true
	}
	for _, sk := range existing {
		if !seen[sk.ID] {
			out = append(out, sk)
			seen[sk.ID] = true
		}
	}
	return out
}

func skillByID(skills []skillEntry, id string) (skillEntry, bool) {
	for _, sk := range skills {
		if sk.ID == id {
			return sk, true
		}
	}
	return skillEntry{}, false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func parseSkillFrontmatter(content string) (name, desc string) {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		value = strings.TrimSpace(strings.Trim(strings.TrimSpace(value), `"'`))
		switch strings.TrimSpace(key) {
		case "name":
			name = value
		case "description":
			desc = value
		}
	}
	return name, desc
}

// scanSkills derives skill entries from workspace SKILL.md files.
func scanSkills(files []string, cwd string) []skillEntry {
	var out []skillEntry
	for _, f := range files {
		if len(out) >= 64 {
			break
		}
		dirRel, dirName, ok := skillDirOf(f)
		if !ok {
			continue
		}
		abs := filepath.Join(cwd, filepath.FromSlash(f))
		data, err := os.ReadFile(abs)
		if err != nil || len(data) > 64<<10 {
			continue
		}
		name, desc := parseSkillFrontmatter(string(data))
		id := name
		if id == "" {
			id = dirName
		}
		out = append(out, skillEntry{ID: id, Desc: desc, Path: filepath.Join(cwd, filepath.FromSlash(dirRel), "SKILL.md")})
	}
	return out
}

// atToken finds the @word ending at the caret (rune offsets), if any.
func atToken(draft string, cursor int) (start int, query string, ok bool) {
	runes := []rune(draft)
	if cursor > len(runes) {
		cursor = len(runes)
	}
	if cursor < 0 {
		cursor = 0
	}
	for i := cursor - 1; i >= 0; i-- {
		switch {
		case runes[i] == '@' && (i == 0 || runes[i-1] == ' ' || runes[i-1] == '\n' || runes[i-1] == '\t'):
			return i, string(runes[i+1 : cursor]), true
		case runes[i] == ' ' || runes[i] == '\n' || runes[i] == '\t':
			return 0, "", false
		}
	}
	return 0, "", false
}

// fileCompletions ranks files against an @ query: path prefix, then
// basename prefix, then substring. At most 8.
func fileCompletions(query string, files []string) []string {
	out := fileCompletionsRanked(query, files, nil)
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// atItem is one @ completion row.
type atItem struct {
	Insert string
	Text   string
	Detail string
}

// atCompletionItems ranks skills first (collapsed by skill, never by
// their files), then files outside skill directories.
func atCompletionItems(query string, files []string, skills []skillEntry) []atItem {
	q := strings.ToLower(query)
	excludedDirs := map[string]bool{}
	rank := func(name string) int {
		lname := strings.ToLower(name)
		switch {
		case strings.HasPrefix(lname, q):
			return 0
		case strings.Contains(lname, q):
			return 1
		default:
			return -1
		}
	}
	type ranked struct {
		item atItem
		rank int
		ord  int
	}
	var skillItems []ranked
	for i, sk := range skills {
		if sk.Path != "" {
			if dir, _, ok := skillDirOf(sk.Path); ok {
				excludedDirs[filepath.ToSlash(dir)] = true
			}
		}
		r := rank(sk.ID)
		if r >= 0 {
			skillItems = append(skillItems, ranked{atItem{Insert: sk.ID, Text: "@" + sk.ID, Detail: sk.Desc}, r, i})
		}
	}
	for _, f := range files {
		if dir, _, ok := skillDirOf(f); ok {
			excludedDirs[filepath.ToSlash(dir)] = true
		}
	}
	sort.SliceStable(skillItems, func(i, j int) bool { return skillItems[i].rank < skillItems[j].rank })

	var fileItems []atItem
	for _, f := range fileCompletionsRanked(query, files, excludedDirs) {
		fileItems = append(fileItems, atItem{Insert: f, Text: "@" + f})
	}
	out := make([]atItem, 0, 8)
	for _, it := range skillItems {
		if len(out) >= 8 {
			break
		}
		out = append(out, it.item)
	}
	for _, it := range fileItems {
		if len(out) >= 8 {
			break
		}
		out = append(out, it)
	}
	return out
}

func fileCompletionsRanked(query string, files []string, excludedDirs map[string]bool) []string {
	q := strings.ToLower(query)
	var pathPrefix, basePrefix, substr []string
	for _, f := range files {
		slash := filepath.ToSlash(f)
		excluded := false
		for dir := range excludedDirs {
			if strings.HasPrefix(slash, dir+"/") {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		lf := strings.ToLower(f)
		switch {
		case strings.HasPrefix(lf, q):
			pathPrefix = append(pathPrefix, f)
		case strings.HasPrefix(strings.ToLower(filepath.Base(f)), q):
			basePrefix = append(basePrefix, f)
		case strings.Contains(lf, q):
			substr = append(substr, f)
		}
	}
	return append(append(pathPrefix, basePrefix...), substr...)
}

// pickFile replaces the @word at the caret with the completed path.
func (a *App) pickFile(path string) {
	a.mu.Lock()
	start, _, ok := atToken(a.model.Draft, a.model.Cursor)
	if !ok {
		a.mu.Unlock()
		return
	}
	a.plusOpen = false
	a.pushUndoLocked()
	runes := []rune(a.model.Draft)
	cursor := a.model.Cursor
	if cursor > len(runes) {
		cursor = len(runes)
	}
	next := append(append(append([]rune{}, runes[:start]...), []rune("@"+path+" ")...), runes[cursor:]...)
	a.model.Draft = string(next)
	a.model.Cursor = start + len([]rune("@"+path+" "))
	a.mu.Unlock()
	a.render()
}

// parseAtTokens returns the @path tokens of a prompt, punctuation-trimmed.
func parseAtTokens(text string) []string {
	var out []string
	for _, tok := range strings.Fields(text) {
		if !strings.HasPrefix(tok, "@") || len(tok) < 2 {
			continue
		}
		p := strings.TrimRight(tok[1:], ".,;:")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// fileURI builds a file:// URI for an embedded resource.
func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func fileURIToPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("not a file URI: %s", uri)
	}
	return u.Path, nil
}

// collectAttachments resolves staged pastes and @tokens into prompt blocks
// (images first, then resources; the caller appends the text block last)
// plus the attachment records for the user card. Problems become notices.
func (a *App) collectAttachments(text string) (blocks []acp.Block, atts []entryAttachment) {
	var notices []string
	var imgBlocks, resBlocks []acp.Block
	seen := map[string]bool{}
	add := func(att entryAttachment, blk acp.Block, tok string) {
		blk.Name = att.Name
		if tok != "" {
			blk.Mention = "@" + tok
		}
		atts = append(atts, att)
		if blk.Type == "image" {
			imgBlocks = append(imgBlocks, blk)
		} else {
			resBlocks = append(resBlocks, blk)
		}
	}

	tokens := parseAtTokens(text)
	tokenSet := map[string]bool{}
	for _, tok := range tokens {
		tokenSet[tok] = true
	}

	a.mu.Lock()
	staged := a.pending
	a.pending = nil
	skills := append([]skillEntry{}, a.model.Skills...)
	a.mu.Unlock()
	pasted := map[string]bool{}
	for _, st := range staged {
		att := entryAttachment{Name: st.Name, Mime: st.Mime, Path: st.Path, Size: int64(len(st.Data)), Blob: st.Blob}
		tok := ""
		if st.Path == "" && tokenSet[st.Name] {
			tok = st.Name
			pasted[st.Name] = true
		}
		if strings.HasPrefix(st.Mime, "image/") {
			add(att, acp.ImageBlock(base64.StdEncoding.EncodeToString(st.Data), st.Mime), tok)
		} else {
			add(att, acp.ResourceBlock(fileURI(st.Path), string(st.Data), st.Mime), tok)
		}
	}

	attachSkill := func(skillMD, displayName, tok string) {
		data, err := os.ReadFile(skillMD)
		if err != nil {
			notices = append(notices, "skill unreadable, skipped: @"+tok)
			return
		}
		if len(data) > maxTextAttach || !utf8.Valid(data) {
			notices = append(notices, "skill too large, skipped: @"+tok)
			return
		}
		att := entryAttachment{Name: displayName, Path: skillMD, Mime: "text/markdown", Size: int64(len(data))}
		add(att, acp.ResourceBlock(fileURI(skillMD), string(data), "text/markdown"), tok)
	}
	attachFile := func(path, tok string) {
		data, err := os.ReadFile(path)
		if err != nil {
			notices = append(notices, "attachment unreadable: @"+tok)
			return
		}
		name := filepath.Base(path)
		if mime, isImg := imageMimes[strings.ToLower(filepath.Ext(path))]; isImg {
			if len(data) > maxImageAttach {
				notices = append(notices, "image too large, skipped: @"+tok)
				return
			}
			att := entryAttachment{Name: name, Path: path, Mime: mime, Size: int64(len(data))}
			if a.sess != nil {
				if id, err := a.sess.Blob(data, mime); err == nil {
					att.Blob = id
				}
			}
			add(att, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), mime), tok)
			return
		}
		if len(data) > maxTextAttach || !utf8.Valid(data) {
			notices = append(notices, "attachment too large or not text, skipped: @"+tok)
			return
		}
		mime := textMimes[strings.ToLower(filepath.Ext(path))]
		if mime == "" {
			mime = "text/plain"
		}
		att := entryAttachment{Name: name, Path: path, Mime: mime, Size: int64(len(data))}
		add(att, acp.ResourceBlock(fileURI(path), string(data), mime), tok)
	}

	for _, tok := range tokens {
		if pasted[tok] {
			continue
		}
		path := tok
		if !filepath.IsAbs(path) {
			path = filepath.Join(a.cwd, path)
		}
		root := resolvePath(a.cwd)
		path = resolvePath(path)
		if seen[path] {
			continue
		}
		seen[path] = true
		info, statErr := os.Stat(path)
		if statErr == nil && !info.IsDir() && withinDir(root, path) {
			attachFile(path, tok)
			continue
		}
		if sk, ok := skillByID(skills, tok); ok && sk.Path != "" {
			skillMD := sk.Path
			if info, err := os.Stat(skillMD); err == nil && info.IsDir() {
				skillMD = filepath.Join(skillMD, "SKILL.md")
			}
			if !seen[skillMD] {
				seen[skillMD] = true
				attachSkill(skillMD, sk.ID, tok)
			}
			continue
		}
		if !withinDir(root, path) {
			notices = append(notices, "attachment outside workspace, skipped: @"+tok)
			continue
		}
		if statErr == nil && info.IsDir() {
			if md := filepath.Join(path, "SKILL.md"); fileExists(md) {
				attachSkill(md, filepath.Base(path), tok)
				continue
			}
		}
		notices = append(notices, "attachment not found: @"+tok)
	}
	for _, n := range notices {
		a.notice(n)
	}
	blocks = append(imgBlocks, resBlocks...)
	return blocks, atts
}

// maxPasteText caps clipboard text put in the draft.
const maxPasteText = 1 << 20

// clipboardTextValue accepts clipboard bytes only when they are editable
// text: valid UTF-8, printable, and not oversized.
func clipboardTextValue(b []byte) (string, bool) {
	if len(b) == 0 || len(b) > maxPasteText || !utf8.Valid(b) {
		return "", false
	}
	for _, r := range string(b) {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return "", false
		}
	}
	return string(b), true
}

// readClipboardText returns the clipboard's text, or false. It asks for
// text flavors only: a bare paste of an image clipboard hands over its
// binary bytes, which the editor cannot take.
func readClipboardText() (string, bool) {
	tools := [][]string{
		{"wl-paste", "--no-newline", "--type", "text/plain;charset=utf-8"},
		{"wl-paste", "--no-newline", "--type", "text/plain"},
		{"wl-paste", "--no-newline", "--type", "UTF8_STRING"},
		{"xclip", "-selection", "clipboard", "-t", "text/plain", "-o"},
		{"xclip", "-selection", "clipboard", "-t", "UTF8_STRING", "-o"},
		{"pbpaste"},
	}
	for _, tool := range tools {
		bin, err := exec.LookPath(tool[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := exec.CommandContext(ctx, bin, tool[1:]...).Output()
		cancel()
		if err != nil {
			continue
		}
		if text, ok := clipboardTextValue(out); ok {
			return text, true
		}
	}
	return "", false
}

// readClipboardPNG returns a PNG from the system clipboard, or false.
func readClipboardPNG() ([]byte, bool) {
	tools := [][]string{
		{"wl-paste", "--type", "image/png"},
		{"xclip", "-selection", "clipboard", "-t", "image/png", "-o"},
		{"pngpaste", "-"},
	}
	for _, tool := range tools {
		bin, err := exec.LookPath(tool[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, err := exec.CommandContext(ctx, bin, tool[1:]...).Output()
		cancel()
		if err == nil && len(out) > 0 && len(out) <= maxImageAttach {
			return out, true
		}
	}
	return nil, false
}

// clipboardText is readClipboardText, swapped in tests.
var clipboardText = readClipboardText

// pasteClipboard puts the clipboard's text at the caret, or stages an
// image when it holds one.
func (a *App) pasteClipboard() {
	if text, ok := clipboardText(); ok {
		a.mu.Lock()
		a.pushUndoLocked()
		a.model.Insert(text)
		a.mu.Unlock()
		a.renderDraft()
		return
	}
	a.stageClipboardImage()
}

// stageClipboardImage puts a clipboard image into the composer staging row.
func (a *App) stageClipboardImage() {
	data, ok := readClipboardPNG()
	if !ok {
		a.notice("No image on the clipboard — copy an image and press Ctrl+V, or pick a file with +")
		return
	}
	a.stageClipboardData(data)
}

// stageClipboardData stages one clipboard image under a fresh
// pasted-image-N name and inserts its @token at the caret.
func (a *App) stageClipboardData(data []byte) {
	st := stagedAttachment{Mime: "image/png", Data: data}
	if a.sess != nil {
		if id, err := a.sess.Blob(data, "image/png"); err == nil {
			st.Blob = id
		}
	}
	a.mu.Lock()
	st.Name = a.nextPasteNameLocked()
	a.pending = append(a.pending, st)
	a.pushUndoLocked()
	a.model.Insert(pasteTokenText(a.model.Draft, a.model.Cursor, st.Name))
	a.mu.Unlock()
	a.render()
}

// nextPasteNameLocked returns the next unused pasted-image-N.png
// name. Caller holds a.mu.
func (a *App) nextPasteNameLocked() string {
	for {
		a.pasteSeq++
		name := fmt.Sprintf("pasted-image-%d.png", a.pasteSeq)
		used := false
		for _, st := range a.pending {
			if st.Name == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
	}
}

// pasteTokenText is the "@name " insertion text at the caret,
// space-separated from a preceding non-space rune.
func pasteTokenText(draft string, cursor int, name string) string {
	runes := []rune(draft)
	at := clamp(cursor, 0, len(runes))
	lead := ""
	if at > 0 {
		switch runes[at-1] {
		case ' ', '\n', '\t':
		default:
			lead = " "
		}
	}
	return lead + "@" + name + " "
}

// stripDraftToken removes the "@name" token (plus one following
// space) from a draft, adjusting the caret.
func stripDraftToken(draft string, cursor int, name string) (string, int) {
	runes := []rune(draft)
	tr := []rune("@" + name)
	bounded := func(i int) bool {
		if i > 0 {
			switch runes[i-1] {
			case ' ', '\n', '\t':
			default:
				return false
			}
		}
		return true
	}
	for i := 0; i+len(tr) <= len(runes); i++ {
		if !bounded(i) {
			continue
		}
		match := true
		for j, r := range tr {
			if runes[i+j] != r {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		end := i + len(tr)
		if end < len(runes) {
			switch runes[end] {
			case ' ', '\n', '\t':
			default:
				continue
			}
		}
		rmEnd := end
		if rmEnd < len(runes) && runes[rmEnd] == ' ' {
			rmEnd++
		}
		out := append(append([]rune{}, runes[:i]...), runes[rmEnd:]...)
		next := cursor
		if next > rmEnd {
			next -= rmEnd - i
		} else if next > i {
			next = i
		}
		return string(out), clamp(next, 0, len(out))
	}
	return draft, cursor
}

var dialogToolDirs = []string{"/usr/bin", "/usr/local/bin", "/bin", "/opt/homebrew/bin"}

// findDialogTool resolves a tool by PATH, then by absolute locations,
// so a pane PATH without /usr/bin cannot hide it.
func findDialogTool(name string) (string, bool) {
	if bin, err := exec.LookPath(name); err == nil {
		return bin, true
	}
	home, _ := os.UserHomeDir()
	dirs := append([]string{}, dialogToolDirs...)
	if home != "" {
		dirs = append(dirs, home+"/.local/bin")
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

// pickFilesDialog shows the OS file dialog, starting in cwd. A
// non-empty notice is an error the caller should show; a user cancel
// returns no paths and no notice.
func pickFilesDialog(cwd string) (paths []string, notice string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	var tool string
	if runtime.GOOS == "darwin" {
		bin, ok := findDialogTool("osascript")
		if !ok {
			return nil, "No file dialog available — copy a file or image, or refer to it with @path"
		}
		tool = bin
		script := "on run argv\n" +
			"set out to \"\"\n" +
			"set picked to choose file with prompt \"Attach files\" default location (POSIX file (item 1 of argv)) multiple selection allowed\n" +
			"repeat with f in picked\n" +
			"set out to out & (POSIX path of f) & linefeed\n" +
			"end repeat\n" +
			"return out\n" +
			"end run"
		cmd = exec.CommandContext(ctx, bin, "-e", script, "--", cwd)
	} else {
		if paths, notice, handled := pickFilesPortal(ctx, cwd); handled {
			return paths, notice
		}
		if bin, ok := findDialogTool("zenity"); ok {
			tool = bin
			cmd = exec.CommandContext(ctx, bin, "--file-selection", "--multiple", "--separator=\n", "--title=Attach files", "--filename="+filepath.Join(cwd, "/"))
		} else if bin, ok := findDialogTool("kdialog"); ok {
			tool = bin
			cmd = exec.CommandContext(ctx, bin, "--getopenfilename", cwd, "--multiple", "--separate-output")
		} else {
			debugf("pickdialog: no portal/zenity/kdialog found (PATH=%q)", os.Getenv("PATH"))
			return nil, "No file dialog available (install zenity or kdialog) — copy a file or image, or refer to it with @path"
		}
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	debugf("pickdialog: using %s", tool)
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			debugf("pickdialog: %s failed: %v: %s", tool, err, msg)
			if line := strings.SplitN(msg, "\n", 2)[0]; line != "" {
				return nil, "File dialog failed: " + line
			}
			return nil, "File dialog failed"
		}
		return nil, ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			paths = append(paths, line)
		}
	}
	debugf("pickdialog: %s picked %d", tool, len(paths))
	return paths, ""
}

// pickFiles opens the file dialog and stages the picked files.
func (a *App) pickFiles() {
	paths, notice := pickFilesDialog(a.cwd)
	if notice != "" {
		a.notice(notice)
		return
	}
	if len(paths) == 0 {
		return
	}
	a.stagePickedFiles(paths)
}

// stagePickedFiles stages dialog-picked files under the same size and
// type rules as @attachments.
func (a *App) stagePickedFiles(paths []string) {
	var notices []string
	var staged []stagedAttachment
	a.mu.Lock()
	known := map[string]bool{}
	for _, st := range a.pending {
		if st.Path != "" {
			known[st.Path] = true
		}
	}
	a.mu.Unlock()
	for _, p := range paths {
		path := filepath.Clean(p)
		name := filepath.Base(path)
		if known[path] {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			notices = append(notices, "skipped, not a file: "+name)
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			notices = append(notices, "unreadable, skipped: "+name)
			continue
		}
		ext := strings.ToLower(filepath.Ext(path))
		if mime, isImg := imageMimes[ext]; isImg {
			if len(data) > maxImageAttach {
				notices = append(notices, "image too large, skipped: "+name)
				continue
			}
			st := stagedAttachment{Name: name, Mime: mime, Data: data, Path: path}
			if a.sess != nil {
				if id, err := a.sess.Blob(data, mime); err == nil {
					st.Blob = id
				}
			}
			staged = append(staged, st)
			known[path] = true
			continue
		}
		if len(data) > maxTextAttach || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			notices = append(notices, "too large or not text, skipped: "+name)
			continue
		}
		mime := textMimes[ext]
		if mime == "" {
			mime = "text/plain"
		}
		staged = append(staged, stagedAttachment{Name: name, Mime: mime, Data: data, Path: path})
		known[path] = true
	}
	if len(staged) > 0 {
		a.mu.Lock()
		a.pending = append(a.pending, staged...)
		a.mu.Unlock()
		a.render()
	}
	for _, n := range notices {
		a.notice(n)
	}
}

// unstage removes the staged attachment at index.
func (a *App) unstage(index int) {
	a.mu.Lock()
	if index >= 0 && index < len(a.pending) {
		st := a.pending[index]
		a.pending = append(a.pending[:index], a.pending[index+1:]...)
		if st.Path == "" {
			if draft, cursor := stripDraftToken(a.model.Draft, a.model.Cursor, st.Name); draft != a.model.Draft {
				a.pushUndoLocked()
				a.model.Draft = draft
				a.model.Cursor = cursor
			}
		}
	}
	a.mu.Unlock()
	a.render()
}
