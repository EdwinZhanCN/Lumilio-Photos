package search

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TokenizeForSearch converts text into a search-optimised string using CJK
// bigram tokenization: a run of CJK characters is split into overlapping pairs
// and other runs are kept as whole words (legacy: search/tokenize.go). It is
// kept for the SQLite full-text paths such as place search; OCR has its own
// analyzer (SplitText).
//
//	"听说你还在找白样 hello" -> "听说 说你 你还 还在 在找 找白 白样 hello"
func TokenizeForSearch(text string) string { return strings.Join(tokenize(text), " ") }

func tokenize(text string) []string {
	var tokens []string
	runes := []rune(text)
	i := 0
	for i < len(runes) {
		r := runes[i]
		if unicode.IsSpace(r) || r <= 32 {
			i++
			continue
		}
		if isCJK(r) {
			start := i
			for i < len(runes) && isCJK(runes[i]) {
				i++
			}
			run := runes[start:i]
			if len(run) == 1 {
				tokens = append(tokens, string(run))
			} else {
				for k := 0; k < len(run)-1; k++ {
					tokens = append(tokens, string(run[k:k+2]))
				}
			}
			continue
		}
		start := i
		for i < len(runes) && runes[i] > 32 && !unicode.IsSpace(runes[i]) && !isCJK(runes[i]) {
			i++
		}
		tokens = append(tokens, string(runes[start:i]))
	}
	return tokens
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || // CJK Unified Ideographs
		(r >= 0xAC00 && r <= 0xD7AF) || // Hangul Syllables
		(r >= 0x3040 && r <= 0x309F) || // Hiragana
		(r >= 0x30A0 && r <= 0x30FF) || // Katakana
		(r >= 0x3400 && r <= 0x4DBF) // CJK Unified Ideographs Extension A
}

// TokenizeQuery tokenizes a user query: trimmed, and bigrammed only when it
// holds a CJK character.
func TokenizeQuery(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return ""
	}
	if !containsCJK(q) {
		return q
	}
	return TokenizeForSearch(q)
}

func containsCJK(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isCJK(r) {
			return true
		}
		i += size
	}
	return false
}

// FTSMatchQuery is the MATCH expression of a text query: every token quoted,
// joined by AND; empty for a query with none (legacy: retrievers.go
// ftsMatchQuery).
func FTSMatchQuery(raw string) string {
	fields := strings.Fields(TokenizeQuery(raw))
	if len(fields) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(fields))
	for _, f := range fields {
		quoted = append(quoted, `"`+strings.ReplaceAll(f, `"`, `""`)+`"`)
	}
	return strings.Join(quoted, " AND ")
}
