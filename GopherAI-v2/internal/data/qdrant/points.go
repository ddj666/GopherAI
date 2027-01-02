package qdrant

import (
	"GopherAI/internal/domain/retrieval"
	"context"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	sdk "github.com/qdrant/go-client/qdrant"
	"math"
	"time"
)

func validRevision(r retrieval.Revision) bool {
	return r.DocumentID > 0 && uint64(r.DocumentID) <= math.MaxInt64 && r.Generation > 0
}

func validSection(s retrieval.Section) bool {
	_, err := hex.DecodeString(s.ContentHash)
	return s.ID > 0 && uint64(s.ID) <= math.MaxInt64 && s.Position >= 0 && len(s.ContentHash) == 64 && err == nil
}

func validVector(v []float32) bool {
	if len(v) != Dimensions {
		return false
	}
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	return norm > 0 && norm <= math.MaxFloat32
}

func (c *Client) pointID(user int64, r retrieval.Revision, pos int) string {
	key := fmt.Sprintf("gopherai/%d/%d/%d/%s/%d", user, r.DocumentID, pos, c.version, r.Generation)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(key)).String()
}

// Upsert validates the whole batch before sending a single confirmed write.
func (c *Client) Upsert(ctx context.Context, user int64, r retrieval.Revision, batch []retrieval.Point) error {
	if user <= 0 || !validRevision(r) || len(batch) == 0 {
		return fmt.Errorf("invalid batch scope or size")
	}
	points := make([]*sdk.PointStruct, 0, len(batch))
	seen := map[int]bool{}
	for _, p := range batch {
		if !validSection(p.Section) || !validVector(p.Vector) || seen[p.Position] {
			return fmt.Errorf("invalid or duplicate section at position %d", p.Position)
		}
		seen[p.Position] = true
		payload := sdk.NewValueMap(map[string]any{"user_id": user, "document_id": int64(r.DocumentID), "generation": r.Generation, "index_version": c.version, "section_id": int64(p.ID), "position": int64(p.Position), "content_hash": p.ContentHash})
		points = append(points, &sdk.PointStruct{Id: sdk.NewIDUUID(c.pointID(user, r, p.Position)), Vectors: sdk.NewVectorsDense(p.Vector), Payload: payload})
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return completed(c.db.Upsert(ctx, &sdk.UpsertPoints{CollectionName: c.collection, Wait: sdk.PtrOf(true), Points: points}))
}

// Delete targets only the requested generation in this index version.
func (c *Client) Delete(ctx context.Context, user int64, r retrieval.Revision) error {
	f, err := c.filter(user, []retrieval.Revision{r})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return completed(c.db.Delete(ctx, &sdk.DeletePoints{CollectionName: c.collection, Wait: sdk.PtrOf(true), Points: sdk.NewPointsSelectorFilter(f)}))
}
