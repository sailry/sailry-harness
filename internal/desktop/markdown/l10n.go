package markdown

import (
	"strings"
	"unicode"
)

type localizedStrings struct {
	copy           string
	copied         string
	copyCode       string
	image          string
	copyAsMarkdown string
}

func localized(locale string) localizedStrings {
	l := strings.ToLower(strings.TrimSpace(locale))
	switch {
	case strings.HasPrefix(l, "zh-tw"), strings.HasPrefix(l, "zh-hk"), strings.HasPrefix(l, "zh-hant"):
		return localizedStrings{
			copy:           "複製",
			copied:         "已複製",
			copyCode:       "複製程式碼",
			image:          "圖片",
			copyAsMarkdown: "複製為 Markdown",
		}
	case strings.HasPrefix(l, "zh"):
		return localizedStrings{
			copy:           "复制",
			copied:         "已复制",
			copyCode:       "复制代码",
			image:          "图片",
			copyAsMarkdown: "复制为 Markdown",
		}
	case strings.HasPrefix(l, "ja"):
		return localizedStrings{
			copy:           "コピー",
			copied:         "コピーしました",
			copyCode:       "コードをコピー",
			image:          "画像",
			copyAsMarkdown: "Markdown としてコピー",
		}
	case strings.HasPrefix(l, "ko"):
		return localizedStrings{
			copy:           "복사",
			copied:         "복사됨",
			copyCode:       "코드 복사",
			image:          "이미지",
			copyAsMarkdown: "Markdown으로 복사",
		}
	default:
		return localizedStrings{
			copy:           "Copy",
			copied:         "Copied",
			copyCode:       "Copy code",
			image:          "Image",
			copyAsMarkdown: "Copy as Markdown",
		}
	}
}

// standsAlone reports whether rune r is an ideograph or symbol that forms a
// standalone reveal unit without waiting for whitespace.
func standsAlone(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}
