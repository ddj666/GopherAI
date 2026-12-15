package document

import (
	docdomain "GopherAI/internal/domain/document"
	"GopherAI/model"
	"container/list"
	"context"
	"time"
)

// Service 负责资料业务的校验、编排和段落缓存。
type Service struct {
	repo     Repository
	sections sectionCache
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, sections: sectionCache{
		entries: make(map[sectionKey]*list.Element), loading: make(map[sectionKey]*sectionLoad),
	}}
}

type DocumentInfo struct {
	ID         uint      `json:"id,string"`
	FileName   string    `json:"fileName"`
	SizeBytes  int       `json:"sizeBytes"`
	UploadedAt time.Time `json:"uploadedAt"`
}

func ParseID(value string) (uint, bool) { return docdomain.ParseID(value) }

func info(doc model.Document) DocumentInfo {
	uploadedAt := doc.UpdatedAt
	if doc.UploadedAt != nil {
		uploadedAt = *doc.UploadedAt
	}
	return DocumentInfo{ID: doc.ID, FileName: doc.FileName, SizeBytes: doc.SizeBytes, UploadedAt: uploadedAt}
}

func (s *Service) List(ctx context.Context, username string) ([]DocumentInfo, error) {
	owner, err := s.repo.Owner(ctx, username)
	if err != nil {
		return nil, err
	}
	docs, err := s.repo.List(ctx, owner)
	if err != nil {
		return nil, err
	}
	result := make([]DocumentInfo, 0, len(docs))
	for _, doc := range docs {
		result = append(result, info(doc))
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, username string, id uint) (DocumentInfo, string, error) {
	owner, err := s.repo.Owner(ctx, username)
	if err != nil {
		return DocumentInfo{}, "", err
	}
	doc, err := s.repo.Read(ctx, owner, id)
	return info(doc), doc.Content, err
}
