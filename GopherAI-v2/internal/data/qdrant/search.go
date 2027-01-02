package qdrant

import (
	"GopherAI/internal/domain/retrieval"
	"context"
	"fmt"
	sdk "github.com/qdrant/go-client/qdrant"
)

func (c *Client) filter(user int64, scope []retrieval.Revision) (*sdk.Filter, error) {
	if user <= 0 || len(scope) == 0 {
		return nil, fmt.Errorf("missing vector scope")
	}
	f := &sdk.Filter{Must: []*sdk.Condition{sdk.NewMatchInt("user_id", user), sdk.NewMatchKeyword("index_version", c.version)}}
	seen := map[uint]bool{}
	for _, r := range scope {
		if !validRevision(r) || seen[r.DocumentID] {
			return nil, fmt.Errorf("invalid or ambiguous document revision")
		}
		seen[r.DocumentID] = true
		f.Should = append(f.Should, sdk.NewFilterAsCondition(&sdk.Filter{Must: []*sdk.Condition{sdk.NewMatchInt("document_id", int64(r.DocumentID)), sdk.NewMatchInt("generation", r.Generation)}}))
	}
	return f, nil
}

// Search returns metadata only. Text and citation lines must come from the trusted snapshot.
func (c *Client) Search(ctx context.Context, user int64, scope []retrieval.Revision, vector []float32, limit uint64) ([]retrieval.Candidate, error) {
	return c.query(ctx, user, scope, vector, limit, nil)
}

// Rescore restricts the exact query to the requested point IDs in addition to
// the usual owner, version and per-document generation filters.
func (c *Client) Rescore(ctx context.Context, user int64, scope []retrieval.Revision, vector []float32, targets []retrieval.Candidate) ([]retrieval.Candidate, error) {
	if len(targets) == 0 || len(targets) > 12 {
		return nil, fmt.Errorf("invalid rescore size")
	}
	return c.query(ctx, user, scope, vector, uint64(len(targets)), targets)
}

func (c *Client) query(ctx context.Context, user int64, scope []retrieval.Revision, vector []float32, limit uint64, targets []retrieval.Candidate) ([]retrieval.Candidate, error) {
	f, err := c.filter(user, scope)
	if err != nil {
		return nil, err
	}
	if !validVector(vector) || limit == 0 {
		return nil, fmt.Errorf("invalid vector or limit")
	}
	req := &sdk.QueryPoints{CollectionName: c.collection, Query: sdk.NewQueryDense(vector), Filter: f, Limit: &limit, WithPayload: sdk.NewWithPayload(true)}
	if len(targets) > 0 {
		ids := make([]*sdk.PointId, 0, len(targets))
		for _, t := range targets {
			if !validRevision(t.Revision) || t.Position < 0 {
				return nil, fmt.Errorf("invalid point")
			}
			ids = append(ids, sdk.NewIDUUID(c.pointID(user, t.Revision, t.Position)))
		}
		f.Must = append(f.Must, sdk.NewHasID(ids...))
		req.Params = &sdk.SearchParams{Exact: sdk.PtrOf(true)}
	}
	rows, err := c.db.Query(ctx, req)
	if err != nil {
		return nil, err
	}
	allowed := map[retrieval.Revision]bool{}
	for _, r := range scope {
		allowed[r] = true
	}
	out := make([]retrieval.Candidate, 0, len(rows))
	for _, row := range rows {
		p := row.GetPayload()
		r := retrieval.Revision{DocumentID: uint(p["document_id"].GetIntegerValue()), Generation: p["generation"].GetIntegerValue()}
		pos, ok := p["position"].GetKind().(*sdk.Value_IntegerValue)
		if !ok || !allowed[r] || p["user_id"].GetIntegerValue() != user || p["index_version"].GetStringValue() != c.version {
			continue
		}
		s := retrieval.Section{ID: uint(p["section_id"].GetIntegerValue()), Position: int(pos.IntegerValue), ContentHash: p["content_hash"].GetStringValue()}
		if !validSection(s) || row.GetId().GetUuid() != c.pointID(user, r, s.Position) {
			continue
		}
		out = append(out, retrieval.Candidate{Revision: r, Section: s, VectorRank: len(out) + 1, VectorScore: row.GetScore()})
	}
	return out, nil
}
