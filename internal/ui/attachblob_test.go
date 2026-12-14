package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

func TestParseDataURI(t *testing.T) {
	data, mime, ok := parseDataURI("data:image/png;base64,aGVsbG8=")
	if !ok || data != "aGVsbG8=" || mime != "image/png" {
		t.Fatalf("parse = %q %q %v", data, mime, ok)
	}
	if _, _, ok := parseDataURI("file:///tmp/x.png"); ok {
		t.Fatal("file uri parsed as data uri")
	}
	if _, _, ok := parseDataURI("data:text/plain,hello"); ok {
		t.Fatal("non-base64 data uri parsed")
	}
}

func TestDecodeAttachmentDataCap(t *testing.T) {
	if _, ok := decodeAttachmentData("aGVsbG8=", 4); ok {
		t.Fatal("oversized data accepted")
	}
	if _, ok := decodeAttachmentData("not!base64", 100); ok {
		t.Fatal("invalid base64 accepted")
	}
	if data, ok := decodeAttachmentData("aGVsbG8=", 100); !ok || string(data) != "hello" {
		t.Fatalf("decode = %q %v", data, ok)
	}
}

func TestRegisterAttBlobWithoutSessionKeepsData(t *testing.T) {
	app := testApp()
	att := entryAttachment{Name: "x.png", Mime: "image/png", Data: "aGVsbG8="}
	app.registerAttBlob(&att)
	if att.Blob != "" || att.Data != "aGVsbG8=" {
		t.Fatalf("att = %+v, want untouched without a session", att)
	}
}

func TestConvertPromptBlocksCarriesNameAndMention(t *testing.T) {
	blk := acp.ImageBlock("aGVsbG8=", "image/png")
	blk.Name = "test-img.png"
	blk.Mention = "@target/test-img.png"
	text, files, _ := convertPromptBlocks([]acp.Block{blk, acp.TextBlock("describe @target/test-img.png please")}, nil)
	if text == "" || len(files) != 1 {
		t.Fatalf("convert = %q %+v", text, files)
	}
	if files[0].Name != "test-img.png" || files[0].MentionText != "@target/test-img.png" || files[0].Data != "aGVsbG8=" {
		t.Fatalf("file = %+v", files[0])
	}
	if wire, _ := json.Marshal(blk); strings.Contains(string(wire), "test-img") {
		t.Fatalf("annotations leaked into ACP wire: %s", wire)
	}
}

func TestRegisterToolBlobsOffLockWithoutSession(t *testing.T) {
	app := testApp()
	m := &Model{Entries: []Entry{{Kind: EntryTool, Tool: &Tool{ID: "t1", Media: []entryAttachment{{Name: "x.png", Mime: "image/png", Data: "aGVsbG8="}}}}}}
	app.registerToolBlobsOffLock(m, "t1")
	att := m.Entries[0].Tool.Media[0]
	if att.Blob != "" || att.Data != "aGVsbG8=" {
		t.Fatalf("att = %+v, want untouched without a session", att)
	}
}
