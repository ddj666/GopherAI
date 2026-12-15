package rag

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type keywords struct {
	phrase  string
	terms   []string
	bigrams []string
	aliases map[string][]string
}

var (
	numberBeforeDateUnit = regexp.MustCompile("([0-9]) +([年月日号点时分秒])")
	numberAfterDateUnit  = regexp.MustCompile("([年月日号点时分秒]) +([0-9])")
)

func normalizeSearch(text string) string {
	text = strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - '！' + '!'
		}
		return r
	}, text)
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	if strings.ContainsAny(text, "年月日号点时分秒") {
		text = numberBeforeDateUnit.ReplaceAllString(text, "${1}${2}")
		text = numberAfterDateUnit.ReplaceAllString(text, "${1}${2}")
	}
	return text
}

func tokenize(query string) keywords {
	words := keywords{phrase: normalizeSearch(query)}
	seen := make(map[string]bool)
	bigrams := make(map[string]bool)
	for _, field := range strings.FieldsFunc(words.phrase, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune("./:_-", r)
	}) {
		term := strings.Trim(field, "./:_-")
		if term != "" && !seen[term] {
			words.terms = append(words.terms, term)
			seen[term] = true
		}
		letters := []rune(term)
		for i := 1; i < len(letters); i++ {
			if unicode.Is(unicode.Han, letters[i-1]) && unicode.Is(unicode.Han, letters[i]) {
				pair := string(letters[i-1 : i+1])
				if !bigrams[pair] {
					words.bigrams = append(words.bigrams, pair)
					bigrams[pair] = true
				}
			}
		}
	}
	for _, term := range words.terms {
		if aliases := fieldAliases(term); len(aliases) > 0 {
			if words.aliases == nil {
				words.aliases = make(map[string][]string)
			}
			words.aliases[term] = aliases
		}
	}
	return words
}

// English and numeric terms match whole tokens. Han text can appear without spaces.
func termCount(text, term string, limit int) int {
	first, _ := utf8.DecodeRuneInString(term)
	last, _ := utf8.DecodeLastRuneInString(term)
	count := 0
	for start := 0; start < len(text) && count < limit; {
		i := strings.Index(text[start:], term)
		if i < 0 {
			break
		}
		i += start
		end := i + len(term)
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if (unicode.Is(unicode.Han, first) || !wordCharacter(before)) &&
			(unicode.Is(unicode.Han, last) || !wordCharacter(after)) {
			count++
		}
		start = end
	}
	return count
}

func wordCharacter(r rune) bool {
	return !unicode.Is(unicode.Han, r) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}
