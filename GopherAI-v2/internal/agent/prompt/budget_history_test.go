package prompt

import (
	"GopherAI/internal/agent/history"
	"GopherAI/internal/agent/memory"
	"GopherAI/model"
	"context"
	"fmt"
	"github.com/cloudwego/eino/schema"
	"strings"
	"testing"
	"time"
)

type historyFixture struct {
	memory.Store
	n uint
}

func (f historyFixture) LoadSummary(context.Context, history.Scope) (model.SessionSummary, error) {
	return model.SessionSummary{UpdatedAt: time.Unix(10, 0), Content: "旧摘要", UpToTurn: 1, DocumentIDs: []uint{1}}, nil
}
func (f historyFixture) PromptMemories(context.Context, history.Scope, model.Message) ([]model.SessionMemory, uint64, error) {
	return []model.SessionMemory{{ID: 1, MemoryGroupID: "g", MemoryKey: "语言", Content: "记忆标记", DocumentIDs: []uint{1}}}, 0, nil
}
func (f historyFixture) TurnRows(_ context.Context, _ history.Scope, id uint) ([]promptHistory, error) {
	q := promptHistory{TurnID: id, Message: model.Message{ID: id, IsUser: true, Content: fmt.Sprintf("问题%d", id)}}
	if id == f.n {
		q.ImageID = "old-image"
	}
	a := promptHistory{TurnID: id, TrackedDocuments: true, ContextDocumentIDs: []uint{1}, Message: model.Message{Content: fmt.Sprintf("回复%d", id) + strings.Repeat("字", 1700)}}
	return []promptHistory{q, a}, nil
}
func (f historyFixture) Recent(ctx context.Context, s history.Scope, k int) ([]promptHistory, error) {
	var rows []promptHistory
	for i := f.n; i > f.n-uint(k); i-- {
		r, _ := f.TurnRows(ctx, s, i)
		rows = append(rows, r[1], r[0])
	}
	return rows, nil
}
func (f historyFixture) Overflow(ctx context.Context, s history.Scope, after, before uint, _ int, _ bool) ([]promptHistory, error) {
	var rows []promptHistory
	for i := after + 1; i < before; i++ {
		r, _ := f.TurnRows(ctx, s, i)
		rows = append(rows, r...)
	}
	return rows, nil
}
func (historyFixture) ResolveOrdinal(context.Context, history.Scope, uint) (uint, error) {
	panic("unexpected ordinal")
}
func (historyFixture) SearchEarlier(context.Context, history.Scope, []string) ([]promptHistory, error) {
	panic("unexpected search")
}
func TestBudgetHistory(t *testing.T) {
	for _, n := range []uint{10, 50, 100} {
		f := historyFixture{n: n}
		mgr := memory.New(f, nil)
		b := New(f, mgr, func(string, string) (string, error) { return "data:image/png;base64,AA==", nil })
		q := strings.Repeat("长", 10000)
		got, err := b.Build(t.Context(), Input{Question: model.Message{CreatedAt: time.Unix(20, 0), ImageID: "current", ID: n + 1, Content: q, IsUser: true}, DocumentIDs: []uint{1}, Retry: true})
		mgr.Close()
		if err != nil {
			t.Fatal(err)
		}
		start := got.Scope.ExpandBefore
		var visible strings.Builder
		var roles []schema.RoleType
		for _, m := range got.Messages {
			visible.WriteString(m.Content)
			if m.Role != schema.System {
				roles = append(roles, m.Role)
			}
		}
		t.Logf("history=%d before=%d after=%d roles=%v", n, n-7, start, roles)
		if start <= n-7 || start > n || got.EarlierInFull || len(roles) != 2*int(n-start+1)+1 || len(got.Messages[len(got.Messages)-1].MultiContent) != 2 || got.Messages[len(got.Messages)-1].MultiContent[0].Text != q {
			t.Fatal(start, len(roles))
		}
		for i, r := range roles {
			if (i%2 == 0) != (r == schema.User) {
				t.Fatal(roles)
			}
		}
		for _, mark := range []string{"旧摘要", "记忆标记", "imageId=old-image"} {
			if !strings.Contains(visible.String(), mark) {
				t.Fatal(mark)
			}
		}
		text, _, err := b.Expand(t.Context(), got.Scope, start-1)
		if err != nil || !strings.Contains(text, fmt.Sprintf("问题%d", start-1)) {
			t.Fatal(err)
		}
		for _, id := range []uint{start, n + 1, n + 2} {
			if _, _, err := b.Expand(t.Context(), got.Scope, id); err == nil {
				t.Fatal(id)
			}
		}
	}
}
