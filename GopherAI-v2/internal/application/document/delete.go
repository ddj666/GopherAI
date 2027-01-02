package document

import "context"

// Delete 删除资料并清理已释放的文件，成功后让段落缓存立即失效。
func (s *Service) Delete(ctx context.Context, username string, id uint) error {
	owner, err := s.repo.Delete(ctx, username, id)
	if err == nil {
		s.sections.remove(owner, id)
	}
	return err
}

// PurgeReleased 在本轮问答结束后清理允许删除的资料。
func (s *Service) PurgeReleased(ctx context.Context, username string) error {
	return s.repo.PurgeReleased(ctx, username)
}

// PurgeAfterRestart 在启动及后台扫描时仅清理没有在途问答引用的资料。
func (s *Service) PurgeAfterRestart(ctx context.Context) error {
	return s.repo.PurgeAfterRestart(ctx)
}
