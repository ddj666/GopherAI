package memory

import (
	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
)

func memoryRowsReady(rows []promptHistory) bool {
	turns := 0
	for _, row := range rows {
		if row.IsUser {
			turns++
		}
	}
	return turns >= history.WindowTurns
}

func memoryBatch(rows []promptHistory) ([]promptHistory, uint, int) {
	turns, tokens := 0, 0
	for i, row := range rows {
		if row.IsUser {
			if turns == history.WindowTurns {
				return rows[:i], rows[i-1].TurnID, tokens
			}
			turns++
		}
		tokens += history.MessageTokens(row.Message)
	}
	return rows, rows[len(rows)-1].TurnID, tokens
}

func acceptedMemories(candidates []MemoryCandidate, batch []promptHistory) []memorypolicy.Input {
	if len(candidates) == 0 {
		return nil
	}
	sources := make(map[uint]string)
	for _, row := range batch {
		if row.IsUser {
			sources[row.ID] = row.Content
		}
	}
	var accepted []memorypolicy.Input
	for _, candidate := range candidates {
		source, found := sources[candidate.SourceMessageID]
		input, err := memorypolicy.Normalize(memorypolicy.Input{
			Key: candidate.Key, Kind: candidate.Kind, Content: candidate.Content, SourceMessageID: candidate.SourceMessageID,
		})
		if found && err == nil && memorypolicy.Confirms(source, input.Content) {
			accepted = append(accepted, input)
		}
	}
	return accepted
}
