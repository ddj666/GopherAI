package rag

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"GopherAI/common/metrics"
	"GopherAI/internal/domain/retrieval"
)

type queryFunc func(context.Context, string) ([]float32, error)

func (f queryFunc) EmbedQuery(ctx context.Context, q string) ([]float32, error) { return f(ctx, q) }

func TestVectorCache(t *testing.T) {
	c := NewQueryCache(retrieval.Spec{Model: "mock", Version: "1", Dimension: 1024})
	var calls atomic.Int32
	embed := queryFunc(func(ctx context.Context, q string) ([]float32, error) {
		calls.Add(1)
		v := make([]float32, 1024)
		v[0] = 1
		return v, nil
	})
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _, err := c.embed(t.Context(), embed, int64(1+i%4), "same")
			if err != nil || v[0] != 1 {
				t.Error("bad cached value")
				return
			}
			v[0] = 0
		}()
	}
	wg.Wait()
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
	t.Log("128 queries, four accounts", time.Since(start))
	check := func(q string, hit bool) {
		v, got, err := c.embed(t.Context(), embed, 1, q)
		if err != nil || got != hit || v[0] != 1 {
			t.Fatal(q, got, err)
		}
	}
	check("same", true)
	check("same ", false)
	c.spec.Version = "2"
	check("same", false)
	item := c.lru.Front().Value.(cachedVector)
	item.until = time.Now()
	c.lru.Front().Value = item
	check("same", false)
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	for i := 0; i < 513; i++ {
		check(fmt.Sprint(i), false)
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	t.Log("cache heap delta bytes", int64(b.HeapAlloc)-int64(a.HeapAlloc))
	if len(c.entries) != 512 || len(c.pending) != 0 {
		t.Fatal("unbounded")
	}
	check("0", false)
	bad := queryFunc(func(context.Context, string) ([]float32, error) { return []float32{1}, nil })
	if _, _, err := c.embed(t.Context(), bad, 1, "invalid"); err == nil {
		t.Fatal("dimension")
	}
	check("invalid", false)
}

type offline struct{ *fixture }

func (offline) Search(context.Context, int64, []retrieval.Revision, []float32, uint64) ([]retrieval.Candidate, error) {
	return nil, errors.New("offline")
}
func TestRetrievalFaults(t *testing.T) {
	docs := lexicalDocs(1, 3)
	f := &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 1}}
	r := Retriever{Index: f, Model: f, Vectors: offline{f}, Limits: retrieval.LexicalLimits{PerFile: 8, TopK: 20}, Cache: NewQueryCache(retrieval.Spec{Dimension: 1})}
	var values map[string]any
	ctx, meter := metrics.Start(metrics.ObserveChat(t.Context(), func(v map[string]any) { values = v }), time.Now(), "synthetic", false)
	for i := 0; i < 2; i++ {
		x, err := r.Retrieve(ctx, 9, docs, "窗口", Coverage)
		if err != nil || len(x.Matches) != 3 || x.Timing.Reason != "vector_unavailable" || x.Timing.CacheHit != (i == 1) {
			t.Fatal(x, err)
		}
	}
	meter.Log("ok")
	if len(values["rag_searches"].([]metrics.Retrieval)) != 2 || f.calls != 1 {
		t.Fatal(values)
	}
	started := make(chan struct{}, 2)
	stopped := make(chan struct{}, 2)
	r.Model = queryFunc(func(ctx context.Context, q string) ([]float32, error) {
		started <- struct{}{}
		<-ctx.Done()
		stopped <- struct{}{}
		return nil, ctx.Err()
	})
	canceled, cancel := context.WithCancel(ctx)
	go func() { <-started; cancel() }()
	if _, err := r.Retrieve(canceled, 9, docs, "窗口1", Coverage); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("orphan query")
	}
	start := time.Now()
	x, err := r.Retrieve(ctx, 9, docs, "窗口 ", Coverage)
	if err != nil || len(x.Matches) != 3 || !x.Timing.Degraded || time.Since(start) > time.Second {
		t.Fatal(x, err)
	}
}

func TestFallbackOriginalOrder(t *testing.T) {
	docs := lexicalDocs(10, 10)
	for i := 1; i < 9; i++ {
		for j := range docs[i].Sections {
			docs[i].Sections[j].Text = docs[0].Sections[j].Text
		}
	}
	f := &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 1}}
	for _, strategy := range []Strategy{Coverage, Relevance} {
		for _, n := range []int{1, 3, 8} {
			r := Retriever{Index: f, Model: f, Vectors: offline{f}, Limits: retrieval.LexicalLimits{PerFile: n, TopK: 2}}
			x, err := r.Retrieve(t.Context(), 9, docs, "窗口", strategy)
			if err != nil || !reflect.DeepEqual(x.Matches, Search(docs, "窗口", strategy)) {
				t.Fatal(strategy, n, x, err)
			}
		}
	}
}
