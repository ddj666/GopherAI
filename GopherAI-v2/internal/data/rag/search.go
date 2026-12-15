package rag

import (
	"GopherAI/model"
	"strings"
	"unicode/utf8"
)

const (
	shortDocumentChars    = 2000
	MaxShortDocumentBytes = shortDocumentChars*utf8.UTFMax + len("\uFEFF")
)

type Snapshot struct {
	Document model.Document
	Sections []model.DocumentSection
}

type Match struct {
	DocumentID uint
	FileName   string
	model.DocumentSection
}

func Search(snapshots []Snapshot, query string, strategy Strategy) []Match {
	return selectMatches(rankSections(snapshots, query), strategy)
}

func MatchShortDocument(doc model.Document, content string) []Match {
	text := normalizeLines(content)
	if text == "" || utf8.RuneCountInString(text) > shortDocumentChars {
		return nil
	}
	return []Match{{doc.ID, doc.FileName, model.DocumentSection{
		Position: -1, StartLine: 1, EndLine: strings.Count(text, "\n") + 1, Text: text,
	}}}
}
