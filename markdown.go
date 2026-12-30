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

// utf16Len counts UTF-16 code units, matching Telegram's
// 4096-character message limit.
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

// maxSplitTagDepth caps how many nested tags are emitted per chunk
// when splitting; beyond it tags are flattened (text is kept).
const maxSplitTagDepth = 32

// splitTelegramText splits an over-long rendered message into
// chunks within limit UTF-16 units (split, don't retry forever).
//
// Splitting is tag- and entity-aware: tags are atomic tokens, cuts
// never land inside a tag or an &entity;, the length of the closing
// tags for everything emitted-but-still-open is reserved from the
// budget, and continuation chunks reopen the tags that were open at
// the cut. Every chunk therefore fits the limit and is balanced HTML
// on its own. Breaks prefer paragraph/line/word boundaries when one
// falls inside the fitting prefix.
//
// Pathological nesting (hundreds of nested blockquotes in a forged
// comment) cannot be reopened in full within the limit, so emission
// is capped at maxSplitTagDepth tags and a continuation chunk
// reopens only a prefix of the logical stack that fits (with room
// for text). Dropped tags lose their formatting but never their
// text; their closers are dropped as strays. A chunk that holds only
// tags is also avoided: opening tags never finish a chunk that has
// no text yet, so text is not starved behind a wall of opens.
func splitTelegramText(s string, limit int) []string {
	if utf16Len(s) <= limit {
		return []string{s}
	}

	type tok struct {
		text    string
		tag     bool
		name    string
		closing bool
	}
	var toks []tok
	last := 0
	for _, m := range reTelegramTag.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > last {
			toks = append(toks, tok{text: s[last:m[0]]})
		}
		toks = append(toks, tok{
			text:    s[m[0]:m[1]],
			tag:     true,
			name:    s[m[4]:m[5]],
			closing: s[m[2]:m[3]] == "/",
		})
		last = m[1]
	}
	if last < len(s) {
		toks = append(toks, tok{text: s[last:]})
	}

	// stack is the logical stack of currently open tags (matched by
	// closers); emitted is the sub-stack actually written into the
	// current chunk (reopened prefix plus tags opened within the
	// chunk). Only emitted tags consume budget and get closers.
	type openTag struct {
		id   int
		name string
		open string // full opening tag text, reused on reopen
	}
	var stack []openTag
	var emitted []openTag
	emittedReserve := 0 // UTF-16 length of closers for emitted tags
	nextID := 0

	var chunks []string
	var cur strings.Builder
	units := 0 // UTF-16 units in cur, excluding closers added at finish
	hasContent := false
	hasText := false

	closerLen := func(name string) int { return utf16Len("</" + name + ">") }
	emittedIndex := func(id int) int {
		for i := len(emitted) - 1; i >= 0; i-- {
			if emitted[i].id == id {
				return i
			}
		}
		return -1
	}

	startChunk := func() {
		cur.Reset()
		units = 0
		hasContent = false
		hasText = false
		emitted = emitted[:0]
		emittedReserve = 0
		// Reopen a fitting prefix of the logical stack, keeping room
		// for at least one text entity (the longest we generate is
		// "&quot;" / "&amp;") so a continuation chunk can make
		// progress with text even under deep nesting.
		for _, t := range stack {
			if len(emitted) >= maxSplitTagDepth {
				break
			}
			olen := utf16Len(t.open)
			if units+olen+emittedReserve+closerLen(t.name)+6 > limit {
				break
			}
			cur.WriteString(t.open)
			units += olen
			emittedReserve += closerLen(t.name)
			emitted = append(emitted, t)
		}
	}
	finishChunk := func() {
		for i := len(emitted) - 1; i >= 0; i-- {
			cur.WriteString("</" + emitted[i].name + ">")
		}
		chunks = append(chunks, cur.String())
		startChunk()
	}
	startChunk()

	for _, tk := range toks {
		if tk.tag && !tk.closing {
			entry := openTag{id: nextID, name: tk.name, open: tk.text}
			nextID++
			cost := utf16Len(tk.text)
			clen := closerLen(tk.name)
			fits := len(emitted) < maxSplitTagDepth && units+cost+emittedReserve+clen < limit
			if !fits && hasText && len(emitted) < maxSplitTagDepth {
				// Never finish a text-less chunk for an opening
				// tag: drop the tag instead (below) and let the
				// following text into this chunk.
				finishChunk()
				fits = len(emitted) < maxSplitTagDepth && units+cost+emittedReserve+clen < limit
			}
			stack = append(stack, entry)
			if fits || (units == 0 && !hasContent && len(emitted) == 0) {
				// The second clause only fires when a single tag
				// pair is wider than the whole limit: emit it
				// anyway so the stream always makes progress.
				cur.WriteString(tk.text)
				units += cost
				emittedReserve += clen
				hasContent = true
				emitted = append(emitted, entry)
			}
			continue
		}
		if tk.tag && tk.closing {
			idx := -1
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].name == tk.name {
					idx = i
					break
				}
			}
			if idx < 0 {
				continue // stray closer: drop it
			}
			// Tags above the match are implicitly closed: emit
			// closers for those of them actually emitted here.
			for j := len(stack) - 1; j > idx; j-- {
				if ei := emittedIndex(stack[j].id); ei >= 0 {
					closer := "</" + stack[j].name + ">"
					cur.WriteString(closer)
					units += utf16Len(closer)
					emittedReserve -= utf16Len(closer)
					emitted = append(emitted[:ei], emitted[ei+1:]...)
					hasContent = true
				}
			}
			if ei := emittedIndex(stack[idx].id); ei >= 0 {
				cur.WriteString(tk.text)
				units += utf16Len(tk.text)
				emittedReserve -= closerLen(tk.name)
				emitted = append(emitted[:ei], emitted[ei+1:]...)
				hasContent = true
			}
			// A closer for a dropped tag is dropped with it.
			stack = stack[:idx]
			continue
		}

		// Text token: emit in pieces that fit the remaining budget.
		text := tk.text
		for len(text) > 0 {
			avail := limit - units - emittedReserve
			if avail <= 0 {
				if hasContent {
					finishChunk()
					continue
				}
				avail = 1 // pathological tiny limit: still make progress
			}
			prefix := fitUTF16Prefix(text, avail)
			rest := text[len(prefix):]
			// Prefer a paragraph/line/word break inside the prefix.
			skip := 0
			if idx := strings.LastIndex(prefix, "\n\n"); idx > 0 {
				prefix, skip = prefix[:idx], 2
			} else if idx := strings.LastIndex(prefix, "\n"); idx > 0 {
				prefix, skip = prefix[:idx], 1
			} else if idx := strings.LastIndex(prefix, " "); idx > 0 {
				prefix, skip = prefix[:idx], 1
			} else {
				prefix = prefix[:entityBackoff(prefix)]
			}
			if prefix == "" {
				if hasContent {
					// Whole entity/piece does not fit here; retry
					// on a fresh chunk (reopened tags only).
					finishChunk()
					continue
				}
				// Nothing can fit on an untouched chunk (entity
				// wider than the budget): emit the whole next
				// entity/rune so we always progress.
				prefix = wholeEntityOrRune(text)
				skip = 0
				rest = text[len(prefix):]
			} else {
				rest = text[len(prefix)+skip:]
				// Skip extra blank lines left by a "\n\n" break.
				for skip == 2 && strings.HasPrefix(rest, "\n") {
					rest = rest[1:]
				}
			}
			cur.WriteString(prefix)
			units += utf16Len(prefix)
			hasContent = true
			hasText = true
			text = rest
			if len(text) > 0 {
				finishChunk()
			}
		}
	}

	// Final chunk: cur holds the tail with emitted tags already
	// closed by the input's own closing tags (or still open if
	// unbalanced); close whatever was actually emitted.
	for i := len(emitted) - 1; i >= 0; i-- {
		cur.WriteString("</" + emitted[i].name + ">")
	}
	chunks = append(chunks, cur.String())
	return chunks
}

const truncationMarker = "\n… (обрезано)"

// truncateTelegramText cuts an over-long rendered message to a
// single message within limit, marking the cut with
// truncationMarker (inserted before any trailing closing tags).
// The cut itself is made by splitTelegramText at a reduced budget
// so the marker always fits.
func truncateTelegramText(s string, limit int) string {
	if utf16Len(s) <= limit {
		return s
	}
	budget := limit - utf16Len(truncationMarker)
	if budget <= 0 {
		return splitTelegramText(s, limit)[0]
	}
	first := splitTelegramText(s, budget)[0]
	loc := reTrailingClosers.FindStringIndex(first)
	if loc == nil {
		return first + truncationMarker
	}
	return balanceTelegramHTML(first[:loc[0]] + truncationMarker + first[loc[0]:])
}

var reTrailingClosers = regexp.MustCompile(`(?:</(?:b|i|s|code|pre|blockquote|a)>)+$`)

// fitUTF16Prefix returns the longest byte prefix of s whose UTF-16
// length fits budget.
func fitUTF16Prefix(s string, budget int) string {
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > budget {
			return s[:i]
		}
		units += w
	}
	return s
}

// entityBackoff returns the byte index at which to cut prefix so a
// trailing partial entity (&am|p;) is not split. Returns len(prefix)
// when the cut does not land inside an entity.
func entityBackoff(prefix string) int {
	amp := strings.LastIndex(prefix, "&")
	if amp < 0 {
		return len(prefix)
	}
	rest := prefix[amp+1:]
	if strings.Contains(rest, ";") {
		return len(prefix)
	}
	for _, r := range rest {
		if r != '#' && !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return len(prefix) // not an entity start (e.g. "a & b")
		}
	}
	return amp
}

// wholeEntityOrRune returns the first entity (&...;) or rune of s.
func wholeEntityOrRune(s string) string {
	if strings.HasPrefix(s, "&") {
		if semi := strings.Index(s, ";"); semi > 0 && semi <= 10 {
			entity := s[:semi+1]
			if entityBackoff(entity) == len(entity) {
				return entity
			}
		}
	}
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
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
