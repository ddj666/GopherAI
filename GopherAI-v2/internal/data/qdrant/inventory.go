package qdrant

import (
	"GopherAI/internal/domain/retrieval"
	"context"
	"errors"
	sdk "github.com/qdrant/go-client/qdrant"
	"time"
)

var ErrInvalidPoint = errors.New("invalid vector metadata")

func (c *Client) scan(ctx context.Context, f *sdk.Filter, visit func(*sdk.RetrievedPoint) error) error {
	req := &sdk.ScrollPoints{CollectionName: c.collection, Filter: f, Limit: sdk.PtrOf(uint32(128)), WithPayload: sdk.NewWithPayload(true), WithVectors: sdk.NewWithVectors(false)}
	for {
		page, cancel := context.WithTimeout(ctx, 15*time.Second)
		rows, next, err := c.db.ScrollAndOffset(page, req)
		cancel()
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := visit(row); err != nil {
				return err
			}
		}
		if next == nil {
			return nil
		}
		req.Offset = next
	}
}

func (c *Client) Sections(ctx context.Context, user int64, r retrieval.Revision) ([]retrieval.Section, error) {
	f, err := c.filter(user, []retrieval.Revision{r})
	if err != nil {
		return nil, err
	}
	var sections []retrieval.Section
	err = c.scan(ctx, f, func(row *sdk.RetrievedPoint) error {
		p := row.GetPayload()
		pos, ok := p["position"].GetKind().(*sdk.Value_IntegerValue)
		if !ok {
			return ErrInvalidPoint
		}
		s := retrieval.Section{ID: uint(p["section_id"].GetIntegerValue()), Position: int(pos.IntegerValue), ContentHash: p["content_hash"].GetStringValue()}
		if !validSection(s) || row.GetId().GetUuid() != c.pointID(user, r, s.Position) {
			return ErrInvalidPoint
		}
		sections = append(sections, s)
		return nil
	})
	return sections, err
}

func (c *Client) Revisions(ctx context.Context, user int64) ([]retrieval.StoredRevision, error) {
	f := &sdk.Filter{Must: []*sdk.Condition{sdk.NewMatchKeyword("index_version", c.version)}}
	if user > 0 {
		f.Must = append(f.Must, sdk.NewMatchInt("user_id", user))
	}
	seen := map[retrieval.StoredRevision]bool{}
	var rows []retrieval.StoredRevision
	err := c.scan(ctx, f, func(row *sdk.RetrievedPoint) error {
		p := row.GetPayload()
		r := retrieval.StoredRevision{UserID: p["user_id"].GetIntegerValue(), Revision: retrieval.Revision{DocumentID: uint(p["document_id"].GetIntegerValue()), Generation: p["generation"].GetIntegerValue()}}
		if r.UserID <= 0 || !validRevision(r.Revision) {
			return ErrInvalidPoint
		}
		if !seen[r] {
			seen[r] = true
			rows = append(rows, r)
		}
		return nil
	})
	return rows, err
}
