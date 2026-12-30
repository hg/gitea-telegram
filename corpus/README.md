# Notification formatting corpus

Corpus for `formatMessage` and the Markdown renderer `markdown.go`,
exercised by `TestCorpusProperties` in `markdown_test.go`.

- `cases.json` — inputs: `name`, `description`, `comment_type` (symbolic →
  `CommentType*` constants in `store.go`), `comment_text`, optional overrides
- `expected.json` — outputs generated from the current implementation

## Updating

```bash
go generate ./... # cases.json → expected.json
go test ./...
```

Add case:

- append to `cases.json`
- re-run
- review `expected.json` diff

## Coverage

Cases cover: no-body events (all `formatType` labels), plain Markdown (breaks,
emphasis, headings, links, blockquotes, lists including tasks, code fences,
entities), inline/raw HTML (`<details>`, `<table>`, unbalanced tags), tables
(narrow/wide/escaped pipes), attachments (including attachment-only corners
and non-attachment lookalikes), and torture cases (kitchen-sink, unicode,
HTML-special titles).

## What the tests assert

Per case: output is balanced Telegram HTML (`b/i/s/code/pre/blockquote/a`
only, text escaped), and attachments, tag-stripped text, and link
destinations match the golden file. Since the file is self-generated,
renderer regressions surface as unexpected diffs on regeneration.
