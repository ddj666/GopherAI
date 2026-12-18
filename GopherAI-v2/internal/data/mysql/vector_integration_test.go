package mysql

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/application/document"
	"GopherAI/internal/application/indexing"
	"GopherAI/internal/data/qdrant"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/retrieval"
	"GopherAI/internal/llm/bailian"
	documenttool "GopherAI/internal/tools/document"
	"GopherAI/model"
	"github.com/BurntSushi/toml"
	"github.com/google/uuid"
	sdk "github.com/qdrant/go-client/qdrant"
	"gorm.io/gorm"
)

type syntheticModel struct {
	paused bool
	calls  int
	fail   int
	wrong  bool
}

func (m *syntheticModel) Paused() bool { return m.paused }
func (m *syntheticModel) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	m.calls++
	if m.calls == m.fail {
		return nil, errors.New("do not persist this text")
	}
	if m.wrong {
		return nil, nil
	}
	rows := make([][]float32, len(texts))
	for i := range rows {
		rows[i] = make([]float32, 1024)
		rows[i][0] = 1
	}
	return rows, nil
}

type syntheticQuery struct{ calls int }

func (m *syntheticQuery) EmbedQuery(context.Context, string) ([]float32, error) {
	m.calls++
	vec := make([]float32, 1024)
	vec[0] = 1
	return vec, nil
}

type delayedWrite struct {
	*qdrant.Client
	before func()
}

func (v delayedWrite) Upsert(ctx context.Context, user int64, r retrieval.Revision, b []retrieval.Point) error {
	v.before()
	return v.Client.Upsert(ctx, user, r, b)
}

func TestVectorLifecycle(t *testing.T) {
	ctx := context.Background()
	host := os.Getenv("GOPHERAI_TEST_QDRANT_HOST")
	if host == "" {
		t.Skip("isolated Qdrant not configured")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	port, err := strconv.Atoi(os.Getenv("GOPHERAI_TEST_QDRANT_PORT"))
	must(err)
	db := openTestDB(t)
	must(db.AutoMigrate(&model.User{}, &model.Document{}, &model.DocumentSection{}, &model.DocumentVectorIndex{}, &model.DocumentVectorJob{}))
	if !db.Migrator().HasTable("document_vector_indexes") || !db.Migrator().HasTable("document_vector_jobs") {
		t.Fatal("unexpected vector tables")
	}
	key := uuid.NewString()
	user := model.User{Username: key}
	must(db.Create(&user).Error)
	defer db.Unscoped().Delete(&user)
	spec := retrieval.Spec{Version: key, Model: "synthetic", Dimension: 1024}
	cfg := config.QdrantConfig{Host: host, GRPCPort: port, Collection: "gopherai_test_" + key, IndexVersion: key}
	v, err := qdrant.New(cfg)
	must(err)
	defer v.Close()
	must(v.EnsureCollection(ctx))
	defer func() {
		admin, err := sdk.NewClient(&sdk.Config{Host: host, Port: port, SkipCompatibilityCheck: true})
		must(err)
		defer admin.Close()
		must(admin.DeleteCollection(ctx, cfg.Collection))
	}()
	defer func() {
		ids := db.Unscoped().Model(&model.Document{}).Select("id").Where("user_id=?", user.ID)
		db.Where("document_id IN (?)", ids).Delete(&model.DocumentSection{})
		db.Where("user_id=?", user.ID).Delete(&model.DocumentVectorJob{})
		db.Where("user_id=?", user.ID).Delete(&model.DocumentVectorIndex{})
		db.Unscoped().Where("user_id=?", user.ID).Delete(&model.Document{})
	}()
	store := NewVectorStore(db, spec)
	repo := NewIndexedDocuments(db, spec)
	service := document.NewService(repo)
	service.SetIndex(store, true)
	fake := &syntheticModel{fail: 2}
	w := indexing.Worker{Store: store, Vectors: v, Model: fake, Spec: spec, BatchSize: 16, Lease: 120 * time.Second}
	step := func() {
		t.Helper()
		worked, err := w.Step(ctx)
		must(err)
		if !worked {
			t.Fatal("expected a job")
		}
	}
	state := func(id uint, want string) model.DocumentVectorIndex {
		t.Helper()
		x, err := store.Index(ctx, user.ID, id)
		must(err)
		if x.Status != want {
			t.Fatalf("want %s, got %s: %s", want, x.Status, x.LastError)
		}
		return x
	}
	// A rejected job must roll back sections and the original document.
	bad := NewIndexedDocuments(db, retrieval.Spec{Version: strings.Repeat("x", 70), Model: "invalid"})
	if _, err := document.NewService(bad).Upload(ctx, key, "bad.txt", strings.NewReader("rollback")); err == nil {
		t.Fatal("expected index error")
	}
	docs, err := repo.List(ctx, user.ID)
	must(err)
	if len(docs) != 0 {
		t.Fatal("partial upload")
	}
	var text strings.Builder
	for i := 0; i < 17; i++ {
		fmt.Fprintf(&text, "## 站点%d\n杭州服务窗口%d\n\n", i, i)
	}
	md, err := service.Upload(ctx, key, "stations.md", strings.NewReader(text.String()))
	must(err)
	fake.paused = true
	if claimed, err := w.Step(ctx); err != nil || claimed {
		t.Fatal("paused worker claimed upsert", err)
	}
	fake.paused = false
	if md.Index.Status != "pending" || md.Index.Total != 17 || md.Index.CanRetry {
		t.Fatal(md.Index)
	}
	if state(md.ID, "pending").TotalSections != 17 {
		t.Fatal("sections")
	}
	doc, err := repo.Read(ctx, user.ID, md.ID)
	must(err)
	parts, _, err := repo.Sections(ctx, user.ID, []uint{md.ID})
	must(err)
	if len(rag.Search([]rag.Snapshot{{Document: doc, Sections: parts[doc.ID]}}, "杭州", rag.Relevance)) == 0 {
		t.Fatal("lexical unavailable")
	}
	step()
	x := state(md.ID, "pending")
	detail, _, err := service.Get(ctx, key, md.ID)
	must(err)
	if detail.Index.Indexed != 16 || detail.Index.Total != 17 {
		t.Fatal(detail.Index)
	}
	if x.IndexedSections != 16 || strings.Contains(x.LastError, "persist") {
		t.Fatal(x)
	}
	var job model.DocumentVectorJob
	must(db.Where("document_id=?", md.ID).First(&job).Error)
	if job.Attempts != 1 || time.Until(job.NextRetryAt) < 5*time.Second {
		t.Fatal("backoff")
	}
	must(db.Model(&job).Update("next_retry_at", time.Now().Add(-time.Minute)).Error)
	step()
	if fake.calls != 3 {
		t.Fatal("already confirmed batch was embedded twice", fake.calls)
	}
	x = state(md.ID, "ready")
	must(w.Verify(ctx, x))
	listed, err := service.List(ctx, key)
	must(err)
	if len(listed) != 1 || listed[0].Index.Status != "ready" || listed[0].Index.CanRetry {
		t.Fatal(listed)
	}
	// A vector-only match must pass through the real tool and pinned SQL reader.
	query := &syntheticQuery{}
	hybrid := document.NewHybridService(repo, rag.Retriever{Index: store, Model: query, Vectors: v, Limits: retrieval.LexicalLimits{TopK: 20, PerFile: 8}, Strict: true})
	ids := []uint{md.ID}
	lookup := documenttool.NewSearch(hybrid.ForTurn(), citation.New(ids).Add, user.ID, true, ids)
	denied := lookup.Execute(ctx, documenttool.Query{Text: "出行", IDs: []uint{md.ID + 1}})
	if denied.Status != "out_of_scope" || query.calls != 0 {
		t.Fatal(denied)
	}
	result := lookup.Execute(ctx, documenttool.Query{Text: "出行", Strategy: rag.Coverage})
	if result.Status != "ok" || len(result.Documents) != 5 || query.calls != 1 {
		t.Fatal(result, query.calls)
	}
	for _, ref := range result.Documents {
		found := false
		for _, s := range parts[md.ID] {
			if ref.StartLine == s.StartLine && ref.EndLine == s.EndLine && ref.Excerpt == s.Text {
				found = true
			}
		}
		if !found {
			t.Fatal(ref)
		}
	}
	lexical := document.NewService(NewDocuments(db))
	restored := documenttool.NewSearch(lexical.ForTurn(), citation.New(ids).Add, user.ID, true, ids)
	if got := restored.Execute(ctx, documenttool.Query{Text: "杭州", Strategy: rag.Coverage}); got.Status != "ok" || len(got.Documents) == 0 || query.calls != 1 {
		t.Fatal("lexical rollback", got.Status)
	}
	wrong := documenttool.NewSearch(hybrid.ForTurn(), citation.New(ids).Add, user.ID+1, true, ids)
	if got := wrong.Execute(ctx, documenttool.Query{Text: "出行"}); got.Status != "read_error" || query.calls != 1 {
		t.Fatal(got)
	}
	if os.Getenv("GOPHERAI_TEST_INDEX_LOAD") == "1" {
		big, err := service.Upload(ctx, key, "large.txt", strings.NewReader(strings.Repeat("synthetic passage for batch indexing. ", 25000)))
		must(err)
		done := make(chan error, 1)
		go func() { _, e := w.Step(ctx); done <- e }()
		count := 0
		var slowest time.Duration
	indexingLoad:
		for {
			select {
			case e := <-done:
				must(e)
				must(w.Verify(ctx, state(big.ID, "ready")))
				if count == 0 {
					t.Fatal("no overlapping queries")
				}
				t.Log("background bytes", 950000, "online searches", count, "max", slowest)
				must(service.Delete(ctx, key, big.ID))
				step()
				break indexingLoad
			default:
				start := time.Now()
				search := documenttool.NewSearch(hybrid.ForTurn(), citation.New(ids).Add, user.ID, true, ids)
				res := search.Execute(ctx, documenttool.Query{Text: "杭州", Strategy: rag.Coverage})
				if res.Status != "ok" {
					t.Fatal(res.Status)
				}
				count++
				slowest = max(slowest, time.Since(start))
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	rev := retrieval.Revision{DocumentID: md.ID, Generation: 1}
	ready, err := store.Ready(ctx, user.ID, []uint{md.ID})
	must(err)
	if len(ready) != 1 || ready[0] != rev {
		t.Fatal(ready)
	}
	other, err := store.Ready(ctx, user.ID+1, []uint{md.ID})
	must(err)
	if len(other) != 0 {
		t.Fatal("wrong owner")
	}
	// Corrupt a fingerprint without changing the count.
	v0 := make([]float32, 1024)
	v0[0] = 1
	badPoint := []retrieval.Point{{Section: retrieval.Section{ID: parts[doc.ID][0].ID, Position: 0, ContentHash: retrieval.Hash("other")}, Vector: v0}}
	must(v.Upsert(ctx, user.ID, rev, badPoint))
	if !errors.Is(w.Verify(ctx, x), indexing.ErrMismatch) {
		t.Fatal("fingerprint")
	}
	state(md.ID, "ready")
	must(store.Schedule(ctx, user.ID, md.ID, 1))
	if err := store.Finish(ctx, job, "", 0); !errors.Is(err, retrieval.ErrStale) {
		t.Fatal("old attempt published", err)
	}
	step()
	step()
	x = state(md.ID, "ready")
	if x.Generation != 2 {
		t.Fatal("generation")
	}
	must(v.Upsert(ctx, user.ID, rev, badPoint))
	for _, repair := range []bool{false, true} {
		n, err := w.Orphans(ctx, user.ID, repair)
		must(err)
		if n != 1 {
			t.Fatal(n)
		}
	}
	step()
	must(w.Verify(ctx, x))
	must(service.Delete(ctx, key, md.ID))
	if _, err := repo.Read(ctx, user.ID, md.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("deleted document visible")
	}
	step()
	state(md.ID, "deleted")
	ready, err = store.Ready(ctx, user.ID, []uint{md.ID})
	must(err)
	if len(ready) != 0 {
		t.Fatal("deleted revision")
	}

	txt, err := document.NewService(NewDocuments(db)).Upload(ctx, key, "old.txt", strings.NewReader("历史资料"))
	must(err)
	state(txt.ID, "")
	for i := 0; i < 2; i++ {
		must(store.Schedule(ctx, user.ID, txt.ID, 0))
	}
	var acquired = make(chan model.DocumentVectorJob, 2)
	for i := 0; i < 2; i++ {
		go func() {
			j, e := store.Claim(ctx, time.Minute)
			if e != nil {
				t.Error(e)
			}
			acquired <- j
		}()
	}
	first, second := <-acquired, <-acquired
	if first.ID == 0 {
		first, second = second, first
	}
	if first.ID == 0 || second.ID != 0 {
		t.Fatal("lease contention")
	}
	must(store.Renew(ctx, first, 2*time.Minute))
	must(db.Model(&first).Update("lease_until", time.Now().Add(-time.Minute)).Error)
	replacement, err := NewVectorStore(db, spec).Claim(ctx, time.Minute)
	must(err)
	if replacement.ID != first.ID || replacement.LeaseToken == first.LeaseToken {
		t.Fatal("reclaim")
	}
	if !errors.Is(store.Finish(ctx, first, "", 0), retrieval.ErrStale) {
		t.Fatal("expired lease accepted")
	}
	must(store.Finish(ctx, replacement, "failure", 0))
	state(txt.ID, "failed")
	failed, _, err := service.Get(ctx, key, txt.ID)
	must(err)
	if failed.Index.Status != "failed" || !failed.Index.CanRetry {
		t.Fatal(failed.Index)
	}
	if !errors.Is(store.Reindex(ctx, user.ID+1, txt.ID), gorm.ErrRecordNotFound) {
		t.Fatal("foreign document")
	}
	clicks := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { clicks <- service.Reindex(ctx, key, txt.ID) }()
	}
	success := 0
	for i := 0; i < 2; i++ {
		if e := <-clicks; e == nil {
			success++
		} else if !errors.Is(e, document.ErrNotRetryable) {
			t.Fatal(e)
		}
	}
	if success != 1 {
		t.Fatal("duplicate reindex", success)
	}
	state(txt.ID, "pending")
	fake.wrong = true
	step()
	state(txt.ID, "failed")
	fake.wrong = false
	must(store.Retry(ctx, user.ID, txt.ID))
	step()
	must(w.Verify(ctx, state(txt.ID, "ready")))
	must(service.Delete(ctx, key, txt.ID))
	if !errors.Is(service.Reindex(ctx, key, txt.ID), gorm.ErrRecordNotFound) {
		t.Fatal("deleted document")
	}
	fake.paused = true
	step()
	fake.paused = false

	late, err := service.Upload(ctx, key, "race.txt", strings.NewReader("late data"))
	must(err)
	w.Vectors = delayedWrite{v, func() {
		must(service.Delete(ctx, key, late.ID))
		step()
		state(late.ID, "deleted")
	}}
	if _, err := w.Step(ctx); !errors.Is(err, retrieval.ErrStale) {
		t.Fatal("late write", err)
	}
	w.Vectors = v
	step()
	state(late.ID, "deleted")
	if os.Getenv("GOPHERAI_TEST_BAILIAN") == "1" {
		var conf config.Config
		_, err := toml.DecodeFile("../../../config/config.example.toml", &conf)
		must(err)
		client, err := bailian.New(conf.RAG)
		must(err)
		w.Model = client
		live, err := service.Upload(ctx, key, "规则.md", strings.NewReader("## 休假\n工作一年可申请五天年假。\n\n## 打印\n打印机缺纸请补纸。"))
		must(err)
		step()
		must(w.Verify(ctx, state(live.ID, "ready")))
		query, err := client.EmbedQuery(ctx, "上班一年能休几天？")
		must(err)
		hits, err := v.Search(ctx, user.ID, []retrieval.Revision{{DocumentID: live.ID, Generation: 1}}, query, 2)
		must(err)
		if len(hits) != 2 || hits[0].Position != 0 {
			t.Fatal("real ranking")
		}
		if os.Getenv("GOPHERAI_TEST_RAG_STREAM") == "1" {
			measureRetrieval(t, repo, user.ID, live.ID, rag.Retriever{Index: store, Model: client, Vectors: v, Limits: conf.RAG.HybridLexicalLimits()})
		}
		must(service.Delete(ctx, key, live.ID))
		step()
		t.Log("live document upload, query and deletion passed")
	}
	remains, err := v.Revisions(ctx, user.ID)
	must(err)
	if len(remains) != 0 {
		t.Fatal("orphan", remains)
	}
}
