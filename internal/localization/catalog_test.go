package localization

import "testing"

func TestNotificationTemplateCanReorderFields(t *testing.T) {
	catalog := russian
	catalog.notification = compileMessage[Notification]("testNotification",
		`{{if .HasComment}}{{.Comment}} | {{end}}{{.IssueTitle}} #{{.IssueNumber}} | {{if .Author}}{{.Author}} | {{end}}{{.Repository}}`)

	notification := Notification{
		Repository:  "owner/repo",
		IssueNumber: 7,
		IssueTitle:  "A &amp; B",
		Author:      "alice",
		Comment:     "<b>body</b>",
		HasComment:  true,
	}
	got := catalog.Notification(notification)
	if want := "<b>body</b> | A &amp; B #7 | alice | owner/repo"; got != want {
		t.Errorf("notification = %q, want %q", got, want)
	}

	notification.Author = ""
	notification.Comment = ""
	notification.HasComment = false
	got = catalog.Notification(notification)
	if want := "A &amp; B #7 | owner/repo"; got != want {
		t.Errorf("notification without author or comment = %q, want %q", got, want)
	}
}

func TestCommentTemplateCanPlaceRecipientsBeforeLink(t *testing.T) {
	catalog := russian
	catalog.commentSaved = compileMessage[postedCommentMessage]("testCommentSaved",
		`{{if .Recipients}}({{range $i, $name := .Recipients}}{{if $i}} / {{end}}{{$name}}{{end}}) {{end}}{{.URL}}`)

	const url = "https://gitea.test/comment"
	got := catalog.CommentSaved(url, []string{"alice", "bob"})
	if want := "(alice / bob) " + url; got != want {
		t.Errorf("comment confirmation = %q, want %q", got, want)
	}
	if got := catalog.CommentSaved(url, nil); got != url {
		t.Errorf("comment confirmation without recipients = %q, want %q", got, url)
	}
}
