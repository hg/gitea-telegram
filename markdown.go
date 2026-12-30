package main

// Markdown (Gitea-flavoured, via goldmark — the same parser Gitea
// itself uses) -> Telegram HTML renderer, constrained to Telegram's
// HTML subset: only b/i/s/code/pre/blockquote/a are emitted, all
// text and attribute values are escaped, and a final tag-balance
// pass guarantees unbalanced user HTML can never produce a
// Telegram "can't parse entities" rejection.

// Regenerate the golden corpus (corpus/expected.json) from cases.json:
//
//go:generate env UPDATE_CORPUS=1 go test -run TestGenerateCorpus -count=1 .

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ea "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

func escapeHtml(s string) string {
	return htmlEscaper.Replace(s)
}

func escapeAttr(s string) string {
	return strings.ReplaceAll(escapeHtml(s), `"`, "&quot;")
}

// decodeMarkdownText resolves backslash escapes and HTML entities
// in a raw source text segment, in a single left-to-right pass (so
// an escaped \& does not start an entity). The result is plain
// text; callers re-escape it for Telegram, so &amp; in the source
// displays as & instead of double-escaping to &amp;amp;.
func decodeMarkdownText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\\' && i+1 < len(s) && util.IsPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if c == '&' {
			if semi := strings.IndexByte(s[i:], ';'); semi > 0 && semi <= 10 {
				if decoded := html.UnescapeString(s[i : i+semi+1]); decoded != s[i:i+semi+1] {
					b.WriteString(decoded)
					i += semi + 1
					continue
				}
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

var (
	reStripTags        = regexp.MustCompile(`<\/?[a-zA-Z][^>]*>`)
	reBrTag            = regexp.MustCompile(`(?i)^<br\b`)
	reDetailsOpenTag   = regexp.MustCompile(`(?i)^<details\b`)
	reDetailsCloseTag  = regexp.MustCompile(`(?i)^</details`)
	reSummaryOpenTag   = regexp.MustCompile(`(?i)^<summary\b`)
	reSummaryCloseTag  = regexp.MustCompile(`(?i)^</summary`)
	reDetailsAnywhere  = regexp.MustCompile(`(?i)<details\b`)
	reDetailsCloseAny  = regexp.MustCompile(`(?i)</details\s*>`)
	reDetailsOpenAny   = regexp.MustCompile(`(?i)<details\b[^>]*>`)
	reSummaryElement   = regexp.MustCompile(`(?is)<summary[^>]*>(.*?)</summary\s*>`)
	reSummaryAny       = regexp.MustCompile(`(?is)<summary[^>]*>`)
	reTableTag         = regexp.MustCompile(`(?i)<table\b`)
	reTableRow         = regexp.MustCompile(`(?is)<tr[^>]*>(.*?)</tr\s*>`)
	reTableCell        = regexp.MustCompile(`(?is)<(?:td|th)[^>]*>(.*?)</(?:td|th)\s*>`)
	reBrAnywhere       = regexp.MustCompile(`(?i)<br\s*\/?>`)
	reBlockLevelTag    = regexp.MustCompile(`(?i)<\/?(p|div|li|ul|ol|tr|h[1-6])\b[^>]*>`)
	reCollapseNewlines = regexp.MustCompile(`\n{3,}`)
	reLang             = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	reTelegramTag      = regexp.MustCompile(`<(/?)(b|i|s|code|pre|blockquote|a)(\s[^>]*)?>`)
)

func stripTags(s string) string {
	return reStripTags.ReplaceAllString(s, "")
}

func collapseNewlines(s string) string {
	return reCollapseNewlines.ReplaceAllString(s, "\n\n")
}

func inlineHtml(seg string) string {
	switch {
	case reBrTag.MatchString(seg):
		return "\n"
	case reDetailsOpenTag.MatchString(seg):
		return "<blockquote>"
	case reDetailsCloseTag.MatchString(seg):
		return "</blockquote>"
	case reSummaryOpenTag.MatchString(seg):
		return "<b>"
	case reSummaryCloseTag.MatchString(seg):
		return "</b>\n"
	default:
		return ""
	}
}

// balanceTelegramHTML drops stray closing tags and auto-closes any
// tags still open at the end, so the result is always well-nested
// Telegram HTML. Text content is escaped by construction, so a
// literal '<' in text can never be mistaken for a tag here.
func balanceTelegramHTML(s string) string {
	var out strings.Builder
	var stack []string
	last := 0
	matches := reTelegramTag.FindAllStringSubmatchIndex(s, -1)
	for _, m := range matches {
		out.WriteString(s[last:m[0]])
		tagText := s[m[0]:m[1]]
		closing := s[m[2]:m[3]] == "/"
		name := s[m[4]:m[5]]
		if !closing {
			out.WriteString(tagText)
			stack = append(stack, name)
		} else {
			idx := -1
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i] == name {
					idx = i
					break
				}
			}
			if idx >= 0 {
				for i := len(stack) - 1; i > idx; i-- {
					out.WriteString("</" + stack[i] + ">")
				}
				out.WriteString(tagText)
				stack = stack[:idx]
			}
			// Stray closer: drop it.
		}
		last = m[1]
	}
	out.WriteString(s[last:])
	for i := len(stack) - 1; i >= 0; i-- {
		out.WriteString("</" + stack[i] + ">")
	}
	return out.String()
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

// visibleUTF16Len excludes tags and counts entities after decoding,
// so formatting does not eat into the visible-text budget.
func visibleUTF16Len(s string) int {
	return utf16Len(html.UnescapeString(reTelegramTag.ReplaceAllString(s, "")))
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
			match := reTelegramTag.FindStringSubmatchIndex(tag)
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

type mdRenderer struct {
	src []byte
}

func markdownToTelegramHtml(raw string) string {
	src := []byte(raw)
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	doc := md.Parser().Parse(text.NewReader(src))
	r := &mdRenderer{src: src}
	parts := r.blockPartsFromChildren(doc)
	out := strings.Join(parts, "\n\n")
	out = collapseNewlines(out)
	out = strings.TrimSpace(out)
	return balanceTelegramHTML(out)
}

func segmentString(seg text.Segment, src []byte) string {
	return string(seg.Value(src))
}

func segmentsText(segs *text.Segments, src []byte) string {
	var b strings.Builder
	for i := 0; i < segs.Len(); i++ {
		seg := segs.At(i)
		b.WriteString(segmentString(seg, src))
	}
	return b.String()
}

func childrenOf(n ast.Node) []ast.Node {
	var out []ast.Node
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, c)
	}
	return out
}

func (r *mdRenderer) blockPartsFromChildren(parent ast.Node) []string {
	return r.blockParts(childrenOf(parent))
}

func summaryHead(summary string) string {
	textOnly := strings.TrimSpace(stripTags(summary))
	if textOnly == "" {
		return ""
	}
	rendered := markdownToTelegramHtml(textOnly)
	if rendered == "" {
		return ""
	}
	return "<b>" + rendered + "</b>\n"
}

func extractSummary(raw string) string {
	m := reSummaryElement.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	return m[1]
}

// removeFirstMatch deletes the first match of re in s. Used for
// <details>/<summary> stripping: only the outermost (first) element
// is removed, so nested <details> survive and are rendered by the
// recursive markdownToTelegramHtml call on the remainder.
func removeFirstMatch(re *regexp.Regexp, s string) string {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[:loc[0]] + s[loc[1]:]
}

func removeFirstSummaryElement(raw string) string {
	return removeFirstMatch(reSummaryElement, raw)
}

// blockParts renders a sequence of sibling block nodes, handling
// multi-block <details> elements (goldmark splits them at blank
// lines into separate HTMLBlocks) by wrapping everything between
// <details> and </details> in one blockquote.
func (r *mdRenderer) blockParts(children []ast.Node) []string {
	var parts []string
	i := 0
	for i < len(children) {
		ch := children[i]
		if hb, ok := ch.(*ast.HTMLBlock); ok {
			raw := segmentsText(hb.Lines(), r.src)
			if reDetailsAnywhere.MatchString(raw) && !reDetailsCloseAny.MatchString(raw) {
				summary := extractSummary(raw)
				remainder := removeFirstSummaryElement(removeFirstMatch(reDetailsOpenAny, raw))
				var inner []string
				if strings.TrimSpace(stripTags(remainder)) != "" {
					if rendered := markdownToTelegramHtml(remainder); rendered != "" {
						inner = append(inner, rendered)
					}
				}
				i++
				trailing := ""
				for i < len(children) {
					nxt := children[i]
					if hb2, ok := nxt.(*ast.HTMLBlock); ok {
						raw2 := segmentsText(hb2.Lines(), r.src)
						if loc := reDetailsCloseAny.FindStringIndex(raw2); loc != nil {
							before, after := raw2[:loc[0]], raw2[loc[1]:]
							if strings.TrimSpace(stripTags(before)) != "" {
								if rendered := markdownToTelegramHtml(before); rendered != "" {
									inner = append(inner, rendered)
								}
							}
							if strings.TrimSpace(stripTags(after)) != "" {
								trailing = markdownToTelegramHtml(after)
							}
							i++
							break
						}
						if summary == "" {
							if s := extractSummary(raw2); s != "" {
								summary = s
								rest := removeFirstSummaryElement(raw2)
								if strings.TrimSpace(stripTags(rest)) != "" {
									if rendered := markdownToTelegramHtml(rest); rendered != "" {
										inner = append(inner, rendered)
									}
								}
								i++
								continue
							}
						}
						if rendered := r.renderHTMLBlock(raw2); rendered != "" {
							inner = append(inner, rendered)
						}
						i++
						continue
					}
					if rendered := r.renderBlock(nxt); rendered != "" {
						inner = append(inner, rendered)
					}
					i++
				}
				if head := summaryHead(summary); head != "" || len(inner) > 0 {
					parts = append(parts, "<blockquote>"+head+strings.Join(inner, "\n\n")+"</blockquote>")
				}
				if trailing != "" {
					parts = append(parts, trailing)
				}
				continue
			}
		}
		if rendered := r.renderBlock(ch); rendered != "" {
			parts = append(parts, rendered)
		}
		i++
	}
	return parts
}

func (r *mdRenderer) renderHTMLBlock(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if reDetailsAnywhere.MatchString(trimmed) {
		summary := extractSummary(trimmed)
		inner := removeFirstSummaryElement(trimmed)
		inner = removeFirstMatch(reDetailsOpenAny, inner)
		inner = removeFirstMatch(reDetailsCloseAny, inner)
		head := summaryHead(summary)
		rendered := markdownToTelegramHtml(inner)
		if head == "" && rendered == "" {
			return ""
		}
		return "<blockquote>" + head + rendered + "</blockquote>"
	}
	if reTableTag.MatchString(trimmed) {
		var rows [][]string
		for _, tr := range reTableRow.FindAllStringSubmatch(trimmed, -1) {
			var cells []string
			for _, c := range reTableCell.FindAllStringSubmatch(tr[1], -1) {
				cells = append(cells, strings.Join(strings.Fields(stripTags(c[1])), " "))
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
		}
		if len(rows) > 0 {
			if pre := renderPreTable(rows); pre != "" {
				return pre
			}
			escaped := make([]string, len(rows))
			for i, row := range rows {
				escaped[i] = strings.Join(row, " · ")
			}
			return escapeHtml(strings.Join(escaped, "\n"))
		}
	}
	cleaned := reBlockLevelTag.ReplaceAllString(trimmed, "\n")
	cleaned = reBrAnywhere.ReplaceAllString(cleaned, "\n")
	cleaned = escapeHtml(stripTags(cleaned))
	return strings.TrimSpace(collapseNewlines(cleaned))
}

func (r *mdRenderer) renderBlock(n ast.Node) string {
	switch t := n.(type) {
	case *ast.Heading:
		inner := r.inlineChildren(n)
		if inner == "" {
			return ""
		}
		return "<b>" + inner + "</b>"
	case *ast.Paragraph, *ast.TextBlock:
		return r.inlineChildren(n)
	case *ast.Blockquote:
		inner := strings.Join(r.blockPartsFromChildren(n), "\n\n")
		if inner == "" {
			return ""
		}
		return "<blockquote>" + inner + "</blockquote>"
	case *ast.List:
		return r.renderList(t)
	case *ast.FencedCodeBlock:
		lang := string(t.Language(r.src))
		content := strings.TrimRight(segmentsText(t.Lines(), r.src), "\n")
		if content == "" {
			return ""
		}
		inner := escapeHtml(content)
		if reLang.MatchString(lang) {
			return fmt.Sprintf(`<pre><code class="language-%s">%s</code></pre>`, lang, inner)
		}
		return "<pre>" + inner + "</pre>"
	case *ast.CodeBlock:
		content := strings.TrimRight(segmentsText(t.Lines(), r.src), "\n")
		if content == "" {
			return ""
		}
		return "<pre>" + escapeHtml(content) + "</pre>"
	case *ast.ThematicBreak:
		return "──────────"
	case *ast.HTMLBlock:
		return r.renderHTMLBlock(segmentsText(t.Lines(), r.src))
	case *ea.Table:
		return r.renderTable(t)
	default:
		if n.FirstChild() != nil {
			return r.inlineChildren(n)
		}
		return ""
	}
}

// itemTaskCheckbox returns the task checkbox of a list item itself:
// only a checkbox among the direct inline children of the item's
// first paragraph/text block counts. Checkboxes nested deeper (in a
// nested list or a blockquote inside the item) belong to those nested
// items, not to this one.
func itemTaskCheckbox(item ast.Node) *ea.TaskCheckBox {
	for c := item.FirstChild(); c != nil; c = c.NextSibling() {
		switch c.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			for ic := c.FirstChild(); ic != nil; ic = ic.NextSibling() {
				if cb, ok := ic.(*ea.TaskCheckBox); ok {
					return cb
				}
			}
			return nil
		default:
			return nil
		}
	}
	return nil
}

func (r *mdRenderer) renderList(list *ast.List) string {
	joiner := "\n"
	if !list.IsTight {
		joiner = "\n\n"
	}
	var lines []string
	idx := 0
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		var marker string
		if cb := itemTaskCheckbox(item); cb != nil {
			if cb.IsChecked {
				marker = "☑ "
			} else {
				marker = "☐ "
			}
		} else if list.IsOrdered() {
			marker = fmt.Sprintf("%d. ", list.Start+idx)
		} else {
			marker = "• "
		}
		body := strings.Join(r.blockPartsFromChildren(item), joiner)
		if body == "" {
			lines = append(lines, strings.TrimSpace(marker))
		} else {
			bodyLines := strings.Split(body, "\n")
			var b strings.Builder
			b.WriteString(marker + bodyLines[0])
			for _, l := range bodyLines[1:] {
				b.WriteString("\n")
				if l != "" {
					b.WriteString("  " + l)
				}
			}
			lines = append(lines, b.String())
		}
		idx++
	}
	return strings.Join(lines, "\n")
}

func renderPreTable(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	widths := make([]int, cols)
	for i := 0; i < cols; i++ {
		max := 0
		for _, row := range rows {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			if n := utf8.RuneCountInString(cell); n > max {
				max = n
			}
		}
		widths[i] = max
	}
	total := 0
	for _, w := range widths {
		total += w
	}
	if cols > 0 {
		total += (cols - 1) * 2
	}
	if total > 72 {
		return ""
	}
	var lines []string
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = cell + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell))
		}
		lines = append(lines, strings.TrimRight(strings.Join(cells, "  "), " "))
	}
	return "<pre>" + escapeHtml(strings.Join(lines, "\n")) + "</pre>"
}

func (r *mdRenderer) renderTable(table *ea.Table) string {
	var textRows [][]string
	var formattedRows [][]string
	for rowNode := table.FirstChild(); rowNode != nil; rowNode = rowNode.NextSibling() {
		var textRow, formattedRow []string
		for cell := rowNode.FirstChild(); cell != nil; cell = cell.NextSibling() {
			if _, ok := cell.(*ea.TableCell); !ok {
				continue
			}
			textRow = append(textRow, strings.TrimSpace(strings.ReplaceAll(r.inlineTextChildren(cell), "\n", " ")))
			formattedRow = append(formattedRow, r.inlineChildren(cell))
		}
		if len(textRow) > 0 {
			textRows = append(textRows, textRow)
			formattedRows = append(formattedRows, formattedRow)
		}
	}
	if pre := renderPreTable(textRows); pre != "" {
		return pre
	}
	var lines []string
	for _, row := range formattedRows {
		lines = append(lines, strings.Join(row, " · "))
	}
	return strings.Join(lines, "\n")
}

func (r *mdRenderer) inlineChildren(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(r.renderInline(c))
	}
	return b.String()
}

// codeText returns the raw (unescaped-markdown) text of a code span.
func (r *mdRenderer) codeText(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch t := c.(type) {
		case *ast.Text:
			b.WriteString(segmentString(t.Segment, r.src))
			if t.HardLineBreak() {
				b.WriteString("\n")
			} else if t.SoftLineBreak() {
				b.WriteString(" ")
			}
		case *ast.String:
			b.WriteString(string(t.Value))
		default:
			b.WriteString(r.codeText(c))
		}
	}
	return b.String()
}

func unescapeTextNode(t *ast.Text, src []byte) string {
	v := segmentString(t.Segment, src)
	if !t.IsRaw() {
		v = decodeMarkdownText(v)
	}
	return v
}

func (r *mdRenderer) renderInline(n ast.Node) string {
	switch t := n.(type) {
	case *ast.Text:
		out := escapeHtml(unescapeTextNode(t, r.src))
		if t.HardLineBreak() || t.SoftLineBreak() {
			out += "\n"
		}
		return out
	case *ast.String:
		v := string(t.Value)
		if !t.IsCode() && !t.IsRaw() {
			v = decodeMarkdownText(string(t.Value))
		}
		return escapeHtml(v)
	case *ast.CodeSpan:
		text := r.codeText(n)
		if text == "" {
			return ""
		}
		return "<code>" + escapeHtml(text) + "</code>"
	case *ast.Emphasis:
		inner := r.inlineChildren(n)
		if inner == "" {
			return ""
		}
		if t.Level == 2 {
			return "<b>" + inner + "</b>"
		}
		return "<i>" + inner + "</i>"
	case *ea.Strikethrough:
		inner := r.inlineChildren(n)
		if inner == "" {
			return ""
		}
		return "<s>" + inner + "</s>"
	case *ast.Link:
		dest := html.UnescapeString(string(t.Destination))
		label := r.inlineChildren(n)
		if label == "" {
			label = escapeHtml(dest)
		}
		if dest == "" || label == "" {
			return label
		}
		return `<a href="` + escapeAttr(dest) + `">` + label + `</a>`
	case *ast.Image:
		dest := html.UnescapeString(string(t.Destination))
		label := r.inlineTextChildren(n)
		if label == "" {
			label = dest
		}
		if dest == "" {
			return escapeHtml(label)
		}
		return `<a href="` + escapeAttr(dest) + `">` + escapeHtml(label) + `</a>`
	case *ast.AutoLink:
		url := html.UnescapeString(string(t.URL(r.src)))
		if t.AutoLinkType == ast.AutoLinkEmail {
			// goldmark returns the bare address; Telegram needs a scheme.
			url = "mailto:" + url
		}
		label := string(t.Label(r.src))
		if label == "" {
			label = url
		}
		return `<a href="` + escapeAttr(url) + `">` + escapeHtml(label) + `</a>`
	case *ast.RawHTML:
		var b strings.Builder
		segs := t.Segments
		for i := 0; i < segs.Len(); i++ {
			seg := segs.At(i)
			b.WriteString(inlineHtml(segmentString(seg, r.src)))
		}
		return b.String()
	case *ea.TaskCheckBox:
		// Rendered as the list marker by renderList.
		return ""
	default:
		if n.FirstChild() != nil {
			return r.inlineChildren(n)
		}
		return ""
	}
}

func (r *mdRenderer) inlineTextChildren(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(r.inlineTextNode(c))
	}
	return b.String()
}

func (r *mdRenderer) inlineTextNode(n ast.Node) string {
	switch t := n.(type) {
	case *ast.Text:
		out := unescapeTextNode(t, r.src)
		if t.HardLineBreak() || t.SoftLineBreak() {
			out += "\n"
		}
		return out
	case *ast.String:
		v := string(t.Value)
		if !t.IsCode() && !t.IsRaw() {
			v = decodeMarkdownText(string(t.Value))
		}
		return v
	case *ast.CodeSpan:
		return r.codeText(n)
	case *ast.Image:
		label := r.inlineTextChildren(n)
		if label == "" {
			return string(t.Destination)
		}
		return label
	case *ast.AutoLink:
		label := string(t.Label(r.src))
		if label == "" {
			return string(t.URL(r.src))
		}
		return label
	case *ast.RawHTML:
		return ""
	case *ea.TaskCheckBox:
		return ""
	default:
		return r.inlineTextChildren(n)
	}
}
