package rag

import (
	"GopherAI/internal/domain/markdown"
	"strings"
)

// HeadingContexts returns the path at each stored position. Fence and
// continuation flags describe the start of the excerpt for local replay.
func HeadingContexts(snapshot Snapshot) map[int]markdown.Context {
	if !strings.HasSuffix(strings.ToLower(snapshot.Document.FileName), ".md") {
		return nil
	}
	paths := make(map[int]markdown.Context, len(snapshot.Sections))
	var state markdown.Context
	end := 0
	for _, part := range snapshot.Sections {
		state.Continuation = end > 0 && part.StartLine == end
		initial := state
		for i, line := range strings.Split(part.Text, "\n") {
			if i == 0 && !state.Continuation && strings.HasPrefix(strings.TrimSpace(line), "#") {
				// A stored title must agree with the first line, even for legacy rows.
				if _, title, ok := markdown.Heading(strings.TrimSpace(line)); ok && title != part.Heading {
					initial.Continuation = true
					continue
				}
			}
			state.Scan(line)
		}
		initial.Path = state.Path
		paths[part.Position] = initial
		end = part.EndLine
	}
	return paths
}
