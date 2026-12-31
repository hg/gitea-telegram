package main

//go:generate env UPDATE_CORPUS=1 go test -run TestGenerateCorpus -count=1 .

import (
	"fmt"
	"regexp"
	"strings"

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

func (m *messageCatalog) notificationType(nt *store.Notification) string {
	var ct int32 = -1
	if nt.CommentType != nil {
		ct = *nt.CommentType
	}
	switch ct {
	case store.CommentTypeComment:
		return m.commentEvent
	case store.CommentTypeReopen:
		if nt.IsPull {
			return m.pullReopenedEvent
		}
		return m.issueReopenedEvent
	case store.CommentTypeClose:
		if nt.IsPull {
			return m.pullCloseEvent
		}
		return m.issueCloseEvent
	case store.CommentTypeAssignees:
		return m.assignEvent
	case store.CommentTypeReviewRequest:
		return m.reviewRequestedEvent
	case store.CommentTypeDismissReview:
		return m.reviewDismissedEvent
	case store.CommentTypeReview:
		return m.reviewPostedEvent
	case store.CommentTypeCode:
		return m.codeCommentEvent
	case store.CommentTypeMergePull:
		return m.pullMergedEvent
	default:
		if nt.IssueClosed {
			if nt.IsPull {
				return m.pullClosed
			}
			return m.issueClosed
		}
		if nt.IsPull {
			return m.newPull
		}
		return m.newIssue
	}
}

func (m *messageCatalog) formatNotification(nt *store.Notification, giteaURL string) formattedMessage {
	repoURL := giteaURL + nt.RepoName
	data := notificationMessage{
		Repository:    telegramhtml.EscapeText(nt.RepoName),
		RepositoryURL: telegramhtml.EscapeAttribute(repoURL),
		IssueTitle:    telegramhtml.EscapeText(nt.IssueName),
		IssueURL:      telegramhtml.EscapeAttribute(fmt.Sprintf("%s/issues/%d", repoURL, nt.IssueIndex)),
		IssueNumber:   nt.IssueIndex,
		Event:         telegramhtml.EscapeText(m.notificationType(nt)),
	}
	if author := derefStr(nt.AuthorName); author != "" {
		data.Author = telegramhtml.EscapeText(author)
		data.AuthorURL = telegramhtml.EscapeAttribute(giteaURL + author)
	}

	comment := derefStr(nt.CommentText)
	if comment == "" {
		return formattedMessage{Text: m.notification(data)}
	}
	// Extract attachments before converting the rest of the
	// comment: current Gitea writes relative destinations such as
	// `![image.png](attachments/<uuid>)` and
	// `[file.xlsx](attachments/<uuid>)`, older ones absolute
	// `/attachments/<uuid>` paths.
	replaced, attachments := m.replaceAttachments(comment, repoURL)

	data.HasComment = true
	data.Comment = telegramhtml.Render(replaced)
	return formattedMessage{
		Text:        m.notification(data),
		Attachments: attachments,
	}
}

func (m *messageCatalog) replaceAttachments(text, repoURL string) (string, []AttachmentRef) {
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
		render := m.fileAttachment
		if image {
			render = m.imageAttachment
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(render(attachmentMessage{Number: len(attachments)}))
		last = loc[1]
	}
	b.WriteString(text[last:])
	return b.String(), attachments
}
