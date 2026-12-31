package main

import (
	"fmt"
	"regexp"
	"strings"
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

func formatType(nt *Notification) string {
	var ct int32 = -1
	if nt.CommentType != nil {
		ct = *nt.CommentType
	}
	switch ct {
	case CommentTypeComment:
		return "Комментарий"
	case CommentTypeReopen:
		if nt.IsPull {
			return "PR переоткрыт"
		}
		return "Задача переоткрыта"
	case CommentTypeClose:
		if nt.IsPull {
			return "Закрыт PR"
		}
		return "Закрыта задача"
	case CommentTypeAssignees:
		return "Назначен ответственный"
	case CommentTypeReviewRequest:
		return "Запрос review"
	case CommentTypeDismissReview:
		return "Ваш review отклонён"
	case CommentTypeReview:
		return "Опубликован review"
	case CommentTypeCode:
		return "Комментарий к коду"
	case CommentTypeMergePull:
		return "PR слит"
	default:
		if nt.IssueClosed {
			if nt.IsPull {
				return "PR закрыт"
			}
			return "Задача закрыта"
		}
		if nt.IsPull {
			return "Новый PR"
		}
		return "Новая задача"
	}
}

func formatHeader(nt *Notification, giteaURL string) (repoURL, header string) {
	repoURL = giteaURL + nt.RepoName
	issueURL := repoURL + "/issues/" + fmt.Sprint(nt.IssueIndex)
	authorURL := giteaURL + derefStr(nt.AuthorName)

	repo := `<a href="` + escapeAttr(repoURL) + `">` + escapeHtml(nt.RepoName) + `</a>`
	authorPart := ""
	if nt.AuthorName != nil && *nt.AuthorName != "" {
		authorPart = ` от <a href="` + escapeAttr(authorURL) + `">` + escapeHtml(*nt.AuthorName) + `</a>`
	}
	issue := `<a href="` + escapeAttr(issueURL) + `">#` + fmt.Sprint(nt.IssueIndex) + ` «` + escapeHtml(nt.IssueName) + `»</a>`

	header = fmt.Sprintf("в %s%s\n<b>%s:</b> %s", repo, authorPart, escapeHtml(formatType(nt)), issue)
	return repoURL, header
}

func formatMessage(nt *Notification, giteaURL string) formattedMessage {
	repoURL, header := formatHeader(nt, giteaURL)

	if nt.CommentText == nil || *nt.CommentText == "" {
		return formattedMessage{Text: fmt.Sprintf("🔔 %s", header)}
	}

	var attachments []AttachmentRef

	// Extract attachments before converting the rest of the
	// comment: current Gitea writes relative destinations such as
	// `![image.png](attachments/<uuid>)` and
	// `[file.xlsx](attachments/<uuid>)`, older ones absolute
	// `/attachments/<uuid>` paths.
	replaced := replaceAttachments(*nt.CommentText, repoURL, &attachments)

	comment := markdownToTelegramHtml(replaced)
	return formattedMessage{
		Text:        fmt.Sprintf("💭 %s\n\n%s", header, comment),
		Attachments: attachments,
	}
}

func replaceAttachments(text, repoURL string, attachments *[]AttachmentRef) string {
	locs := reAttachment.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return text
	}
	var b strings.Builder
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
		*attachments = append(*attachments, AttachmentRef{
			URL:      repoURL + "/attachments/" + uuid,
			Filename: filename,
			Image:    image,
		})
		kind := "файл"
		if image {
			kind = "изображение"
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(fmt.Sprintf("(%s ↓ №%d)", kind, len(*attachments)))
		last = loc[1]
	}
	b.WriteString(text[last:])
	return b.String()
}
