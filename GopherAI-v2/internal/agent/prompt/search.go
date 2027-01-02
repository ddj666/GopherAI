package prompt

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/history"
	"GopherAI/internal/agent/tool"
	memorypolicy "GopherAI/internal/domain/memory"
	"context"
	"strings"
	"unicode/utf8"
)

func (b *Builder) SearchEarlier(ctx context.Context, scope history.Scope,
	query string, limit int) ([]tool.HistoryMatch, []uint, error) {
	if scope.ExpandBefore == 0 || strings.TrimSpace(query) == "" || memorypolicy.Sensitive(query) {
		return nil, nil, nil
	}
	fields := strings.Fields(query)
	rows, err := b.store.SearchEarlier(ctx, scope, fields)
	if err != nil {
		return nil, nil, err
	}
	var matches []tool.HistoryMatch
	var dependencies []uint
	seen := make(map[uint]bool)
	for _, row := range rows {
		if seen[row.TurnID] || memorypolicy.Sensitive(row.Content) || (!row.IsUser && !history.AllowsAssistant(scope, &row)) {
			continue
		}
		role := "user"
		if !row.IsUser {
			role = "assistant"
			dependencies = append(dependencies, row.ContextDocumentIDs...)
		}
		excerpt := historyExcerpt(citation.WithoutDocumentMarkers(row.Content), fields)
		matches = append(matches, tool.HistoryMatch{TurnID: row.TurnID, Excerpt: excerpt, Role: role})
		seen[row.TurnID] = true
		if len(matches) == limit {
			break
		}
	}
	return matches, dependencies, nil
}

func historyExcerpt(text string, fields []string) string {
	text = strings.Join(strings.Fields(text), " ")
	lower := strings.ToLower(text)
	first := len(lower)
	for _, field := range fields {
		if index := strings.Index(lower, strings.ToLower(field)); index >= 0 {
			first = min(first, index)
		}
	}
	start := 0
	if first < len(lower) {
		start = max(0, utf8.RuneCountInString(lower[:first])-40)
	}
	runes := []rune(text)
	start = min(start, len(runes))
	end := min(len(runes), start+180)
	excerpt := string(runes[start:end])
	if start > 0 {
		excerpt = "…" + excerpt
	}
	if end < len(runes) {
		excerpt += "…"
	}
	return excerpt
}
