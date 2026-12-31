package main

//go:generate env UPDATE_CORPUS=1 go test -run TestGenerateCorpus -count=1 .

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/store"
	"github.com/hg/gitea-telegram/internal/telegramhtml"
)

var (
	reAttachment     = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)\)`)
	reAttachmentUUID = regexp.MustCompile(`attachments\/([0-9a-fA-F-]{36})`)
	reImageExtension = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|bmp)$`)
)

type AttachmentRef struct {
	URL      string
	Filename string
	Image    bool
}

type formattedMessage struct {
	Text        string
	Attachments []AttachmentRef
}

func notificationType(m *localization.Catalog, nt *store.Notification) string {
	var ct int32 = -1
	if nt.CommentType != nil {
		ct = *nt.CommentType
	}
	switch ct {
	case store.CommentTypeComment:
		return m.CommentEvent
	case store.CommentTypeReopen:
		if nt.IsPull {
			return m.PullReopenedEvent
		}
		return m.IssueReopenedEvent
	case store.CommentTypeClose:
		if nt.IsPull {
			return m.PullCloseEvent
		}
		return m.IssueCloseEvent
	case store.CommentTypeAssignees:
		return m.AssignEvent
	case store.CommentTypeReviewRequest:
		return m.ReviewRequestedEvent
	case store.CommentTypeDismissReview:
		return m.ReviewDismissedEvent
	case store.CommentTypeReview:
		return m.ReviewPostedEvent
	case store.CommentTypeCode:
		return m.CodeCommentEvent
	case store.CommentTypeMergePull:
		return m.PullMergedEvent
	default:
		if nt.IssueClosed {
			if nt.IsPull {
				return m.PullClosed
			}
			return m.IssueClosed
		}
		if nt.IsPull {
			return m.NewPull
		}
		return m.NewIssue
	}
}

func formatNotification(m *localization.Catalog, nt *store.Notification, giteaURL string) formattedMessage {
	repoURL := giteaURL + nt.RepoName
	data := localization.Notification{
		Repository:    telegramhtml.EscapeText(nt.RepoName),
		RepositoryURL: telegramhtml.EscapeAttribute(repoURL),
		IssueTitle:    telegramhtml.EscapeText(nt.IssueName),
		IssueURL:      telegramhtml.EscapeAttribute(fmt.Sprintf("%s/issues/%d", repoURL, nt.IssueIndex)),
		IssueNumber:   nt.IssueIndex,
		Event:         telegramhtml.EscapeText(notificationType(m, nt)),
	}
	if author := derefStr(nt.AuthorName); author != "" {
		data.Author = telegramhtml.EscapeText(author)
		data.AuthorURL = telegramhtml.EscapeAttribute(giteaURL + author)
	}

	comment := derefStr(nt.CommentText)
	if comment == "" {
		return formattedMessage{Text: m.Notification(data)}
	}
	// Extract attachments before converting the rest of the
	// comment: current Gitea writes relative destinations such as
	// `![image.png](attachments/<uuid>)` and
	// `[file.xlsx](attachments/<uuid>)`, older ones absolute
	// `/attachments/<uuid>` paths.
	replaced, attachments := replaceAttachments(m, comment, repoURL)

	data.HasComment = true
	data.Comment = telegramhtml.Render(replaced)
	return formattedMessage{
		Text:        m.Notification(data),
		Attachments: attachments,
	}
}

func replaceAttachments(m *localization.Catalog, text, repoURL string) (string, []AttachmentRef) {
	locs := reAttachment.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return text, nil
	}
	var b strings.Builder
	var attachments []AttachmentRef
	last := 0
	for _, loc := range locs {
		bang := text[loc[2]:loc[3]]
		label := text[loc[4]:loc[5]]
		dest := text[loc[6]:loc[7]]

		uuidLoc := reAttachmentUUID.FindStringSubmatchIndex(dest)
		if uuidLoc == nil {
			b.WriteString(text[last:loc[1]])
			last = loc[1]
			continue
		}
		uuid := dest[uuidLoc[2]:uuidLoc[3]]

		filename := strings.TrimSpace(label)
		if filename == "" {
			filename = "attachment-" + uuid
		}
		image := bang == "!" || reImageExtension.MatchString(filename)
		attachments = append(attachments, AttachmentRef{
			URL:      repoURL + "/attachments/" + uuid,
			Filename: filename,
			Image:    image,
		})
		b.WriteString(text[last:loc[0]])
		b.WriteString(m.Attachment(len(attachments), image))
		last = loc[1]
	}
	b.WriteString(text[last:])
	return b.String(), attachments
}
