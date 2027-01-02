package rag

import (
	"context"

	"GopherAI/internal/domain/retrieval"
)

// RecallLexical scores and ranks the entire allowed scope before applying TopK.
// Cross-file deduplication and coverage belong to SelectEvidence.
func RecallLexical(snapshots []Snapshot, query string, limits retrieval.LexicalLimits) []retrieval.Candidate {
	return recallLexical(context.Background(), snapshots, query, limits)
}

// Preserve the first three distinct passages per file before global sorting.
// On a remote fault we can rebuild the original unbounded coverage order
// without normalizing and scoring the entire document library again.
type lexicalFallback struct {
	hits  []rankedMatch
	terms int
}

func recallLexical(ctx context.Context, snapshots []Snapshot, query string, limits retrieval.LexicalLimits) []retrieval.Candidate {
	return scanLexical(ctx, snapshots, query, limits, nil)
}

func scanLexical(ctx context.Context, snapshots []Snapshot, query string, limits retrieval.LexicalLimits, backup *lexicalFallback) []retrieval.Candidate {
	if limits.PerFile <= 0 || limits.TopK < 0 {
		return nil
	}
	keys := tokenize(query)
	if len(keys.terms) == 0 {
		return nil
	}

	if backup != nil {
		backup.terms = len(keys.terms)
	}
	var hits []rankedMatch
	for _, snapshot := range snapshots {
		prepared := snapshot.Prepared
		var fileName, stem string
		if prepared != nil && len(prepared.sections) == len(snapshot.Sections) {
			fileName, stem = prepared.name, prepared.stem
		} else {
			prepared = nil
			fileName, stem = prepareName(snapshot.Document.FileName)
		}
		var candidates []rankedMatch
		for i, section := range snapshot.Sections {
			if ctx.Err() != nil {
				return nil
			}
			var v preparedSection
			if prepared == nil {
				v = prepareSection(section)
			} else {
				v = prepared.sections[i]
			}
			title, body := v.title, v.body
			score, fields := scoreSection(keys, fileName, stem, title, body)
			if score > 0 {
				candidates = append(candidates, rankedMatch{
					documentID: snapshot.Document.ID, section: retrieval.Section{ID: section.ID, Position: section.Position},
					score: score, fingerprint: body, fields: fields,
				})
			}
		}
		sortMatches(candidates, len(keys.terms))
		unique := make(map[string]bool, min(limits.PerFile, len(candidates)))
		for _, candidate := range candidates {
			if !unique[candidate.fingerprint] {
				if backup != nil && len(unique) < 3 {
					backup.hits = append(backup.hits, candidate)
				}
				hits = append(hits, candidate)
				unique[candidate.fingerprint] = true
			}
			if len(unique) == limits.PerFile {
				break
			}
		}
	}
	return orderedCandidates(hits, len(keys.terms), limits.TopK)
}
func orderedCandidates(hits []rankedMatch, terms, topK int) []retrieval.Candidate {
	sortMatches(hits, terms)
	if topK > 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	if len(hits) == 0 {
		return nil
	}
	out := make([]retrieval.Candidate, len(hits))
	for i, h := range hits {
		out[i] = retrieval.Candidate{Revision: retrieval.Revision{DocumentID: h.documentID}, Section: h.section, LexicalRank: i + 1, LexicalScore: h.score}
	}
	return out
}
