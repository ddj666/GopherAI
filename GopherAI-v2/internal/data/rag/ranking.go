package rag

import (
	"GopherAI/internal/domain/retrieval"
	"cmp"
	"slices"
	"strings"
	"unicode"
)

type rankedMatch struct {
	documentID  uint
	section     retrieval.Section
	score       int
	fingerprint string
	fields      []string
}

func passageBody(text, heading string) string {
	first, rest, multiline := strings.Cut(text, "\n")
	title, markdown := markdownTitle(strings.TrimSpace(first))
	if multiline && markdown && title == heading && strings.TrimSpace(rest) != "" {
		return rest
	}
	return text
}

func scoreSection(keys keywords, fileName, stem, title, body string) (int, []string) {
	var fields []string
	exact, score := 0, 0
	for _, term := range keys.terms {
		inTitle := termCount(title, term, 1) != 0
		inBody := termCount(body, term, 3)
		inFile := termCount(fileName, term, 1) != 0
		if inTitle || inBody > 0 {
			if len(keys.terms) > 1 {
				fields = append(fields, term)
			}
		}
		if inTitle || inBody > 0 || inFile {
			exact++
		}
		if inTitle {
			score += 8
		}
		if inBody > 0 {
			score += 6 + inBody
		}
		if inFile {
			score += 4
		}
	}
	partial := 0
	for _, pair := range keys.bigrams {
		if strings.Contains(title, pair) || strings.Contains(body, pair) {
			partial++
		}
	}
	if exact == 0 && len(fields) == 0 && partial < 2 && !matchesTitlePrefix(keys, title) {
		if partial == 0 || !orderedOverlap(keys.terms, title, body) {
			return 0, nil
		}
	}
	if len(keys.terms) > 1 && partial > 0 {
		for _, term := range keys.terms {
			// Exact matches stay ahead of a compact partial title match.
			if letters := []rune(term); len(letters) > 2 && len(letters) <= 4 && strings.Contains(title, string(letters[:2])) && !slices.Contains(fields, term) {
				fields = append(fields, term)
			}
		}
	}
	score += 10*exact + min(partial, 10)
	if termCount(title, keys.phrase, 1) != 0 {
		score += 12
	}
	if termCount(body, keys.phrase, 1) != 0 {
		score += 9
	}
	if keys.phrase == stem || keys.phrase == fileName {
		score += 10
	}
	return score, fields
}

func sortMatches(hits []rankedMatch, termCount int) {
	slices.SortStableFunc(hits, func(a, b rankedMatch) int {
		return cmp.Compare(b.score, a.score)
	})
	// 文件内截断和跨文件排序都先保留各字段的最高分段落，其他候选维持原有分数顺序。
	if len(hits) < 2 || termCount < 2 {
		return
	}
	seen := make(map[string]bool)
	var leaders []int
	for i, hit := range hits {
		before := len(seen)
		for _, field := range hit.fields {
			seen[field] = true
		}
		if len(seen) > before {
			leaders = append(leaders, i)
		}
		if len(seen) == termCount || len(leaders) == maxSearchMatches {
			break
		}
	}
	if len(seen) < 2 {
		return
	}
	for pos, index := range leaders {
		hit := hits[index]
		copy(hits[pos+1:index+1], hits[pos:index])
		hits[pos] = hit
	}
}

func matchesTitlePrefix(keys keywords, title string) bool {
	if len(keys.terms) < 2 {
		return false
	}
	for _, term := range keys.terms {
		letters := []rune(term)
		if len(letters) > 2 && unicode.Is(unicode.Han, letters[0]) && unicode.Is(unicode.Han, letters[1]) &&
			strings.Contains(title, string(letters[:2])) {
			return true
		}
	}
	return false
}

// For a natural-language query with one matching bigram, also require the
// final character adjacent to that pair. Never relax identifier boundaries.
func orderedOverlap(terms []string, title, body string) bool {
	if len(terms) != 1 {
		return false
	}
	q := []rune(terms[0])
	if len(q) < 5 || len(q) > 12 {
		return false
	}
	for _, r := range q {
		if !unicode.Is(unicode.Han, r) {
			return false
		}
	}
	for i := 1; i+1 < len(q); i++ {
		if q[len(q)-1] == q[i-1] || q[len(q)-1] == q[i] {
			continue
		}
		term := string(q[i-1:i+1]) + string(q[len(q)-1])
		if strings.Contains(title, term) || strings.Contains(body, term) {
			return true
		}
	}
	return false
}
