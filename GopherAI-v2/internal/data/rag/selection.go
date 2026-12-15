package rag

const maxFileCandidates = 3
const maxSearchMatches = 5

type Strategy string

const (
	Relevance Strategy = "relevance"
	Coverage  Strategy = "coverage"
)

func selectMatches(hits []rankedMatch, strategy Strategy) []Match {
	var matches []Match
	usedDocuments := make(map[uint]bool)
	usedText := make(map[string]bool)
	add := func(diversify bool) {
		for _, hit := range hits {
			if usedText[hit.fingerprint] || (diversify && usedDocuments[hit.match.DocumentID]) {
				continue
			}
			matches = append(matches, hit.match)
			usedDocuments[hit.match.DocumentID] = true
			usedText[hit.fingerprint] = true
			if len(matches) == maxSearchMatches {
				return
			}
		}
	}
	if strategy == Coverage {
		add(true)
	}
	if len(matches) < maxSearchMatches {
		add(false)
	}
	return matches
}
