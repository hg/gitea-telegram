package notification

import (
	"testing"

	"github.com/hg/gitea-telegram/internal/testkit"
)

func TestSendAttachmentsGroupsPhotosAndSendsSVGAsDocument(t *testing.T) {
	bot, telegram := testkit.NewTelegramBot(t, testkit.TelegramOK())
	attachments := []DownloadedAttachment{
		{AttachmentRef: AttachmentRef{Filename: "first.png", Image: true}, ContentType: "application/octet-stream"},
		{AttachmentRef: AttachmentRef{Filename: "second"}, ContentType: "IMAGE/JPEG; charset=binary"},
		{AttachmentRef: AttachmentRef{Filename: "diagram.svg"}, ContentType: "image/svg+xml"},
	}
	if err := SendAttachments(t.Context(), bot, 100, 50, attachments, false); err != nil {
		t.Fatal(err)
	}
	calls := telegram.Calls()
	if len(calls) != 2 || calls[0].Method != "sendMediaGroup" || calls[1].Method != "sendDocument" {
		t.Fatalf("want album and document, got %+v", calls)
	}
	if files := calls[0].Files; files["file0"].Filename != "first.png" || files["file1"].Filename != "second" {
		t.Errorf("album files = %+v", files)
	}
	if file := calls[1].Files["document"]; file.Filename != "diagram.svg" {
		t.Errorf("document = %+v", file)
	}
}
