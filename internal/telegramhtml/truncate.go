package telegramhtml

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"
)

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

// The Bot API checks this byte limit before parsing markup.
const telegramMaxTextBytes = 32 * 1024

// Truncate takes balanced HTML from the notification renderer.
// It leaves messages that fit both limits alone, and otherwise reserves
// space for closing tags and an unformatted truncation marker.
func Truncate(s string, limit int, marker string) string {
	if len(s) <= telegramMaxTextBytes && visibleUTF16Len(s) <= limit {
		return s
	}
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
