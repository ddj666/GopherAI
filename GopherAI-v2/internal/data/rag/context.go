package rag

import (
	"GopherAI/model"
	"slices"
)

// Neighbors returns the identified section and its neighbors in original order.
// The caller validates the document scope and the context radius.
func Neighbors(snapshot Snapshot, sectionID uint, radius int) []Match {
	index := slices.IndexFunc(snapshot.Sections, func(section model.DocumentSection) bool {
		return section.ID == sectionID
	})
	if index < 0 {
		return nil
	}
	start, end := max(0, index-radius), min(len(snapshot.Sections), index+radius+1)
	matches := make([]Match, 0, end-start)
	for _, section := range snapshot.Sections[start:end] {
		matches = append(matches, Match{snapshot.Document.ID, snapshot.Document.FileName, section})
	}
	return matches
}
