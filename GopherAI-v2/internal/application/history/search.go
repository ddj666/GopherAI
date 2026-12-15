package history

import (
	"context"
)

func (s *Service) SearchHistory(ctx context.Context, userName, keywords, before string, limit int) (SearchPage, error) {
	return s.store.SearchHistory(ctx, userName, keywords, before, limit)
}
