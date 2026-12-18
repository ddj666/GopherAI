package indexing

import (
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"context"
)

func (w *Worker) Verify(ctx context.Context, x model.DocumentVectorIndex) error {
	if x.Generation <= 0 || x.TotalSections < 1 || x.EmbeddingModel != w.Spec.Model || x.Dimension != w.Spec.Dimension || x.IndexVersion != w.Spec.Version {
		return ErrMismatch
	}
	doc, err := w.Store.Document(ctx, x.UserID, x.DocumentID)
	if err != nil {
		return err
	}
	if retrieval.Hash(doc.Content) != x.ContentHash {
		return ErrMismatch
	}
	points, err := w.Vectors.Sections(ctx, x.UserID, retrieval.Revision{DocumentID: x.DocumentID, Generation: x.Generation})
	if err != nil {
		return err
	}
	if len(points) != x.TotalSections {
		return ErrMismatch
	}
	actual := map[retrieval.Section]bool{}
	for _, p := range points {
		actual[p] = true
	}
	for after := -1; ; {
		rows, err := w.Store.Batch(ctx, x.DocumentID, after, 100)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			key := metadata(row, retrieval.Input(doc.FileName, row.Heading, row.Text))
			if !actual[key] {
				return ErrMismatch
			}
			delete(actual, key)
			after = row.Position
		}
	}
	if len(actual) != 0 {
		return ErrMismatch
	}
	return nil
}

// Only a known tombstone or a superseded generation authorizes automatic deletion.
func (w *Worker) Orphans(ctx context.Context, user int64, repair bool) (int, error) {
	rows, err := w.Vectors.Revisions(ctx, user)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		x, err := w.Store.Index(ctx, row.UserID, row.DocumentID)
		if err != nil {
			return count, err
		}
		if row.Generation == x.Generation && x.Status != "deleted" && x.Status != "deleting" {
			continue
		}
		count++
		if repair && row.Generation <= x.Generation {
			if err = w.Store.Compensate(ctx, row); err != nil {
				return count, err
			}
		}
	}
	return count, nil
}
