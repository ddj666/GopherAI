package document

import (
	"GopherAI/internal/data/rag"
	docdomain "GopherAI/internal/domain/document"
	"GopherAI/model"
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxBytes        = 1 << 20
	MaxDocuments    = docdomain.MaxDocuments
	maxLibraryBytes = 10 << 20
)

var (
	ErrTooLarge        = errors.New("文档不能超过 1 MiB。")
	ErrInvalidDocument = errors.New("请选择非空的 UTF-8 Markdown 或文本文件。")
	ErrLibraryFull     = errors.New("资料库最多保存 20 份文件，合计不能超过 10 MiB。")
)

// Upload 校验文件后交给数据层写入。数量、总大小上限在事务里的统计回调中判断。
func (s *Service) Upload(ctx context.Context, username, fileName string, source io.Reader) (DocumentInfo, error) {
	fileName = path.Base(strings.ReplaceAll(fileName, "\\", "/"))
	ext := strings.ToLower(path.Ext(fileName))
	if (ext != ".md" && ext != ".txt") || !utf8.ValidString(fileName) || utf8.RuneCountInString(fileName) > 255 ||
		strings.ContainsFunc(fileName, unicode.IsControl) {
		return DocumentInfo{}, ErrInvalidDocument
	}
	data, err := io.ReadAll(io.LimitReader(source, MaxBytes+1))
	if err != nil {
		return DocumentInfo{}, err
	}
	if len(data) > MaxBytes {
		return DocumentInfo{}, ErrTooLarge
	}
	content := string(data)
	if !utf8.Valid(data) || strings.IndexByte(content, 0) >= 0 || strings.TrimSpace(strings.TrimPrefix(content, "\uFEFF")) == "" {
		return DocumentInfo{}, ErrInvalidDocument
	}

	doc := model.Document{FileName: fileName, Content: content, SizeBytes: len(data)}
	sections := rag.Split(doc.Content, ext == ".md")
	err = s.repo.Create(ctx, username, &doc, sections, func(files, bytes int) error {
		if files >= MaxDocuments || bytes+doc.SizeBytes > maxLibraryBytes {
			return ErrLibraryFull
		}
		return nil
	})
	result := info(doc)
	if s.indexEnabled {
		result.Index = IndexStatus{Status: "pending", Total: len(sections)}
	}
	return result, err
}
