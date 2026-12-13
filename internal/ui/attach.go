package ui

import (
	"context"
	"encoding/base64"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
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

// stagedAttachment is a pasted image waiting for the next prompt.
type stagedAttachment struct {
	Name string
	Mime string
	Data []byte
	Blob string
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
func (a *App) loadFiles() {
	a.mu.Lock()
	if a.filesLoading {
		a.mu.Unlock()
		return
	}
	a.filesLoading = true
	a.mu.Unlock()
	files := listWorkspaceFiles(a.cwd)
	a.mu.Lock()
	a.model.Files = files
	a.filesLoading = false
	a.mu.Unlock()
	a.render()
	debugf("files: %d listed", len(files))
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
	q := strings.ToLower(query)
	var pathPrefix, basePrefix, substr []string
	for _, f := range files {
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
	out := append(append(pathPrefix, basePrefix...), substr...)
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// pickFile replaces the @word at the caret with the completed path.
func (a *App) pickFile(path string) {
	a.mu.Lock()
	start, _, ok := atToken(a.model.Draft, a.model.Cursor)
	if !ok {
		a.mu.Unlock()
		return
	}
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

// collectAttachments resolves staged pastes and @tokens into prompt blocks
// (images first, then resources; the caller appends the text block last)
// plus the attachment records for the user card. Problems become notices.
func (a *App) collectAttachments(text string) (blocks []acp.Block, atts []entryAttachment) {
	var notices []string
	var imgBlocks, resBlocks []acp.Block
	seen := map[string]bool{}
	add := func(att entryAttachment, blk acp.Block) {
		atts = append(atts, att)
		if blk.Type == "image" {
			imgBlocks = append(imgBlocks, blk)
		} else {
			resBlocks = append(resBlocks, blk)
		}
	}

	a.mu.Lock()
	staged := a.pending
	a.pending = nil
	a.mu.Unlock()
	for _, st := range staged {
		add(entryAttachment{Name: st.Name, Mime: st.Mime, Size: int64(len(st.Data)), Blob: st.Blob},
			acp.ImageBlock(base64.StdEncoding.EncodeToString(st.Data), st.Mime))
		seen["staged:"+st.Name] = true
	}

	for _, tok := range parseAtTokens(text) {
		path := tok
		if !filepath.IsAbs(path) {
			path = filepath.Join(a.cwd, path)
		}
		path = filepath.Clean(path)
		if seen[path] {
			continue
		}
		seen[path] = true
		if !withinDir(a.cwd, path) {
			notices = append(notices, "attachment outside workspace, skipped: @"+tok)
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			notices = append(notices, "attachment not found: @"+tok)
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			notices = append(notices, "attachment unreadable: @"+tok)
			continue
		}
		name := filepath.Base(path)
		if mime, isImg := imageMimes[strings.ToLower(filepath.Ext(path))]; isImg {
			if len(data) > maxImageAttach {
				notices = append(notices, "image too large, skipped: @"+tok)
				continue
			}
			att := entryAttachment{Name: name, Path: path, Mime: mime, Size: int64(len(data))}
			if a.sess != nil {
				if id, err := a.sess.Blob(data, mime); err == nil {
					att.Blob = id
				}
			}
			add(att, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), mime))
			continue
		}
		if len(data) > maxTextAttach || !utf8.Valid(data) {
			notices = append(notices, "attachment too large or not text, skipped: @"+tok)
			continue
		}
		mime := textMimes[strings.ToLower(filepath.Ext(path))]
		if mime == "" {
			mime = "text/plain"
		}
		att := entryAttachment{Name: name, Path: path, Mime: mime, Size: int64(len(data))}
		add(att, acp.ResourceBlock(fileURI(path), string(data), mime))
	}
	for _, n := range notices {
		a.notice(n)
	}
	blocks = append(imgBlocks, resBlocks...)
	return blocks, atts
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

// stageClipboardImage puts a clipboard image into the composer staging row.
func (a *App) stageClipboardImage() {
	data, ok := readClipboardPNG()
	if !ok {
		a.notice("Ctrl+V: no clipboard image found")
		return
	}
	st := stagedAttachment{Name: "clipboard.png", Mime: "image/png", Data: data}
	if a.sess != nil {
		if id, err := a.sess.Blob(data, "image/png"); err == nil {
			st.Blob = id
		}
	}
	a.mu.Lock()
	a.pending = append(a.pending, st)
	a.mu.Unlock()
	a.render()
}

// unstage removes one staged paste by name.
func (a *App) unstage(name string) {
	a.mu.Lock()
	for i, st := range a.pending {
		if st.Name == name {
			a.pending = append(a.pending[:i], a.pending[i+1:]...)
			break
		}
	}
	a.mu.Unlock()
	a.render()
}
