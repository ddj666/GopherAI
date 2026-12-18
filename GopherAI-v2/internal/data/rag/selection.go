package rag

import (
	"cmp"
	"slices"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
)

const maxSearchMatches = 5

type Strategy string

const (
	Relevance Strategy = "relevance"
	Coverage  Strategy = "coverage"
)

// SelectEvidence preserves candidate order within each pass. Only trusted
// snapshots supply text, file names and line numbers, including after fusion.
func SelectEvidence(snapshots []Snapshot, candidates []retrieval.Candidate, strategy Strategy) []Match {
	if len(candidates) == 0 {
		return nil
	}
	docs := make(map[uint]Snapshot, len(snapshots))
	for _, s := range snapshots {
		docs[s.Document.ID] = s
	}
	var matches []Match
	usedDocuments := make(map[uint]bool)
	usedText := make(map[string]bool)
	add := func(diversify bool) {
		for _, hit := range candidates {
			if diversify && usedDocuments[hit.DocumentID] {
				continue
			}
			doc, ok := docs[hit.DocumentID]
			if !ok || hit.Position < 0 {
				continue
			}
			section, ok := resolve(doc, hit)
			if !ok {
				continue
			}
			fingerprint := normalizeSearch(passageBody(section.Text, section.Heading))
			if usedText[fingerprint] {
				continue
			}
			matches = append(matches, Match{hit.DocumentID, doc.Document.FileName, section})
			usedDocuments[hit.DocumentID] = true
			usedText[fingerprint] = true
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

func resolve(doc Snapshot, hit retrieval.Candidate) (model.DocumentSection, bool) {
	// SQL and Split both provide sections ordered by position. Offline fixtures
	// have no persistent section IDs, so position is required even for ID zero.
	i, ok := slices.BinarySearchFunc(doc.Sections, hit.Position, func(s model.DocumentSection, pos int) int { return cmp.Compare(s.Position, pos) })
	if !ok {
		return model.DocumentSection{}, false
	}
	section := doc.Sections[i]
	if section.ID != hit.ID || section.DocumentID != 0 && section.DocumentID != hit.DocumentID {
		return model.DocumentSection{}, false
	}
	if hit.VectorRank > 0 || hit.Supplemental {
		if hit.ID == 0 || hit.ContentHash != retrieval.Hash(retrieval.Input(doc.Document.FileName, section.Heading, section.Text)) {
			return model.DocumentSection{}, false
		}
	}
	return section, true
}
