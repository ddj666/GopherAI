package qdrant

import (
	"context"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"GopherAI/config"
	"GopherAI/internal/domain/retrieval"
	"github.com/google/uuid"
	sdk "github.com/qdrant/go-client/qdrant"
)

func axis(i int) []float32 {
	v := make([]float32, Dimensions)
	v[i] = 1
	return v
}

func point(id uint, pos int) retrieval.Point {
	return retrieval.Point{Section: retrieval.Section{ID: id, Position: pos, ContentHash: strings.Repeat("a", 64)}, Vector: axis(pos)}
}

func TestRejectUnsafeRequests(t *testing.T) {
	c := &Client{version: "v1"}
	ctx := context.Background()
	r := retrieval.Revision{DocumentID: 11, Generation: 2}
	for _, scope := range [][]retrieval.Revision{nil, {{}}, {{DocumentID: 11}}, {r, {DocumentID: 11, Generation: 3}}} {
		if _, err := c.Search(ctx, 1, scope, axis(0), 20); err == nil {
			t.Fatal(scope)
		}
	}
	if c.Delete(ctx, 0, r) == nil || c.Delete(ctx, 1, retrieval.Revision{}) == nil {
		t.Fatal("unsafe delete")
	}
	for _, v := range [][]float32{{1}, make([]float32, Dimensions), append([]float32{float32(math.NaN())}, axis(0)[1:]...)} {
		p := point(2, 1)
		p.Vector = v
		if c.Upsert(ctx, 1, r, []retrieval.Point{point(1, 0), p}) == nil {
			t.Fatal("bad point")
		}
		if _, err := c.Search(ctx, 1, []retrieval.Revision{r}, v, 1); err == nil {
			t.Fatal("bad query")
		}
	}
	if c.Upsert(ctx, 1, r, []retrieval.Point{point(1, 0), point(2, 0)}) == nil {
		t.Fatal("duplicate position")
	}
}

func TestQdrantIntegration(t *testing.T) {
	host := os.Getenv("GOPHERAI_TEST_QDRANT_HOST")
	if host == "" {
		t.Skip("isolated Qdrant not configured")
	}
	port, err := strconv.Atoi(os.Getenv("GOPHERAI_TEST_QDRANT_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.QdrantConfig{Host: host, GRPCPort: port, Collection: "gopherai_test_" + uuid.NewString(), IndexVersion: "bge-m3-v1"}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cleanup := func(name string) {
		clean, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := c.db.DeleteCollection(clean, name); err != nil {
			t.Error(err)
		}
	}
	defer cleanup(c.collection)
	must(c.EnsureCollection(ctx))
	must(c.EnsureCollection(ctx))
	info, err := c.db.GetCollectionInfo(ctx, c.collection)
	must(err)
	if len(info.GetPayloadSchema()) != 4 {
		t.Fatal("missing indexes")
	}
	wrong := *c
	wrong.collection += "_wrong"
	must(c.db.CreateCollection(ctx, &sdk.CreateCollection{CollectionName: wrong.collection, VectorsConfig: sdk.NewVectorsConfig(&sdk.VectorParams{Size: 3, Distance: sdk.Distance_Dot})}))
	defer cleanup(wrong.collection)
	if wrong.EnsureCollection(ctx) == nil {
		t.Fatal("incompatible collection")
	}
	a := retrieval.Revision{DocumentID: 11, Generation: 2}
	b := retrieval.Revision{DocumentID: 12, Generation: 5}
	late := retrieval.Revision{DocumentID: 11, Generation: 5}
	batch := []retrieval.Point{point(1, 0), point(2, 1)}
	must(c.Upsert(ctx, 1, a, batch))
	must(c.Upsert(ctx, 1, a, batch))
	count, err := c.db.Count(ctx, &sdk.CountPoints{CollectionName: c.collection, Exact: sdk.PtrOf(true)})
	must(err)
	if count != 2 {
		t.Fatal(count)
	}
	must(c.Upsert(ctx, 1, b, []retrieval.Point{point(3, 2)}))
	must(c.Upsert(ctx, 2, a, []retrieval.Point{point(4, 0)}))
	must(c.Upsert(ctx, 1, late, []retrieval.Point{point(5, 0)}))
	must(c.Upsert(ctx, 1, retrieval.Revision{DocumentID: 12, Generation: 2}, []retrieval.Point{point(6, 0)}))
	other := *c
	other.version = "bge-m3-v2"
	must(other.Upsert(ctx, 1, a, []retrieval.Point{point(7, 0)}))
	search := func(client *Client, user int64, scope []retrieval.Revision, limit uint64, want ...uint) {
		t.Helper()
		hits, err := client.Search(ctx, user, scope, axis(0), limit)
		must(err)
		if len(hits) != len(want) {
			t.Fatalf("unexpected hits %v for %v", hits, want)
		}
		ids := map[uint]bool{}
		for i, h := range hits {
			if h.VectorRank != i+1 || h.LexicalRank != 0 {
				t.Fatal("unexpected rank", h)
			}
			ids[h.ID] = true
		}
		for _, id := range want {
			if !ids[id] {
				t.Fatal(hits)
			}
		}
		if len(want) > 0 && want[0] == 1 && (hits[0].ID != 1 || hits[0].VectorScore < 0.999) {
			t.Fatal(hits)
		}
	}
	search(c, 1, []retrieval.Revision{a, b}, 20, 1, 2, 3)
	search(c, 1, []retrieval.Revision{a}, 1, 1)
	targets := []retrieval.Candidate{{Revision: a, Section: batch[1].Section}, {Revision: late, Section: batch[0].Section}}
	times := make([]time.Duration, 20)
	for i := range times {
		start := time.Now()
		_, e := c.Rescore(ctx, 1, []retrieval.Revision{a, b}, axis(0), targets)
		must(e)
		times[i] = time.Since(start)
	}
	slices.Sort(times)
	t.Log("exact rescore P95", times[18])
	rescored, err := c.Rescore(ctx, 1, []retrieval.Revision{a, b}, axis(0), targets)
	must(err)
	if len(rescored) != 1 || rescored[0].ID != 2 || rescored[0].VectorScore != 0 {
		t.Fatal(rescored)
	}
	rescored, err = c.Rescore(ctx, 2, []retrieval.Revision{a}, axis(0), targets)
	must(err)
	if len(rescored) != 0 {
		t.Fatal(rescored)
	}
	search(c, 1, []retrieval.Revision{b}, 20, 3)
	search(c, 3, []retrieval.Revision{a}, 20)
	must(c.Delete(ctx, 1, a))
	must(c.Delete(ctx, 1, a))
	search(c, 1, []retrieval.Revision{a, b}, 20, 3)
	search(c, 2, []retrieval.Revision{a}, 20, 4)
	search(c, 1, []retrieval.Revision{late}, 20, 5)
	search(&other, 1, []retrieval.Revision{a}, 20, 7)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := c.Search(stopped, 1, []retrieval.Revision{b}, axis(0), 1); err == nil {
		t.Fatal("ignored cancellation")
	}
}
