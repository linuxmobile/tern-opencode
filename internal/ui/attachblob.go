package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
)

const maxBlobRegisterBytes = 16 << 20

func parseDataURI(u string) (string, string, bool) {
	if !strings.HasPrefix(u, "data:") {
		return "", "", false
	}
	rest := u[len("data:"):]
	idx := strings.Index(rest, ";base64,")
	if idx < 0 {
		return "", "", false
	}
	return rest[idx+len(";base64,"):], rest[:idx], true
}

func decodeAttachmentData(b64 string, maxBytes int) ([]byte, bool) {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return nil, false
	}
	return data, true
}

// blobFor computes a Tern blob for one attachment's inline image data.
// It does the decoding and the surface write, so callers keep it off
// the model lock.
func (a *App) blobFor(att entryAttachment) (blob string, size int64, w, h int, ok bool) {
	if att.Blob != "" || att.Data == "" || a.sess == nil {
		return
	}
	if !strings.HasPrefix(att.Mime, "image/") {
		return
	}
	data, ok := decodeAttachmentData(att.Data, maxBlobRegisterBytes)
	if !ok {
		return
	}
	w, h = att.W, att.H
	if w == 0 {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			w, h = cfg.Width, cfg.Height
		}
	}
	id, err := a.sess.Blob(data, att.Mime)
	if err != nil || id == "" {
		return
	}
	return id, int64(len(data)), w, h, true
}

// applyBlob stores a computed blob in att; caller holds the lock.
func applyBlob(att *entryAttachment, blob string, size int64, w, h int) {
	att.Blob = blob
	att.Size = size
	att.W, att.H = w, h
	att.Data = ""
}

// registerAttBlob turns inline image data into a Tern blob so the
// attachment renders as a tile. Data is dropped once registered.
func (a *App) registerAttBlob(att *entryAttachment) {
	if att == nil {
		return
	}
	if blob, size, w, h, ok := a.blobFor(*att); ok {
		applyBlob(att, blob, size, w, h)
	}
}

func (a *App) registerEntryBlobs(entries []Entry) {
	for i := range entries {
		for j := range entries[i].Attachments {
			a.registerAttBlob(&entries[i].Attachments[j])
		}
		if entries[i].Tool != nil {
			a.registerToolBlobs(entries[i].Tool)
		}
	}
}

// registerToolBlobs turns a tool result's inline media into blobs.
func (a *App) registerToolBlobs(tool *Tool) {
	if tool == nil {
		return
	}
	for j := range tool.Media {
		a.registerAttBlob(&tool.Media[j])
	}
}

// mediaFromURI builds one tool-result media record from a content
// file item's uri: inline data stays as base64 until blob
// registration, a file URI becomes a path, anything else is dropped.
func mediaFromURI(name, uri, mime string) (entryAttachment, bool) {
	if uri == "" {
		return entryAttachment{}, false
	}
	if data, dmime, ok := parseDataURI(uri); ok {
		if mime == "" {
			mime = dmime
		}
		return entryAttachment{Name: name, Mime: mime, Data: data}, true
	}
	if strings.HasPrefix(uri, "file://") {
		return entryAttachment{Name: name, Mime: mime, Path: strings.TrimPrefix(uri, "file://")}, true
	}
	return entryAttachment{}, false
}

// registerToolBlobsOffLock computes a tool's remaining media blobs
// without holding the model lock, then applies them under it.
func (a *App) registerToolBlobsOffLock(m *Model, toolID string) {
	type slot struct {
		index int
		att   entryAttachment
	}
	a.mu.Lock()
	var pending []slot
	if tool := findToolIn(m, toolID); tool != nil {
		for i, att := range tool.Media {
			if att.Blob == "" && att.Data != "" && strings.HasPrefix(att.Mime, "image/") {
				pending = append(pending, slot{i, att})
			}
		}
	}
	a.mu.Unlock()
	for _, p := range pending {
		blob, size, w, h, ok := a.blobFor(p.att)
		if !ok {
			continue
		}
		a.mu.Lock()
		if tool := findToolIn(m, toolID); tool != nil && p.index < len(tool.Media) && tool.Media[p.index].Data == p.att.Data {
			applyBlob(&tool.Media[p.index], blob, size, w, h)
		}
		a.mu.Unlock()
	}
}
