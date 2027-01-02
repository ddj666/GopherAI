package rag

import (
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"strings"
	"unicode/utf8"
)

const (
	shortDocumentChars    = 2000
	MaxShortDocumentBytes = shortDocumentChars*utf8.UTFMax + len("\uFEFF")
)

type Snapshot struct {
	Prepared *PreparedDocument
	Document model.Document
	Sections []model.DocumentSection
}

type Match struct {
	DocumentID uint
	FileName   string
	model.DocumentSection
}

func Search(snapshots []Snapshot, query string, strategy Strategy) []Match {
	// Keep the original per-file cap and all files for fallback and baseline runs.
	candidates := RecallLexical(snapshots, query, retrieval.LexicalLimits{PerFile: 3})
	return SelectEvidence(snapshots, candidates, strategy)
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
