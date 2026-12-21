package loop

import (
	"GopherAI/config"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/tool"
	documenttool "GopherAI/internal/tools/document"
	historytool "GopherAI/internal/tools/history"
	imagetool "GopherAI/internal/tools/image"
	weathertool "GopherAI/internal/tools/weather"
	"context"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"slices"
	"strings"
	"testing"
)

func TestParseToolArgumentsExpandTurn(t *testing.T) {
	id, result := historytool.ParseExpand(`{"turnId":"12"}`)
	if result.Status != "" || id != 12 {
		t.Fatalf("got id=%d status=%q, want id 12 and no error", id, result.Status)
	}
	for _, raw := range []string{`{"turnId":""}`, `{"turnId":"abc"}`, `{"turnId":"0"}`, `{"turnId":"012"}`, `{"turnId":12}`, `{}`} {
		if _, result := historytool.ParseExpand(raw); result.Status != "invalid" {
			t.Fatalf("arguments %s must be rejected, got status %q", raw, result.Status)
		}
	}
}

func TestParseToolArgumentsKeepsExistingTools(t *testing.T) {
	if query, result := documenttool.ParseArguments(`{"query":"活动 地点","documentIds":["7",3,7]}`); result.Status != "" || query.Text != "活动 地点" || !slices.Equal(query.IDs, []uint{3, 7}) {
		t.Fatalf("search_document: query=%+v status=%q", query, result.Status)
	}
	if city, source, result := weathertool.ParseArguments(`{"city":"杭州","sourceRef":"D2"}`); result.Status != "" || city != "杭州" || source != "D2" {
		t.Fatalf("get_weather: city=%q source=%q status=%q", city, source, result.Status)
	}
	registry, err := tool.NewRegistry(imagetool.New("", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, found := registry.Lookup("delete_everything"); found {
		t.Fatal("unknown tool must not be registered")
	}
}

func TestParseTurnReferenceAcceptsIDAndOrdinal(t *testing.T) {
	cases := []struct {
		raw  string
		want uint
	}{
		{"T543", 543},
		{"543", 543},
		{"第 1 轮", 1},
		{"第12轮", 12},
		{"1轮", 1},
	}
	for _, item := range cases {
		id, result := historytool.ParseExpand(`{"turnId":"` + item.raw + `"}`)
		if result.Status != "" || id != item.want {
			t.Fatalf("%q: id=%d status=%q, want %d", item.raw, id, result.Status, item.want)
		}
	}
	if _, result := historytool.ParseExpand(`{"turnId":"abc"}`); result.Status != "invalid" {
		t.Fatalf("non-numeric turn reference must be rejected, got %q", result.Status)
	}
}

func TestParseToolArgumentsDescribeImage(t *testing.T) {
	const imageID = "7279f5d1-0444-4c08-a6d5-3b9ee18028a5"
	value, result := imagetool.ParseArguments(`{"imageId":"` + imageID + `"}`)
	if result.Status != "" || value != imageID {
		t.Fatalf("describe_image: value=%q status=%q", value, result.Status)
	}
	for _, raw := range []string{`{"imageId":""}`, `{"imageId":"abc"}`, `{}`} {
		if _, result := imagetool.ParseArguments(raw); result.Status != "invalid" {
			t.Fatalf("describe_image arguments %s must be rejected, got %q", raw, result.Status)
		}
	}
}

func TestToolQuotaKeepsExpansionsSeparate(t *testing.T) {
	if !toolQuota(false, maxToolExecutions-1, 0) {
		t.Fatal("document search must still have quota")
	}
	if toolQuota(false, maxToolExecutions, 0) {
		t.Fatal("document search must stop at its own quota")
	}
	if !toolQuota(false, maxToolExecutions-1, maxExpansions) {
		t.Fatal("weather must not be affected by the expansion quota")
	}
	if !toolQuota(true, maxToolExecutions, maxExpansions-1) {
		t.Fatal("expansion must not be affected by the execution quota")
	}
	if toolQuota(true, 0, maxExpansions) {
		t.Fatal("expansion must stop at its own quota")
	}
}

func TestToolPhaseDone(t *testing.T) {
	cases := []struct {
		name       string
		executions int
		expansions int
		round      int
		want       bool
	}{
		{"两个配额都耗尽", maxToolExecutions, maxExpansions, 0, true},
		{"只耗尽文档与天气", maxToolExecutions, 0, 0, false},
		{"只耗尽展开", 0, maxExpansions, 0, false},
		{"跳数用完", 0, 0, maxToolRounds - 1, true},
		{"都还有余量", 0, 0, 0, false},
	}
	for _, item := range cases {
		if got := toolPhaseDone(item.executions, item.expansions, item.round); got != item.want {
			t.Fatalf("%s: toolPhaseDone = %v, want %v", item.name, got, item.want)
		}
	}
}

func TestLimitMessageNamesTheQuota(t *testing.T) {
	if executor.LimitMessage(true) == executor.LimitMessage(false) {
		t.Fatal("the two quotas must explain themselves differently")
	}
}

func TestRemainingToolsAfterDocumentSearch(t *testing.T) {
	doc := documenttool.New(nil)
	doc.Exhausted = func() bool { return true }
	history := historytool.Expand("", func(context.Context, uint) (string, error) { return "", nil })
	reg, err := tool.NewRegistry(doc, weathertool.New("", nil, nil, nil), history)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		calls, expansions int
		want              []string
	}{
		{1, 0, []string{"get_weather", "expand_turn"}},
		{maxToolExecutions, 0, []string{"expand_turn"}},
		{1, maxExpansions, []string{"get_weather"}},
	} {
		var names []string
		for _, def := range remainingTools(reg, testEngine(tc.calls, tc.expansions)) {
			names = append(names, def.Name)
		}
		if !slices.Equal(names, tc.want) {
			t.Fatalf("tools %v want %v", names, tc.want)
		}
	}
}

func TestEquivalentDocumentScopes(t *testing.T) {
	entry := documenttool.NewSearch(nil, nil, 1, false, []uint{8, 7}).Entry("")
	key := func(raw string) tool.ArgumentsKey {
		c, res := entry.Prepare(raw)
		if res.Status != "" {
			t.Fatal(res)
		}
		return c.Key
	}
	all := key(`{"query":"ABC  地点"}`)
	if all != key(`{"query":"abc 地点","documentIds":[7,8,7]}`) || all == key(`{"query":"abc 地点","documentIds":[7]}`) || all == key(`{"query":"abc 地点","strategy":"relevance"}`) || all == key(`{"query":"abc 地点","documentIds":[7,9]}`) {
		t.Fatal("scope or strategy mismatch")
	}
}

type weatherModel struct {
	model.ToolCallingChatModel
	calls int
}

func (m *weatherModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.calls++
	refs := []string{"D1", "D2", "D3"}
	var calls []schema.ToolCall
	for _, ref := range refs {
		calls = append(calls, schema.ToolCall{ID: ref, Type: "function", Function: schema.FunctionCall{Name: "get_weather", Arguments: `{"city":"杭州","sourceRef":"` + ref + `"}`}})
	}
	return schema.AssistantMessage("", calls), nil
}
func TestCityReuseVerifiesEverySource(t *testing.T) {
	count, checks := 0, 0
	entry := weathertool.New("", func(context.Context, string) (string, error) { count++; return "晴", nil }, func(_, ref string) tool.Result {
		checks++
		if ref == "D3" {
			return tool.Result{Status: "invalid"}
		}
		return tool.Result{}
	}, func(string, string) {})
	reg, err := tool.NewRegistry(entry)
	if err != nil {
		t.Fatal(err)
	}
	m := &weatherModel{}
	result, err := Run(t.Context(), m, Request{Registry: reg}, Events{})
	if err != nil || count != 1 || checks != 6 || m.calls != 2 || len(result.Messages) != 9 {
		t.Fatalf("calls=%d checks=%d fetch=%d err=%v", m.calls, checks, count, err)
	}
	for i, expected := range []string{"D1", "D2", "invalid"} {
		if !strings.Contains(result.Messages[i+2].Content, expected) {
			t.Fatal(result.Messages[i+2])
		}
	}
}
func TestWeatherStop(t *testing.T) {
	for _, tc := range []struct {
		q, ref string
		done   bool
	}{
		{"请查一下苏州天气如何？", "", true}, {"从文档查活动地点，再查当地天气", "D1", true}, {"苏州和南京天气", "", false}, {"苏州天气和出行建议", "", false}, {"从资料查活动地点和时间，再查当地天气", "D1", false},
	} {
		if weathertool.WeatherOnly(tc.q)(tool.Call{Input: "苏州"}, tool.Result{Status: "ok", SourceRef: tc.ref}) != tc.done {
			t.Error(tc.q)
		}
	}
}

const maxToolExecutions = 3
const maxExpansions = 3

func testEngine(calls, history int) *executor.Executor {
	e := executor.New(config.AgentConfig{})
	e.Used, e.History = calls, history
	return e
}
func toolQuota(history bool, calls, expansions int) bool {
	return testEngine(calls, expansions).Allowed(history)
}
func toolPhaseDone(calls, expansions, round int) bool {
	return testEngine(calls, expansions).Done(round, maxToolRounds)
}
