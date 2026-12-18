package rag

import (
	"GopherAI/internal/domain/retrieval"
	"context"
	"errors"
	"testing"
)

func TestEvidenceRules(t *testing.T) {
	docs := lexicalDocs(1, 2)
	d := docs[0]
	byID := map[uint]Snapshot{1: d}
	for _, tc := range []struct{ q, bad, good string }{
		{"ERR-255 如何解决", "ERR-2550 连接失败", "ERR-255 需要重启"},
		{"v1.3 发布记录", "v1.30 更新", "v1.3 上线"},
		{"2026年5月7日 安排", "2026年5月8日 举行", "2026年5月7日 开幕"},
		{"营业时间", "大厅设在二楼", "大厅下午五点关闭"},
		{"相机的保修政策", "相机售价 1000 元", "相机质保一年"},
		{"旗舰型续航", "标准型续航 10 小时", "旗舰型续航 20 小时"},
	} {
		d.Sections[0].Text = tc.bad
		d.Sections[1].Text = tc.good
		hits := RecallLexical(docs, "窗口", retrieval.LexicalLimits{PerFile: 3})
		if len(hits) != 0 {
			t.Fatal(hits)
		}
		for i, s := range d.Sections {
			hits = append(hits, retrieval.Candidate{Revision: retrieval.Revision{DocumentID: 1}, Section: retrieval.Section{ID: s.ID, Position: i, ContentHash: retrieval.Hash(retrieval.Input(d.Document.FileName, s.Heading, s.Text))}, VectorRank: i + 1, VectorScore: .81 - float32(i)*.15})
		}
		if got := rankEvidence(tc.q, byID, hits, Relevance, true); len(got) != 1 || got[0].ID != 101 {
			t.Fatal(tc.q, got)
		}
	}
}

type exactFixture struct {
	*fixture
	doc      Snapshot
	rescored int
	broken   bool
}

func (f *exactFixture) Rescore(_ context.Context, owner int64, revs []retrieval.Revision, v []float32, targets []retrieval.Candidate) ([]retrieval.Candidate, error) {
	f.rescored++
	if owner != 9 || len(revs) != 1 || len(v) != 1 || v[0] != 1 || len(targets) != 2 {
		return nil, errors.New("unexpected rescore")
	}
	for i, h := range targets {
		s := f.doc.Sections[h.Position]
		targets[i].ContentHash = retrieval.Hash(retrieval.Input(f.doc.Document.FileName, s.Heading, s.Text))
		targets[i].VectorScore = .8
	}
	if f.broken {
		targets[0].ContentHash = "stale"
	}
	return targets, nil
}
func TestSupplement(t *testing.T) {
	docs := lexicalDocs(2, 3)
	f := &exactFixture{fixture: &fixture{rev: retrieval.Revision{DocumentID: 1, Generation: 3}}, doc: docs[0]}
	s := docs[0].Sections[0]
	f.hit = retrieval.Candidate{Revision: f.rev, VectorRank: 1, VectorScore: .8, Section: retrieval.Section{ID: s.ID, Position: s.Position, ContentHash: retrieval.Hash(retrieval.Input(docs[0].Document.FileName, s.Heading, s.Text))}}
	r := Retriever{Index: f, Model: f, Vectors: f, Limits: retrieval.LexicalLimits{PerFile: 8, TopK: 20}, Rerank: true}
	result, err := r.Retrieve(t.Context(), 9, docs, "窗口", Coverage)
	if err != nil || len(result.Matches) != 5 || result.Matches[1].DocumentID != 2 || f.calls != 1 || f.rescored != 1 {
		t.Fatal(result, err)
	}
	r.Strict = true
	f.broken = true
	if _, err = r.Retrieve(t.Context(), 9, docs[:1], "窗口", Coverage); err == nil {
		t.Fatal("accepted stale point")
	}
	r.Strict = false
	result, err = r.Retrieve(t.Context(), 9, docs[:1], "窗口", Coverage)
	if err != nil || len(result.Matches) != 3 || result.Matches[0].ID != 100 {
		t.Fatal(result, err)
	}
}

func TestComplementaryDates(t *testing.T) {
	docs := lexicalDocs(1, 2)
	docs[0].Sections[0].Text = "旧版申请截止日期为3月1日"
	docs[0].Sections[1].Text = "新版申请截止日期为3月8日"
	pool := RecallLexical(docs, "申请截止 3月8日", retrieval.LexicalLimits{PerFile: 3})
	hits := rankEvidence("申请截止 3月8日", map[uint]Snapshot{1: docs[0]}, pool, Relevance, true)
	if len(hits) != 2 || hits[0].ID != 101 {
		t.Fatal(hits)
	}
}

func TestWeakNeighbourGap(t *testing.T) {
	d := lexicalDocs(1, 2)[0]
	d.Sections[0].Text = "房间月底退租"
	d.Sections[1].Text = "汽车退租前加满油"
	byID := map[uint]Snapshot{1: d}
	var hits []retrieval.Candidate
	for i, s := range d.Sections {
		hits = append(hits, retrieval.Candidate{Revision: retrieval.Revision{DocumentID: 1}, Section: retrieval.Section{ID: s.ID, Position: i, ContentHash: retrieval.Hash(retrieval.Input(d.Document.FileName, s.Heading, s.Text))}, VectorRank: i + 1, VectorScore: 0.70, LexicalRank: i + 1, LexicalScore: 3})
	}
	for _, tc := range []struct {
		query string
		score float32
		want  int
	}{
		{"房间何时退租", .62, 1}, {"房间何时退租", .66, 2}, {"房间何时退租，汽车呢", .62, 2}, {"房间何时退租；汽车呢", .62, 2},
	} {
		hits[1].VectorScore = tc.score
		if got := rankEvidence(tc.query, byID, hits, Relevance, true); len(got) != tc.want || got[0].ID != hits[0].ID {
			t.Errorf("%+v got %v", tc, got)
		}
	}
}

func TestCoverageKeepsOtherFileForShortQuery(t *testing.T) {
	docs := lexicalDocs(2, 1)
	byID := map[uint]Snapshot{}
	var hits []retrieval.Candidate
	for i, d := range docs {
		s := d.Sections[0]
		byID[d.Document.ID] = d
		hits = append(hits, retrieval.Candidate{Revision: retrieval.Revision{DocumentID: d.Document.ID}, Section: retrieval.Section{ID: s.ID, Position: 0, ContentHash: retrieval.Hash(retrieval.Input(d.Document.FileName, s.Heading, s.Text))}, VectorRank: i + 1, VectorScore: .7 - float32(i)*.15, LexicalRank: i + 1, LexicalScore: 3})
	}
	if len(rankEvidence("活动日期", byID, hits, Coverage, true)) != 2 || len(rankEvidence("活动日期", byID, hits, Relevance, true)) != 1 {
		t.Fatal("short coverage query lost the second document")
	}
}

func TestDatedSubject(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"培训签到 7月2日开始", true}, {"培训报名 编号abc123", false}, {"会议签到 7月2日开始", false}, {"培训 08:00", false},
	} {
		if datedSubject("培训日期", tc.body) != tc.want {
			t.Errorf("date match: %s", tc.body)
		}
	}
}

func TestCredentialAndLanguageEvidence(t *testing.T) {
	for _, tc := range []struct {
		q, body string
		want    bool
	}{
		{"卡片丢了如何避免盗用", "遗失借阅凭证请及时挂失", true},
		{"银行卡丢失如何冻结", "读者证挂失", false},
		{"卡丢了怎么防冒用", "停车卡申请手续", false},
		{"钥匙丢了如何挂失", "凭证挂失", false},
	} {
		if lossRemedy(tc.q, tc.body) != tc.want {
			t.Error(tc)
		}
	}
	for _, tc := range []struct {
		q, body  string
		conflict bool
	}{
		{"中文期刊复印", "外文期刊可复印", true}, {"外语书借期", "中文图书", true},
		{"中文与外文报刊区别", "中文报刊", false}, {"中文资料", "中英文资料通用", false},
		{"外文资料", "所有资料", false},
		{"请用中文解释", "外文资料", false}, {"外文报刊如何翻译", "中文报刊", false},
	} {
		if languageConflict(tc.q, tc.body) != tc.conflict {
			t.Error(tc)
		}
	}
}
