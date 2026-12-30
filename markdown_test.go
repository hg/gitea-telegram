package main

// Corpus golden/property tests: corpus/expected.json is generated
// from corpus/cases.json by the current implementation (see
// TestGenerateCorpus / go generate). Tests feed every case through
// formatMessage and assert properties against the golden file —
// valid balanced Telegram HTML from the allowed tag set, content
// preserved, attachments extracted exactly.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

type corpusAttachment struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Image    bool   `json:"image"`
}

type corpusInput struct {
	RepoName    string  `json:"repo_name"`
	IssueIndex  int64   `json:"issue_index"`
	IssueName   string  `json:"issue_name"`
	AuthorName  string  `json:"author_name"`
	IsPull      bool    `json:"is_pull"`
	IssueClosed bool    `json:"issue_closed"`
	CommentType *string `json:"comment_type"`
	CommentText *string `json:"comment_text"`
}

type corpusOutput struct {
	Text        string             `json:"text"`
	Attachments []corpusAttachment `json:"attachments"`
}

type corpusEntry struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Input       corpusInput  `json:"input"`
	Output      corpusOutput `json:"output"`
}

// corpusCase is one entry of corpus/cases.json (overrides may be absent).
type corpusCase struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	RepoName    *string `json:"repo_name"`
	IssueIndex  *int64  `json:"issue_index"`
	IssueName   *string `json:"issue_name"`
	AuthorName  *string `json:"author_name"`
	IsPull      *bool   `json:"is_pull"`
	IssueClosed *bool   `json:"issue_closed"`
	CommentType *string `json:"comment_type"`
	CommentText *string `json:"comment_text"`
}

func (c corpusCase) normalizedInput() corpusInput {
	in := corpusInput{
		RepoName:   "acme/widgets",
		IssueIndex: 42,
		IssueName:  "Something broke",
		AuthorName: "alice",
	}
	if c.RepoName != nil {
		in.RepoName = *c.RepoName
	}
	if c.IssueIndex != nil {
		in.IssueIndex = *c.IssueIndex
	}
	if c.IssueName != nil {
		in.IssueName = *c.IssueName
	}
	if c.AuthorName != nil {
		in.AuthorName = *c.AuthorName
	}
	if c.IsPull != nil {
		in.IsPull = *c.IsPull
	}
	if c.IssueClosed != nil {
		in.IssueClosed = *c.IssueClosed
	}
	in.CommentType = c.CommentType
	in.CommentText = c.CommentText
	return in
}

func (in corpusInput) toNotification() (*Notification, error) {
	nt := &Notification{
		RepoName:    in.RepoName,
		IssueIndex:  in.IssueIndex,
		IssueName:   in.IssueName,
		AuthorName:  strPtr(in.AuthorName),
		IsPull:      in.IsPull,
		IssueClosed: in.IssueClosed,
		CommentText: in.CommentText,
	}
	if in.CommentType != nil {
		ct, ok := commentTypeByName[*in.CommentType]
		if !ok {
			return nil, fmt.Errorf("unknown comment type %q", *in.CommentType)
		}
		nt.CommentType = &ct
	}
	return nt, nil
}

var commentTypeByName = map[string]int32{
	"Comment":       CommentTypeComment,
	"Reopen":        CommentTypeReopen,
	"Close":         CommentTypeClose,
	"Assignees":     CommentTypeAssignees,
	"Code":          CommentTypeCode,
	"Review":        CommentTypeReview,
	"ReviewRequest": CommentTypeReviewRequest,
	"MergePull":     CommentTypeMergePull,
	"DismissReview": CommentTypeDismissReview,
}

var reAnyTag = regexp.MustCompile(`<\/?([a-zA-Z][a-zA-Z0-9]*)(\s[^>]*)?>`)
var reHref = regexp.MustCompile(`<a href="([^"]*)"`)

var allowedTags = map[string]bool{
	"b": true, "i": true, "s": true, "code": true, "pre": true, "blockquote": true, "a": true,
}

func assertValidTelegramHTML(t *testing.T, s string) {
	t.Helper()
	var stack []string
	for _, m := range reAnyTag.FindAllStringSubmatch(s, -1) {
		full := m[0]
		name := strings.ToLower(m[1])
		if !allowedTags[name] {
			t.Fatalf("disallowed tag %q in %q", full, s)
		}
		if strings.HasPrefix(full, "</") {
			if len(stack) == 0 || stack[len(stack)-1] != name {
				t.Fatalf("unbalanced tags: stack %v, closing %s in %q", stack, name, s)
			}
			stack = stack[:len(stack)-1]
		} else {
			if name == "blockquote" && slices.Contains(stack, name) {
				t.Fatalf("nested blockquote in %q", s)
			}
			stack = append(stack, name)
		}
	}
	if len(stack) != 0 {
		t.Fatalf("unclosed tags %v in %q", stack, s)
	}
	// Raw '<' outside a tag would have to be escaped text.
	withoutTags := reAnyTag.ReplaceAllString(s, "")
	if strings.ContainsAny(withoutTags, "<>") {
		t.Fatalf("unescaped angle bracket in text of %q", s)
	}
}

func textContent(s string) string {
	plain := reAnyTag.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(html.UnescapeString(plain)), " ")
}

func hrefs(s string) []string {
	var out []string
	for _, m := range reHref.FindAllStringSubmatch(s, -1) {
		out = append(out, html.UnescapeString(m[1]))
	}
	return out
}

// TestGenerateCorpus regenerates corpus/expected.json (the golden file)
// from corpus/cases.json using the current implementation. It is skipped
// unless UPDATE_CORPUS=1 is set; run via `go generate ./...`.
func TestGenerateCorpus(t *testing.T) {
	if os.Getenv("UPDATE_CORPUS") == "" {
		t.Skip("set UPDATE_CORPUS=1 or run go generate to regenerate corpus/expected.json")
	}
	raw, err := os.ReadFile("corpus/cases.json")
	if err != nil {
		t.Fatalf("read corpus cases: %v", err)
	}
	var cases []corpusCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse corpus cases: %v", err)
	}
	entries := make([]corpusEntry, 0, len(cases))
	for _, c := range cases {
		in := c.normalizedInput()
		nt, err := in.toNotification()
		if err != nil {
			t.Fatalf("case %s: %v", c.Name, err)
		}
		msg := formatMessage(nt, "https://example.com/")
		atts := make([]corpusAttachment, 0, len(msg.Attachments))
		for _, a := range msg.Attachments {
			atts = append(atts, corpusAttachment{URL: a.URL, Filename: a.Filename, Image: a.Image})
		}
		entries = append(entries, corpusEntry{
			Name:        c.Name,
			Description: c.Description,
			Input:       in,
			Output:      corpusOutput{Text: msg.Text, Attachments: atts},
		})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(entries); err != nil {
		t.Fatalf("encode corpus: %v", err)
	}
	if err := os.WriteFile("corpus/expected.json", buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write corpus: %v", err)
	}
}

func TestCorpusProperties(t *testing.T) {
	raw, err := os.ReadFile("corpus/expected.json")
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var entries []corpusEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("parse corpus: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("empty corpus")
	}

	for _, e := range entries {
		e := e
		t.Run(e.Name, func(t *testing.T) {
			nt, err := e.Input.toNotification()
			if err != nil {
				t.Fatal(err)
			}

			msg := formatMessage(nt, "https://example.com/")

			assertValidTelegramHTML(t, msg.Text)

			// Attachments must match the golden file exactly.
			if len(msg.Attachments) != len(e.Output.Attachments) {
				t.Fatalf("attachments: got %+v want %+v", msg.Attachments, e.Output.Attachments)
			}
			for i, want := range e.Output.Attachments {
				got := msg.Attachments[i]
				if got.URL != want.URL || got.Filename != want.Filename || got.Image != want.Image {
					t.Errorf("attachment %d: got %+v want %+v", i, got, want)
				}
			}

			// Content preservation: stripped text and link
			// destinations match the golden file.
			if got, want := textContent(msg.Text), textContent(e.Output.Text); got != want {
				t.Errorf("stripped text mismatch:\n got: %q\nwant: %q", got, want)
			}
			if got, want := hrefs(msg.Text), hrefs(e.Output.Text); strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("hrefs mismatch:\n got: %v\nwant: %v", got, want)
			}
		})
	}
}

func longCodeFence() string {
	return markdownToTelegramHtml("```go\n" + strings.Repeat("x", 5000) + "\n```")
}

func longBlockquote() string {
	return markdownToTelegramHtml("> " + strings.Repeat("quoted words here ", 400))
}

func longEntities() string {
	return markdownToTelegramHtml(strings.Repeat("a & b < c and &copy; entity ", 300))
}

func TestEntityDecoding(t *testing.T) {
	if got, want := markdownToTelegramHtml("a &amp; b &copy; &#169; &lt;x&gt;"), "a &amp; b © © &lt;x&gt;"; got != want {
		t.Errorf("entities:\n got: %q\nwant: %q", got, want)
	}
	for _, in := range []string{
		"[x](https://example.com/?a=1&b=2)",
		"[x](https://example.com/?a=1&amp;b=2)",
	} {
		got := markdownToTelegramHtml(in)
		if !strings.Contains(got, `href="https://example.com/?a=1&amp;b=2"`) || strings.Contains(got, "&amp;amp;") {
			t.Errorf("href entity handling for %q: %q", in, got)
		}
	}
	// Code spans are literal: entities are not decoded inside them.
	if got, want := markdownToTelegramHtml("`&amp;`"), "<code>&amp;amp;</code>"; got != want {
		t.Errorf("code span:\n got: %q\nwant: %q", got, want)
	}
	// An escaped ampersand does not start an entity.
	if got, want := markdownToTelegramHtml(`\&amp;`), "&amp;amp;"; got != want {
		t.Errorf("escaped amp:\n got: %q\nwant: %q", got, want)
	}
}

func TestEmptyEntities(t *testing.T) {
	for in, want := range map[string]string{
		"## ":                                    "",
		"> ":                                     "",
		"```\n```":                               "",
		"[](https://example.com)":                `<a href="https://example.com">https://example.com</a>`,
		"<details></details>":                    "",
		"<details><summary></summary></details>": "",
		"<details><summary></summary>body</details>": "<blockquote>body</blockquote>",
		"<details>\n\n</details>":                    "",
		"<details>":                                  "",
		"<details><summary>":                         "",
		"a <summary></summary> b":                    "a  b",
		"a<summary>&nbsp;</summary>b":                "a\u00a0b",
	} {
		if got := markdownToTelegramHtml(in); got != want {
			t.Errorf("%q:\n got: %q\nwant: %q", in, got, want)
		}
	}

	// Nil author (LEFT JOIN with no comment) must not produce an
	// empty <a> entity or a dangling "от" segment.
	nt := &Notification{
		RepoName: "acme/widgets", IssueIndex: 42, IssueName: "Something broke",
	}
	msg := formatMessage(nt, "https://example.com/")
	if strings.Contains(msg.Text, `<a href="https://example.com/"></a>`) {
		t.Errorf("empty author link in %q", msg.Text)
	}
	if strings.Contains(msg.Text, " от <a") {
		t.Errorf("author segment present despite nil author: %q", msg.Text)
	}
}

func TestMarkdownPreservesLiteralCode(t *testing.T) {
	in := "```go\nfirst <tag>\n\n\n\nsecond &copy;\n```"
	want := "<pre><code class=\"language-go\">first &lt;tag&gt;\n\n\n\nsecond &amp;copy;</code></pre>"
	if got := markdownToTelegramHtml(in); got != want {
		t.Errorf("code block changed: %q", got)
	}
}

func TestMarkdownHandlesRawHTMLDetailsAndTable(t *testing.T) {
	in := `<details data-label="a > b"><summary>Title</summary>**body** &lt;tag&gt;</details>` +
		"\n\n" + `<table><tr><td>one<td>two<tr><td>three<td>four</table>`
	got := markdownToTelegramHtml(in)
	assertValidTelegramHTML(t, got)
	for _, want := range []string{
		"<blockquote><b>Title</b>\n<b>body</b> &lt;tag&gt;</blockquote>",
		"<pre>one    two\nthree  four</pre>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

func TestTruncateTelegramText(t *testing.T) {
	inputs := map[string]string{
		"code fence": longCodeFence(),
		"blockquote": longBlockquote(),
		"entities":   longEntities(),
		"emoji":      strings.Repeat("🙂", 3000),
		"nested":     strings.Repeat("<b>", 300) + strings.Repeat("word ", 1000) + strings.Repeat("</b>", 300),
	}
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []int{4096, 200, 120} {
				assertTruncatedMessage(t, in, limit)
			}
		})
	}
	if got := truncateTelegramText("short <b>text</b>", 4096); got != "short <b>text</b>" {
		t.Errorf("short text must be unchanged, got %q", got)
	}
}

func assertTruncatedMessage(t *testing.T, in string, limit int) string {
	t.Helper()
	out := truncateTelegramText(in, limit)
	if len(out) > 32768 || visibleUTF16Len(out) > limit {
		t.Errorf("truncated message exceeds limits: %d raw bytes, %d visible units (limit %d)", len(out), visibleUTF16Len(out), limit)
	}
	if !utf8.ValidString(out) {
		t.Fatal("truncation split a UTF-8 rune")
	}
	assertValidTelegramHTML(t, out)
	prefix, found := strings.CutSuffix(out, truncationMarker)
	if !found {
		t.Fatal("truncation marker missing after the formatted text")
	}
	got := html.UnescapeString(reAnyTag.ReplaceAllString(prefix, ""))
	want := html.UnescapeString(reAnyTag.ReplaceAllString(in, ""))
	if got == "" || got == want || !strings.HasPrefix(want, got) {
		t.Error("truncated text is not a non-empty prefix of the original")
	}
	return out
}

func TestTruncateFullNotification(t *testing.T) {
	commentType := int32(CommentTypeComment)
	nt := &Notification{
		RepoName:    "acme/widgets",
		IssueIndex:  42,
		IssueName:   "Something broke",
		AuthorName:  strPtr("alice"),
		CommentType: &commentType,
	}
	const body = "Длинный комментарий с текстом."
	for name, comment := range map[string]string{
		"plain":           strings.Repeat(body+" ", 400),
		"intro line":      "Summary.\n" + strings.Repeat(body+" ", 400),
		"intro paragraph": "Summary.\n\n" + strings.Repeat(body+" ", 400),
		"unbroken tail":   "Summary.\n\n" + body + strings.Repeat("x", 5000),
	} {
		t.Run(name, func(t *testing.T) {
			nt.CommentText = &comment
			msg := formatMessage(nt, "https://example.com/")
			out := assertTruncatedMessage(t, msg.Text, 4096)
			for _, want := range []string{"acme/widgets", "alice", "#42 «Something broke»", body} {
				if !strings.Contains(out, want) {
					t.Errorf("truncated notification lost %q", want)
				}
			}
			if got := visibleUTF16Len(out); got < 4000 {
				t.Errorf("truncation stopped at %d visible units; body was cut off early", got)
			}
		})
	}
}

func TestTruncateTelegramTextUsesVisibleLength(t *testing.T) {
	// Raw HTML is far longer than the limit, but visible text fits.
	fits := strings.Repeat("<b>a</b>", 100)
	if utf16Len(fits) <= 200 || visibleUTF16Len(fits) > 200 {
		t.Fatalf("bad fixture: raw=%d visible=%d", utf16Len(fits), visibleUTF16Len(fits))
	}
	if got := truncateTelegramText(fits, 200); got != fits {
		t.Errorf("message within visible-text limit was truncated")
	}

	// Each entity uses one visible unit. The cut must leave it intact.
	const limit = 100
	entities := strings.Repeat("&amp;", 150)
	want := strings.Repeat("&amp;", limit-utf16Len(truncationMarker)) + truncationMarker
	if got := assertTruncatedMessage(t, entities, limit); got != want {
		t.Errorf("truncation did not fill the budget with complete entities: %q", got)
	}
}

func TestTruncateTelegramTextUsesRawByteLimit(t *testing.T) {
	const limit = 4096
	link := `<a href="https://example.com/` + strings.Repeat("é", 128) + `">x</a>`
	in := "<b>" + strings.Repeat(link+" ", 180) + "</b>"
	if len(in) <= 32768 || utf16Len(in) > 32768 || visibleUTF16Len(in) > limit {
		t.Fatal("fixture must exceed only the raw UTF-8 byte limit")
	}
	out := assertTruncatedMessage(t, in, limit)
	if len(out) < 32768-2*len(link) || !strings.HasPrefix(out, "<b>"+link) {
		t.Error("truncation should retain the formatted prefix that fits the raw-byte budget")
	}

	atLimit := strings.Repeat("<b>x</b>", limit) // exactly 32,768 raw bytes
	if got := truncateTelegramText(atLimit, limit); got != atLimit {
		t.Error("message exactly at both limits was truncated")
	}
}

func TestTruncateTelegramTextPrefersNearbyWordBreak(t *testing.T) {
	const limit = 120
	head := "<b>" + strings.Repeat("x", limit-utf16Len(truncationMarker)-4) + "</b>"
	in := head + " " + strings.Repeat("y", 100)
	if got := assertTruncatedMessage(t, in, limit); got != head+truncationMarker {
		t.Errorf("expected a clean cutoff before the last word: %q", got)
	}
}
