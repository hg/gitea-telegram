// Package telegramhtml renders Markdown into the Bot API's HTML subset.
package telegramhtml

import (
	"html"
	"regexp"
	"strings"
)

var (
	htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	// A summary becomes bold text followed by a newline only if it has content.
	reFormattingTag = regexp.MustCompile(`<(/?)(b|i|s|code|pre|blockquote|a|summary)(\s[^>]*)?>`)
)

// EscapeText escapes a plain text node.
func EscapeText(s string) string {
	return htmlEscaper.Replace(s)
}

// EscapeAttribute escapes a double-quoted attribute value.
func EscapeAttribute(s string) string {
	return strings.ReplaceAll(EscapeText(s), `"`, "&quot;")
}

func telegramPlainText(s string) string {
	return html.UnescapeString(reFormattingTag.ReplaceAllString(s, ""))
}

// balanceTelegramHTML drops empty entities and closes open formatting,
// including after truncation. Only the outermost blockquote is emitted.
func balanceTelegramHTML(s string) string {
	type openTag struct {
		name      string
		part      int
		textCount int
	}
	var parts []string
	var stack []openTag
	var quoteDepth, textCount int
	writeText := func(text string) {
		if text != "" {
			parts = append(parts, text)
			if strings.TrimSpace(html.UnescapeString(text)) != "" {
				textCount++
			}
		}
	}
	closeTag := func(tag openTag, summaryBreak bool) {
		if tag.part >= 0 {
			switch {
			case tag.textCount == textCount:
				parts[tag.part] = ""
			case tag.name == "summary":
				parts = append(parts, "</b>")
				if summaryBreak {
					parts = append(parts, "\n")
				}
			default:
				parts = append(parts, "</"+tag.name+">")
			}
		}
		if tag.name == "blockquote" {
			quoteDepth--
		}
	}
	last := 0
	for _, m := range reFormattingTag.FindAllStringSubmatchIndex(s, -1) {
		writeText(s[last:m[0]])
		last = m[1]
		name := s[m[4]:m[5]]
		if m[2] == m[3] {
			part := -1
			if name != "blockquote" || quoteDepth == 0 {
				part = len(parts)
				tag := s[m[0]:m[1]]
				if name == "summary" {
					tag = "<b>"
				}
				parts = append(parts, tag)
			}
			stack = append(stack, openTag{name, part, textCount})
			if name == "blockquote" {
				quoteDepth++
			}
			continue
		}
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].name == name {
				summaryBreak := name == "summary" && !strings.HasPrefix(s[last:], "\n")
				for j := len(stack) - 1; j >= i; j-- {
					closeTag(stack[j], j == i && summaryBreak)
				}
				stack = stack[:i]
				break
			}
		}
	}
	writeText(s[last:])
	for i := len(stack) - 1; i >= 0; i-- {
		closeTag(stack[i], false)
	}
	return strings.Join(parts, "")
}
