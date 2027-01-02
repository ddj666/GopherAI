package indexing

import (
	"context"
	"errors"
	"log"
	"time"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
)

type Repository interface {
	Claim(context.Context, time.Duration) (model.DocumentVectorJob, error)
	Renew(context.Context, model.DocumentVectorJob, time.Duration) error
	Progress(context.Context, model.DocumentVectorJob, int) error
	Finish(context.Context, model.DocumentVectorJob, string, time.Duration) error
	Index(context.Context, int64, uint) (model.DocumentVectorIndex, error)
	Document(context.Context, int64, uint) (model.Document, error)
	Batch(context.Context, uint, int, int) ([]model.DocumentSection, error)
	Compensate(context.Context, retrieval.StoredRevision) error
}
type Embedder interface {
	EmbedDocuments(context.Context, []string) ([][]float32, error)
}
type Vectors interface {
	Upsert(context.Context, int64, retrieval.Revision, []retrieval.Point) error
	Delete(context.Context, int64, retrieval.Revision) error
	Sections(context.Context, int64, retrieval.Revision) ([]retrieval.Section, error)
	Revisions(context.Context, int64) ([]retrieval.StoredRevision, error)
}

type Worker struct {
	Store     Repository
	Spec      retrieval.Spec
	Model     Embedder
	Vectors   Vectors
	BatchSize int
	Lease     time.Duration
	Permanent func(error) bool
}

var backoff = []time.Duration{10 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute}
var errInvalid = errors.New("invalid embedding or index metadata")
var ErrMismatch = errors.New("vector inventory mismatch")

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ticker.C:
			scan, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if _, err := w.Orphans(scan, 0, true); err != nil {
				log.Print("vector reconciliation failed")
			}
			cancel()
		default:
		}
		worked, err := w.Step(ctx)
		if err != nil && !errors.Is(err, retrieval.ErrStale) && ctx.Err() == nil {
			log.Print("vector worker iteration failed")
		}
		if !worked || err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func (w *Worker) Step(parent context.Context) (bool, error) {
	claim := w.Store.Claim
	if limiter, ok := w.Model.(interface{ Paused() bool }); ok && limiter.Paused() {
		deletions, ok := w.Store.(interface {
			ClaimDelete(context.Context, time.Duration) (model.DocumentVectorJob, error)
		})
		if !ok {
			return false, nil
		}
		claim = deletions.ClaimDelete
	}
	j, err := claim(parent, w.Lease)
	if err != nil || j.ID == 0 {
		return false, err
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(w.Lease / 4)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if w.Store.Renew(ctx, j, w.Lease) != nil {
					cancel()
					return
				}
			}
		}
	}()
	r := retrieval.Revision{DocumentID: j.DocumentID, Generation: j.Generation}
	if j.Action == "delete" {
		err = w.Vectors.Delete(ctx, j.UserID, r)
	} else {
		err = w.build(ctx, j, r)
	}
	cancel()
	<-done
	if parent.Err() != nil {
		return true, parent.Err()
	}
	reason := ""
	var delay time.Duration
	if err != nil {
		reason = "index operation failed"
		permanent := errors.Is(err, errInvalid) || w.Permanent != nil && w.Permanent(err)
		if permanent {
			reason = "invalid embedding input, credentials or index configuration"
		} else if j.Attempts <= len(backoff) {
			delay = backoff[j.Attempts-1]
		}
		if errors.Is(err, ErrMismatch) {
			reason = ErrMismatch.Error()
		}
	}
	return true, w.Store.Finish(parent, j, reason, delay)
}

func (w *Worker) build(ctx context.Context, j model.DocumentVectorJob, r retrieval.Revision) error {
	x, err := w.Store.Index(ctx, j.UserID, j.DocumentID)
	if err != nil {
		return err
	}
	if x.Generation != j.Generation || x.Status != "processing" {
		return retrieval.ErrStale
	}
	if !w.matchesSpec(x) {
		return errInvalid
	}
	doc, err := w.sourceDocument(ctx, j.UserID, j.DocumentID, x.ContentHash)
	if err != nil {
		return err
	}
	// Resume only batches whose complete metadata still matches the source.
	existing := map[retrieval.Section]bool{}
	if x.IndexedSections > 0 {
		stored, err := w.Vectors.Sections(ctx, j.UserID, r)
		if err != nil {
			return err
		}
		for _, p := range stored {
			existing[p] = true
		}
	}
	after := -1
	for n := 0; n < x.TotalSections; {
		rows, err := w.Store.Batch(ctx, j.DocumentID, after, w.BatchSize)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return ErrMismatch
		}
		inputs := make([]string, len(rows))
		points := make([]retrieval.Point, len(rows))
		complete := true
		for i, row := range rows {
			inputs[i] = retrieval.Input(doc.FileName, row.Heading, row.Text)
			points[i].Section = metadata(row, inputs[i])
			complete = complete && existing[points[i].Section]
		}
		if err = w.Store.Progress(ctx, j, n); err != nil {
			return err
		}
		if complete {
			n += len(rows)
			after = rows[len(rows)-1].Position
			continue
		}
		vecs, err := w.Model.EmbedDocuments(ctx, inputs)
		if err != nil {
			return err
		}
		if len(vecs) != len(rows) {
			return errInvalid
		}
		for i, v := range vecs {
			if len(v) != x.Dimension {
				return errInvalid
			}
			points[i].Vector = v
		}
		if err = w.Store.Progress(ctx, j, n); err != nil {
			return err
		}
		err = w.Vectors.Upsert(ctx, j.UserID, r, points)
		n += len(rows)
		if err == nil {
			err = w.Store.Progress(ctx, j, n)
		}
		if err != nil {
			// A timeout does not prove that the server rejected the write.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if e := w.Store.Compensate(cleanup, retrieval.StoredRevision{UserID: j.UserID, Revision: r}); e != nil {
				log.Print("vector compensation deferred to reconciliation")
			}
			return err
		}
		after = rows[len(rows)-1].Position
	}
	return w.Verify(ctx, x)
}

func metadata(row model.DocumentSection, input string) retrieval.Section {
	return retrieval.Section{ID: row.ID, Position: row.Position, ContentHash: retrieval.Hash(input)}
}

func (w *Worker) matchesSpec(x model.DocumentVectorIndex) bool {
	return x.TotalSections > 0 && x.EmbeddingModel == w.Spec.Model && x.Dimension == w.Spec.Dimension && x.IndexVersion == w.Spec.Version
}

func (w *Worker) sourceDocument(ctx context.Context, owner int64, id uint, hash string) (model.Document, error) {
	doc, err := w.Store.Document(ctx, owner, id)
	if err == nil && retrieval.Hash(doc.Content) != hash {
		return model.Document{}, ErrMismatch
	}
	return doc, err
}
