package main

// Goldmark parses Gitea-flavoured Markdown. The renderer emits only
// Telegram's HTML subset and never copies raw HTML or its attributes.

//go:generate env UPDATE_CORPUS=1 go test -run TestGenerateCorpus -count=1 .

import (
	"bufio"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ea "github.com/yuin/goldmark/extension/ast"
	goldhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	xhtml "golang.org/x/net/html"
)

var (
	htmlEscaper    = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	reLang         = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	// A summary becomes bold text followed by a newline only if it has content.
	reFormattingTag = regexp.MustCompile(`<(/?)(b|i|s|code|pre|blockquote|a|summary)(\s[^>]*)?>`)
)

func escapeHtml(s string) string {
	return htmlEscaper.Replace(s)
}

func escapeAttr(s string) string {
	return strings.ReplaceAll(escapeHtml(s), `"`, "&quot;")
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

// utf16Len counts UTF-16 code units, including two for astral runes.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func visibleUTF16Len(s string) int {
	return utf16Len(telegramPlainText(s))
}

const (
	truncationMarker = "\n… (обрезано)"
	// The Bot API checks this byte limit before parsing markup.
	telegramMaxTextBytes = 32 * 1024
)

// truncateTelegramText takes balanced HTML from the notification renderer.
// It leaves messages that fit both limits alone, and otherwise reserves
// space for closing tags and an unformatted truncation marker.
func truncateTelegramText(s string, limit int) string {
	if len(s) <= telegramMaxTextBytes && visibleUTF16Len(s) <= limit {
		return s
	}
	marker := truncationMarker
	if limit <= utf16Len(marker) {
		marker = ""
	}
	visibleBudget := limit - utf16Len(marker)
	byteBudget := telegramMaxTextBytes - len(marker)

	var visible, closingBytes int
	var textEnd, textUnits, wordEnd, wordUnits int
	scanEnd := min(len(s), byteBudget)
	for offset := 0; offset < scanEnd; {
		if s[offset] == '<' {
			// Attribute values are escaped, so the first '>' ends the tag.
			tagEnd := strings.IndexByte(s[offset:scanEnd], '>')
			if tagEnd < 0 {
				break
			}
			tag := s[offset : offset+tagEnd+1]
			match := reFormattingTag.FindStringSubmatchIndex(tag)
			if match == nil {
				break
			}
			closerSize := len("</>") + match[5] - match[4]
			if strings.HasPrefix(tag, "</") {
				closingBytes -= closerSize
			} else {
				closingBytes += closerSize
			}
			offset += len(tag)
			if offset+closingBytes > byteBudget {
				break
			}
			continue
		}

		size, units, space := telegramTextToken(s[offset:])
		if space {
			wordEnd, wordUnits = textEnd, textUnits
		}
		if visible+units > visibleBudget || offset+size+closingBytes > byteBudget {
			break
		}
		offset += size
		visible += units
		if !space {
			textEnd, textUnits = offset, visible
		}
	}

	// Prefer a nearby word or line boundary. An early separator must not
	// force the rest of a long paragraph out of the message.
	const maxWordBacktrack = 32
	if wordEnd > 0 && textUnits-wordUnits <= min(maxWordBacktrack, visibleBudget/10) {
		textEnd = wordEnd
	}
	if textEnd == 0 {
		return strings.TrimSpace(marker)
	}
	return balanceTelegramHTML(s[:textEnd]) + marker
}

// telegramTextToken measures one escaped text rune or entity without
// allowing a cut through a UTF-8 sequence or an entity.
func telegramTextToken(s string) (size, units int, space bool) {
	if s[0] == '&' {
		if semi := strings.IndexByte(s[:min(len(s), 41)], ';'); semi > 0 {
			entity := s[:semi+1]
			if decoded := html.UnescapeString(entity); decoded != entity {
				return len(entity), utf16Len(decoded), strings.TrimSpace(decoded) == ""
			}
		}
	}
	r, size := utf8.DecodeRuneInString(s)
	if r > 0xFFFF {
		return size, 2, false
	}
	return size, 1, unicode.IsSpace(r)
}

type markdownRenderer struct {
	src          []byte
	detailsDepth int
}

func markdownToTelegramHtml(raw string) string {
	r := markdownRenderer{src: []byte(raw)}
	doc := markdownParser.Parse(text.NewReader(r.src))
	return strings.TrimSpace(balanceTelegramHTML(strings.TrimSpace(r.children(doc, "\n\n"))))
}

func (r *markdownRenderer) children(parent ast.Node, separator string) string {
	var out strings.Builder
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if part := r.render(child); part != "" {
			if out.Len() != 0 {
				out.WriteString(separator)
			}
			out.WriteString(part)
		}
	}
	return out.String()
}

func wrap(tag, body string) string {
	if body == "" {
		return ""
	}
	return "<" + tag + ">" + body + "</" + tag + ">"
}

func renderLink(target, label string) string {
	if label == "" {
		label = escapeHtml(target)
	}
	if target == "" {
		return label
	}
	return `<a href="` + escapeAttr(target) + `">` + label + `</a>`
}

func renderText(value []byte, literal bool) string {
	s := string(value)
	if literal {
		return escapeHtml(s)
	}
	if !strings.ContainsAny(s, "\\<>&\x00") {
		return s
	}
	var out strings.Builder
	writer := bufio.NewWriterSize(&out, 128)
	goldhtml.DefaultWriter.Write(writer, value)
	_ = writer.Flush()
	return out.String()
}

func (r *markdownRenderer) render(node ast.Node) string {
	switch n := node.(type) {
	case *ast.Heading:
		return wrap("b", r.children(n, ""))
	case *ast.Blockquote:
		return wrap("blockquote", r.children(n, "\n\n"))
	case *ast.List:
		return r.list(n)
	case *ast.CodeBlock:
		return wrap("pre", escapeHtml(strings.TrimRight(string(n.Lines().Value(r.src)), "\n")))
	case *ast.FencedCodeBlock:
		body := escapeHtml(strings.TrimRight(string(n.Lines().Value(r.src)), "\n"))
		if lang := string(n.Language(r.src)); body != "" && reLang.MatchString(lang) {
			body = `<code class="language-` + lang + `">` + body + "</code>"
		}
		return wrap("pre", body)
	case *ast.ThematicBreak:
		return "──────────"
	case *ea.Table:
		var rows [][]string
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			var cells []string
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cells = append(cells, r.children(cell, ""))
			}
			rows = append(rows, cells)
		}
		return renderTable(rows)
	case *ast.Text:
		body := renderText(n.Value(r.src), n.IsRaw())
		if n.HardLineBreak() || n.SoftLineBreak() {
			body += "\n"
		}
		return body
	case *ast.String:
		return renderText(n.Value, n.IsRaw() || n.IsCode())
	case *ast.CodeSpan:
		var body strings.Builder
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			line := string(child.(*ast.Text).Value(r.src)) // Goldmark code spans contain text segments.
			body.WriteString(strings.ReplaceAll(line, "\n", " "))
		}
		return wrap("code", escapeHtml(body.String()))
	case *ast.Emphasis:
		if n.Level == 2 {
			return wrap("b", r.children(n, ""))
		}
		return wrap("i", r.children(n, ""))
	case *ea.Strikethrough:
		return wrap("s", r.children(n, ""))
	case *ast.Link:
		return renderLink(html.UnescapeString(string(n.Destination)), r.children(n, ""))
	case *ast.Image:
		label := escapeHtml(telegramPlainText(r.children(n, "")))
		return renderLink(html.UnescapeString(string(n.Destination)), label)
	case *ast.AutoLink:
		target := html.UnescapeString(string(n.URL(r.src)))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(target), "mailto:") {
			target = "mailto:" + target
		}
		return renderLink(target, escapeHtml(string(n.Label(r.src))))
	case *ast.HTMLBlock:
		raw := n.Lines().Value(r.src)
		if n.HasClosure() {
			raw = append(raw, n.ClosureLine.Value(r.src)...)
		}
		return r.rawHTML(string(raw), true)
	case *ast.RawHTML:
		return r.rawHTML(string(n.Segments.Value(r.src)), false)
	default:
		return r.children(n, "")
	}
}

func (r *markdownRenderer) list(list *ast.List) string {
	separator := "\n\n"
	if list.IsTight {
		separator = "\n"
	}
	var items []string
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "• "
		if list.IsOrdered() {
			marker = strconv.Itoa(list.Start+len(items)) + ". "
		}
		// Goldmark puts task checkboxes at the start of the item's text.
		if first := item.FirstChild(); first != nil {
			if task, ok := first.FirstChild().(*ea.TaskCheckBox); ok {
				marker = "☐ "
				if task.IsChecked {
					marker = "☑ "
				}
			}
		}
		body := r.children(item, separator)
		if body == "" {
			items = append(items, strings.TrimSpace(marker))
			continue
		}
		lines := strings.Split(body, "\n")
		lines[0] = marker + lines[0]
		for i := 1; i < len(lines); i++ {
			if lines[i] != "" {
				lines[i] = "  " + lines[i]
			}
		}
		items = append(items, strings.Join(lines, "\n"))
	}
	return strings.Join(items, "\n")
}

// Compact tables fit in a monospaced block. Wide ones keep their
// formatting and links and use a separator instead of padding.
func renderTable(rows [][]string) string {
	var widths []int
	plain := make([][]string, len(rows))
	for i, row := range rows {
		plain[i] = make([]string, len(row))
		if len(row) > len(widths) {
			widths = append(widths, make([]int, len(row)-len(widths))...)
		}
		for j, cell := range row {
			value := strings.TrimSpace(strings.ReplaceAll(telegramPlainText(cell), "\n", " "))
			plain[i][j] = value
			widths[j] = max(widths[j], utf8.RuneCountInString(value))
		}
	}
	total := 2 * (len(widths) - 1)
	for _, width := range widths {
		total += width
	}
	lines := make([]string, len(rows))
	if total > 72 {
		for i, row := range rows {
			lines[i] = strings.Join(row, " · ")
		}
		return strings.Join(lines, "\n")
	}
	for i, row := range plain {
		for j, cell := range row {
			row[j] += strings.Repeat(" ", widths[j]-utf8.RuneCountInString(cell))
		}
		lines[i] = strings.TrimRight(strings.Join(row, "  "), " ")
	}
	return wrap("pre", escapeHtml(strings.Join(lines, "\n")))
}

// Goldmark leaves HTML blocks opaque and may split a details section
// into several nodes. Map its tags as they occur in document order.
func (r *markdownRenderer) rawHTML(raw string, block bool) string {
	tokenizer := xhtml.NewTokenizer(strings.NewReader(raw))
	var out strings.Builder
	depth := r.detailsDepth
	for kind := tokenizer.Next(); kind != xhtml.ErrorToken; kind = tokenizer.Next() {
		switch kind {
		case xhtml.TextToken:
			source := string(tokenizer.Raw())
			body := strings.TrimSpace(source)
			// Markdown in a details block with no blank lines may still
			// be in the opaque HTML node. Parse only its text, never tags.
			if block && r.detailsDepth > 0 && body != "" && !strings.ContainsRune(body, '<') {
				before, after, _ := strings.Cut(source, body)
				out.WriteString(before + markdownToTelegramHtml(body) + after)
			} else {
				out.WriteString(escapeHtml(string(tokenizer.Text())))
			}
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken:
			tag, _ := tokenizer.TagName()
			switch string(tag) {
			case "details":
				if kind == xhtml.StartTagToken {
					r.detailsDepth++
					out.WriteString("<blockquote>")
				} else if kind == xhtml.EndTagToken && r.detailsDepth > 0 {
					r.detailsDepth--
					out.WriteString("</blockquote>\n")
				}
			case "summary":
				if kind == xhtml.StartTagToken {
					out.WriteString("<summary>")
				} else if kind == xhtml.EndTagToken {
					out.WriteString("</summary>")
				}
			case "br", "p", "div", "li", "ul", "ol", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
				out.WriteByte('\n')
			case "table":
				if kind == xhtml.StartTagToken {
					out.WriteString(renderHTMLTable(tokenizer))
				}
			}
		}
	}
	result := out.String()
	if block {
		if depth == r.detailsDepth && strings.TrimSpace(telegramPlainText(result)) == "" {
			return ""
		}
		return strings.TrimSpace(result)
	}
	return result
}

func renderHTMLTable(tokenizer *xhtml.Tokenizer) string {
	var rows [][]string
	var row []string
	var cell, looseText strings.Builder
	inCell := false
	finishCell := func() {
		if inCell {
			row = append(row, escapeHtml(strings.Join(strings.Fields(cell.String()), " ")))
			cell.Reset()
			inCell = false
		}
	}
	finishRow := func() {
		finishCell()
		if len(row) > 0 {
			rows = append(rows, row)
			row = nil
		}
	}
table:
	for kind := tokenizer.Next(); kind != xhtml.ErrorToken; kind = tokenizer.Next() {
		switch kind {
		case xhtml.StartTagToken:
			tag, _ := tokenizer.TagName()
			switch string(tag) {
			case "tr":
				finishRow()
			case "td", "th":
				finishCell()
				inCell = true
			}
		case xhtml.TextToken:
			if inCell {
				cell.Write(tokenizer.Text())
			} else {
				looseText.Write(tokenizer.Text())
			}
		case xhtml.EndTagToken:
			tag, _ := tokenizer.TagName()
			switch string(tag) {
			case "td", "th":
				finishCell()
			case "tr":
				finishRow()
			case "table":
				break table
			}
		}
	}
	finishRow()
	return escapeHtml(strings.TrimSpace(looseText.String())) + renderTable(rows)
}
