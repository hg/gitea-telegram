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
	"strings"
	"testing"
	"unicode"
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

// squashText strips tags, unescapes entities and drops all
// whitespace, so chunk-boundary artifacts (dropped break separators,
// mid-word hard cuts) do not affect content comparison.
func squashText(s string) string {
	plain := html.UnescapeString(reAnyTag.ReplaceAllString(s, ""))
	var b strings.Builder
	for _, r := range plain {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func assertSplitProperties(t *testing.T, original string, limit int) []string {
	t.Helper()
	chunks := splitTelegramText(original, limit)
	if len(chunks) == 0 {
		t.Fatal("no chunks")
	}
	var joined strings.Builder
	for i, c := range chunks {
		if utf16Len(c) > limit {
			t.Errorf("chunk %d: %d units > limit %d", i, utf16Len(c), limit)
		}
		assertValidTelegramHTML(t, c)
		if squashText(c) == "" {
			t.Errorf("chunk %d is empty: %q", i, c)
		}
		joined.WriteString(c)
	}
	if got, want := squashText(joined.String()), squashText(original); got != want {
		t.Errorf("content mismatch:\n got: %q\nwant: %q", got, want)
	}
	return chunks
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

func TestSplitTelegramTextProperties(t *testing.T) {
	code := longCodeFence()
	quote := longBlockquote()
	cases := []struct {
		name  string
		in    string
		limit int
	}{
		{"code fence 4096", code, 4096},
		{"code fence small", code, 120},
		{"blockquote 4096", quote, 4096},
		{"blockquote small", quote, 80},
		{"entities small", longEntities(), 60},
		{"entities 4096", longEntities(), 4096},
		{"nested mixed", markdownToTelegramHtml("# Title\n\n> outer **bold** " +
			strings.Repeat("middle text ", 300) + "\n\n- " + strings.Repeat("item ", 300)), 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSplitProperties(t, tc.in, tc.limit)
		})
	}

	// Regression checks: no empty <pre></pre> chunk and no tag with
	// its space eaten (`<codeclass=...`) on continuation chunks.
	for _, c := range assertSplitProperties(t, code, 120) {
		if strings.Contains(c, "<pre></pre>") {
			t.Errorf("empty pre chunk: %q", c)
		}
		if strings.Contains(c, "<codeclass") {
			t.Errorf("tag space lost: %q", c)
		}
	}
}

func TestTruncateTelegramText(t *testing.T) {
	inputs := map[string]string{
		"code fence": longCodeFence(),
		"blockquote": longBlockquote(),
		"entities":   longEntities(),
	}
	for name, in := range inputs {
		for _, limit := range []int{4096, 200, 120} {
			out := truncateTelegramText(in, limit)
			if utf16Len(out) > limit {
				t.Errorf("%s limit %d: %d units", name, limit, utf16Len(out))
			}
			assertValidTelegramHTML(t, out)
			if !strings.Contains(out, truncationMarker) {
				t.Errorf("%s limit %d: marker missing in %q", name, limit, out[:min(len(out), 80)])
			}
			got := squashText(strings.Replace(out, truncationMarker, "", 1))
			want := squashText(in)
			if !strings.HasPrefix(want, got) {
				t.Errorf("%s limit %d: truncated content is not a prefix of the original", name, limit)
			}
			if len(got) >= len(want) {
				t.Errorf("%s limit %d: expected truncation, got full content", name, limit)
			}
		}
	}
	if got := truncateTelegramText("short <b>text</b>", 4096); got != "short <b>text</b>" {
		t.Errorf("short text must be unchanged, got %q", got)
	}
}

func TestSplitTelegramTextDeepNesting(t *testing.T) {
	deep := strings.Repeat("<blockquote>", 300) + "deep " + strings.Repeat("word ", 500) +
		strings.Repeat("</blockquote>", 300)
	for _, limit := range []int{4096, 200, 120} {
		assertSplitProperties(t, deep, limit)
	}
}

func TestTruncateTelegramTextDeepNesting(t *testing.T) {
	in := markdownToTelegramHtml(strings.Repeat("> ", 300) + "deep " + strings.Repeat("word ", 2000))
	out := truncateTelegramText(in, 4096)
	if utf16Len(out) > 4096 {
		t.Errorf("truncated length %d > 4096", utf16Len(out))
	}
	assertValidTelegramHTML(t, out)
	if !strings.Contains(out, truncationMarker) {
		t.Errorf("marker missing in %q", out[:min(len(out), 80)])
	}
	if !strings.Contains(out, "deep") {
		t.Errorf("truncated text has no content (tags-only first chunk): %q", out[:min(len(out), 80)])
	}
	got := squashText(strings.Replace(out, truncationMarker, "", 1))
	want := squashText(in)
	if !strings.HasPrefix(want, got) || len(got) >= len(want) {
		t.Errorf("truncated content is not a proper prefix of the original")
	}
}

func TestSplitTelegramText(t *testing.T) {
	long := "<b>head</b>\n\n" + strings.Repeat("word ", 3000)
	chunks := splitTelegramText(long, 4096)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if utf16Len(c) > 4096 {
			t.Errorf("chunk %d too long: %d units", i, utf16Len(c))
		}
		assertValidTelegramHTML(t, c)
	}
	joined := strings.Join(chunks, " ")
	if !strings.Contains(joined, "word") {
		t.Fatal("content lost in split")
	}
	if got := splitTelegramText("short", 4096); len(got) != 1 || got[0] != "short" {
		t.Fatalf("short text should not split: %v", got)
	}
}
