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

func (m *messageCatalog) notificationHeader(nt *store.Notification, giteaURL, repoURL string) string {
	issueURL := repoURL + "/issues/" + fmt.Sprint(nt.IssueIndex)

	repo := `<a href="` + telegramhtml.EscapeAttribute(repoURL) + `">` + telegramhtml.EscapeText(nt.RepoName) + `</a>`
	authorPart := ""
	if author := derefStr(nt.AuthorName); author != "" {
		link := `<a href="` + telegramhtml.EscapeAttribute(giteaURL+author) + `">` + telegramhtml.EscapeText(author) + `</a>`
		authorPart = fmt.Sprintf(m.notificationAuthorFormat, link)
	}
	issueLabel := fmt.Sprintf(m.notificationIssueFormat, nt.IssueIndex, telegramhtml.EscapeText(nt.IssueName))
	issue := `<a href="` + telegramhtml.EscapeAttribute(issueURL) + `">` + issueLabel + `</a>`

	return fmt.Sprintf(m.notificationHeaderFormat, repo, authorPart, telegramhtml.EscapeText(m.notificationType(nt)), issue)
}

func (m *messageCatalog) formatNotification(nt *store.Notification, giteaURL string) formattedMessage {
	repoURL := giteaURL + nt.RepoName
	header := m.notificationHeader(nt, giteaURL, repoURL)

	if nt.CommentText == nil || *nt.CommentText == "" {
		return formattedMessage{Text: fmt.Sprintf("🔔 %s", header)}
	}

	// Extract attachments before converting the rest of the
	// comment: current Gitea writes relative destinations such as
	// `![image.png](attachments/<uuid>)` and
	// `[file.xlsx](attachments/<uuid>)`, older ones absolute
	// `/attachments/<uuid>` paths.
	replaced, attachments := m.replaceAttachments(*nt.CommentText, repoURL)

	comment := telegramhtml.Render(replaced)
	return formattedMessage{
		Text:        fmt.Sprintf("💭 %s\n\n%s", header, comment),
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
		format := m.fileAttachmentFormat
		if image {
			format = m.imageAttachmentFormat
		}
		b.WriteString(text[last:loc[0]])
		fmt.Fprintf(&b, format, len(attachments))
		last = loc[1]
	}
	b.WriteString(text[last:])
	return b.String(), attachments
}
