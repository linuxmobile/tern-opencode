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

// registerAttBlob turns inline image data into a Tern blob so the
// attachment renders as a tile. Data is dropped once registered.
func (a *App) registerAttBlob(att *entryAttachment) {
	if att == nil || att.Blob != "" || att.Data == "" || a.sess == nil {
		return
	}
	if !strings.HasPrefix(att.Mime, "image/") {
		return
	}
	data, ok := decodeAttachmentData(att.Data, maxBlobRegisterBytes)
	if !ok {
		return
	}
	if att.W == 0 {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			att.W, att.H = cfg.Width, cfg.Height
		}
	}
	if id, err := a.sess.Blob(data, att.Mime); err == nil && id != "" {
		att.Blob = id
		att.Size = int64(len(data))
		att.Data = ""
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
