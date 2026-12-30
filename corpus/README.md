# Notification formatting corpus

Corpus for `formatMessage` and the Markdown renderer `markdown.go`,
exercised by `TestNotificationFormattingCorpus` in `markdown_test.go`.

- `cases.json` — inputs: `name`, `description`, `comment_type` (symbolic →
  `CommentType*` constants in `store.go`), `comment_text`, optional overrides
- `expected.json` — reviewed Telegram HTML and attachment metadata by case name

For an intentional renderer change or a new case, regenerate the expected
output, review the diff, and run the formatter tests:

```bash
go generate ./...
git diff -- corpus/expected.json
go test -short -run '^TestNotificationFormattingCorpus$' ./...
```

Tests render inputs from `cases.json` and check balanced, allowed Telegram
tags, exact HTML (including formatting and whitespace), and attachment
metadata. Normal test runs never rewrite the expected output.
