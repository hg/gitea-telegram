package telegramhtml

import (
	"bufio"
	"html"
	"regexp"
	"strconv"
	"strings"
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
	markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	reLang         = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

type markdownRenderer struct {
	src          []byte
	detailsDepth int
}

// Render converts Gitea-flavoured Markdown to Telegram HTML without copying raw HTML.
func Render(raw string) string {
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
		label = EscapeText(target)
	}
	if target == "" {
		return label
	}
	return `<a href="` + EscapeAttribute(target) + `">` + label + `</a>`
}

func renderText(value []byte, literal bool) string {
	s := string(value)
	if literal {
		return EscapeText(s)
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
		return wrap("pre", EscapeText(strings.TrimRight(string(n.Lines().Value(r.src)), "\n")))
	case *ast.FencedCodeBlock:
		body := EscapeText(strings.TrimRight(string(n.Lines().Value(r.src)), "\n"))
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
		return wrap("code", EscapeText(body.String()))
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
		label := EscapeText(telegramPlainText(r.children(n, "")))
		return renderLink(html.UnescapeString(string(n.Destination)), label)
	case *ast.AutoLink:
		target := html.UnescapeString(string(n.URL(r.src)))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(target), "mailto:") {
			target = "mailto:" + target
		}
		return renderLink(target, EscapeText(string(n.Label(r.src))))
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
	return wrap("pre", EscapeText(strings.Join(lines, "\n")))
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
				out.WriteString(before + Render(body) + after)
			} else {
				out.WriteString(EscapeText(string(tokenizer.Text())))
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
			row = append(row, EscapeText(strings.Join(strings.Fields(cell.String()), " ")))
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
	return EscapeText(strings.TrimSpace(looseText.String())) + renderTable(rows)
}
