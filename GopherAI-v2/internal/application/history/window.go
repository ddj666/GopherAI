package history

import "context"

func (s *Service) SavedHistoryWindow(ctx context.Context, userName, sessionID string, around uint, after string) (HistoryPage, error) {
	return s.store.SavedHistoryWindow(ctx, userName, sessionID, around, after)
}
