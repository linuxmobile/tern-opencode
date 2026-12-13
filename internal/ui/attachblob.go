package ui

import (
	"encoding/base64"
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
	}
}
