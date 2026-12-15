package rag

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"unicode"
)

type rankedMatch struct {
	match       Match
	score       int
	fingerprint string
	fields      []string
}

func rankSections(snapshots []Snapshot, query string) []rankedMatch {
	keys := tokenize(query)
	if len(keys.terms) == 0 {
		return nil
	}

	var hits []rankedMatch
	for _, snapshot := range snapshots {
		fileName := normalizeSearch(snapshot.Document.FileName)
		stem := strings.TrimSuffix(fileName, path.Ext(fileName))
		var candidates []rankedMatch
		for _, section := range snapshot.Sections {
			title := normalizeSearch(section.Heading)
			body := normalizeSearch(passageBody(section.Text, section.Heading))
			score, fields := scoreSection(keys, fileName, stem, title, body)
			if score > 0 {
				candidates = append(candidates, rankedMatch{
					match: Match{snapshot.Document.ID, snapshot.Document.FileName, section},
					score: score, fingerprint: body, fields: fields,
				})
			}
		}
		sortMatches(candidates, len(keys.terms))
		unique := make(map[string]bool, maxFileCandidates)
		for _, candidate := range candidates {
			if !unique[candidate.fingerprint] {
				hits = append(hits, candidate)
				unique[candidate.fingerprint] = true
			}
			if len(unique) == maxFileCandidates {
				break
			}
		}
	}
	sortMatches(hits, len(keys.terms))
	return hits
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
		} else {
			for _, alias := range keys.aliases[term] {
				if strings.Contains(title, alias) || strings.Contains(body, alias) {
					score += 12
					fields = append(fields, term)
					break
				}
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
		return 0, nil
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
