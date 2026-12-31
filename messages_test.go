package main

import (
	"testing"

	"github.com/hg/gitea-telegram/internal/store"
)

func TestNotificationTemplateCanReorderFields(t *testing.T) {
	catalog := russian
	catalog.notification = compileMessage[notificationMessage]("testNotification",
		`{{if .HasComment}}{{.Comment}} | {{end}}{{.IssueTitle}} #{{.IssueNumber}} | {{if .Author}}{{.Author}} | {{end}}{{.Repository}}`)

	notification := store.Notification{
		RepoName:    "owner/repo",
		IssueIndex:  7,
		IssueName:   "A & B",
		AuthorName:  strPtr("alice"),
		CommentText: strPtr("**body**"),
	}
	got := catalog.formatNotification(&notification, "https://gitea.test/").Text
	if want := "<b>body</b> | A &amp; B #7 | alice | owner/repo"; got != want {
		t.Errorf("notification = %q, want %q", got, want)
	}

	notification.AuthorName = nil
	notification.CommentText = nil
	got = catalog.formatNotification(&notification, "https://gitea.test/").Text
	if want := "A &amp; B #7 | owner/repo"; got != want {
		t.Errorf("notification without author or comment = %q, want %q", got, want)
	}
}

func TestCommentTemplateCanPlaceRecipientsBeforeLink(t *testing.T) {
	catalog := russian
	catalog.commentSaved = compileMessage[postedCommentMessage]("testCommentSaved",
		`{{if .Recipients}}({{range $i, $name := .Recipients}}{{if $i}} / {{end}}{{$name}}{{end}}) {{end}}{{.URL}}`)

	const url = "https://gitea.test/comment"
	got := catalog.commentSaved(postedCommentMessage{URL: url, Recipients: []string{"alice", "bob"}})
	if want := "(alice / bob) " + url; got != want {
		t.Errorf("comment confirmation = %q, want %q", got, want)
	}
	if got := catalog.commentSaved(postedCommentMessage{URL: url}); got != url {
		t.Errorf("comment confirmation without recipients = %q, want %q", got, url)
	}
}
