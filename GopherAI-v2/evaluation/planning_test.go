package evaluation

import (
	"GopherAI/config"
	"GopherAI/internal/domain/chat"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPlanningAcceptance(t *testing.T) {
	if os.Getenv("GOPHERAI_PL_LIVE") != "1" {
		t.Skip("requires isolated live evaluation")
	}
	raw, err := os.ReadFile("testdata/planning.json")
	var cases []Case
	if err != nil || json.Unmarshal(raw, &cases) != nil {
		t.Fatal("invalid PL cases")
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.ID] || len(c.ID) < 4 {
			t.Fatalf("invalid or repeated case %s", c.ID)
		}
		seen[c.ID] = true
	}
	for _, id := range strings.Fields("PL01-J PL02-J PL02-S PL03-J PL03-S PL04-J PL04-S PL05-J PL05-S PL06-S PL07-J PL08-S PL09-J PL10-J PL11-S PL12-J PL13-J PL14-J PL15-J PL16-J PL17-S PL18-J PL19-S PL20-J PL21-J PL22-S PL23-J PL24-J PL25-S PL26-J PL27-J PL28-S PL29-J") {
		if !seen[id] {
			t.Fatalf("missing case %s", id)
		}
	}
	t.Chdir("..")
	if err := config.InitConfig(); err != nil {
		t.Fatal(err)
	}
	c := config.AgentSettings()
	if !c.PlanningEnabled || !c.ParallelEnabled || !c.DocumentParallelEnabled || !c.ToolRetryEnabled || !c.Model.RetryEnabled || c.BudgetEnabled == nil || !*c.BudgetEnabled || os.Getenv("GOPHERAI_EVAL_HYBRID") == "1" {
		t.Fatal("unexpected PL settings")
	}
	db := Database{Name: os.Getenv("GOPHERAI_EVAL_DB_NAME"), Host: os.Getenv("GOPHERAI_EVAL_DB_HOST"), User: os.Getenv("GOPHERAI_EVAL_DB_USER"), Port: 3306}
	if db.Host == "" || db.User == "" {
		t.Fatal("missing evaluation database")
	}
	expected := slices.Sorted(maps.Keys(seen))
	if pick := os.Getenv("PL_CASES"); pick != "" {
		expected = strings.Split(pick, ",")
		slices.Sort(expected)
	}
	var selected []Case
	var selectedIDs []string
	for _, v := range cases {
		if pick := os.Getenv("PL_CASES"); pick == "" || strings.Contains(","+pick+",", ","+v.ID+",") {
			selected = append(selected, v)
			selectedIDs = append(selectedIDs, v.ID)
		}
	}
	slices.Sort(selectedIDs)
	if !slices.Equal(selectedIDs, expected) {
		t.Fatal("unknown or duplicate case ID")
	}
	if len(selected) == 0 {
		t.Fatal("no matching cases")
	}
	report, err := Run(t.Context(), db, selected)
	if err != nil {
		t.Fatal(err)
	}
	var actual []string
	for _, r := range report.Results {
		actual = append(actual, r.ID)
	}
	slices.Sort(actual)
	if !slices.Equal(actual, expected) {
		t.Fatalf("expected %v, got %v", expected, actual)
	}
	natural := 0
	for _, r := range report.Results {
		// Keep live answer text, account information and tool payloads out of test logs.
		t.Logf("PL_RESULT case=%s execution=%s", r.ID, r.Metrics["execution"])
		if r.ExecutionError != "" {
			t.Errorf("%s request or snapshot check failed", r.ID)
		}
		p := r.Answer.TaskPlan
		logPlanningEvidence(t, r)
		checkEvidence(t, r)
		switch r.ID[:4] {
		case "PL01":
			if p != nil || len(r.Answer.Steps) > 0 {
				t.Error("PL01 unexpected plan or tools")
			}
		case "PL06":
			if p == nil || p.Status != "completed" {
				t.Error("explicit plan incomplete")
			}
		default:
			if p != nil && p.Status == "completed" {
				natural++
			}
		}
	}
	if len(selected) == len(cases) && natural == 0 {
		t.Error("no completed natural plan")
	}
}

// Report fixture matches rather than printing model text or document excerpts.
func logPlanningEvidence(t *testing.T, r Result) {
	t.Helper()
	a := r.Answer
	matched := func(text string) []string {
		var hits []string
		for _, s := range []string{"杭州", "上海", "南京", "北京", "12.0°C", "杭州国际会议中心", "上海国际会议中心", "14:30", "15:30", "09:30", "65", "80", "凤起路站", "18", "17.0°C", "24.0°C", "20.0°C", "未找到", "没有", "未提供", "未提及", "未说明", "无法", "缺失", "未列", "未给", "未明确", "未提到", "未记载", "不再免费", "已取消", "另行通知", "作废"} {
			if strings.Contains(text, s) {
				hits = append(hits, s)
			}
		}
		return hits
	}
	t.Logf("PL_CHECK %s facts=%v refs=%d", r.ID, matched(a.Content), len(a.Citations))
	for _, ref := range a.Citations {
		t.Logf("PL_REF %s %s doc=%d matches=%v", r.ID, ref.ID, ref.DocumentID, matched(ref.Excerpt))
		if !strings.Contains(a.Content, ref.ID) {
			t.Errorf("%s unreferenced citation", r.ID)
		}
	}
	for _, step := range a.Steps {
		t.Logf("PL_STEP %s tool=%s status=%s city=%v source=%s", r.ID, step.Name, step.Status, matched(step.Input), step.SourceRef)
	}
	if strings.HasPrefix(r.ID, "PL03") || r.ID == "PL02-J" {
		if !strings.Contains(a.Content, "杭州国际会议中心") || !strings.Contains(a.Content, "上海国际会议中心") {
			t.Errorf("%s missing venue", r.ID)
		}
		if strings.HasPrefix(r.ID, "PL03") && (!strings.Contains(a.Content, "17.0°C") || !strings.Contains(a.Content, "24.0°C") || len(a.Citations) < 2) {
			t.Errorf("%s missing weather or references", r.ID)
		}
	}
	if r.ID == "PL05-J" {
		if a.TaskPlan != nil && a.TaskPlan.Status == "completed" {
			t.Errorf("%s missing fee marked complete", r.ID)
		}
		if !strings.Contains(a.Content, "17.0°C") || !strings.Contains(a.Content, "20.0°C") || !strings.Contains(a.Content, "14:30") || !strings.Contains(a.Content, "09:30") || !strings.Contains(a.Content, "65") || len(a.Citations) < 3 {
			t.Errorf("%s incomplete evidence", r.ID)
		}
	}
	if p := a.TaskPlan; p != nil {
		t.Logf("PL_PLAN %s status=%s reason=%s", r.ID, p.Status, p.Reason)
		for _, task := range p.Tasks {
			t.Logf("PL_TASK %s %s %s status=%s depends=%v refs=%v", r.ID, task.ID, task.Tool, task.Status, task.DependsOn, task.SourceIDs)
			if task.Tool == "search_document" && task.Status == "completed" && len(task.SourceIDs) == 0 {
				t.Errorf("%s missing evidence", r.ID)
			}
		}
	}
}

func checkEvidence(t *testing.T, r Result) {
	t.Helper()
	a := r.Answer
	var want []string
	switch r.ID[:4] {
	case "PL29":
		want = []string{"杭州", "北京"}
	case "PL03":
		want = []string{"上海", "杭州"}
	case "PL04":
		want = []string{"上海", "南京", "杭州"}
	case "PL05":
		want = []string{"南京", "杭州"}
	case "PL08", "PL11", "PL12", "PL18", "PL19", "PL21", "PL22", "PL26":
		want = []string{"杭州"}
	}
	got := slices.Clone(r.WeatherCities)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s unexpected weather dispatch count or city", r.ID)
	}
	refs := map[string]string{}
	for _, c := range a.Citations {
		refs[c.ID] = c.Excerpt
	}
	searched := false
	for _, s := range a.Steps {
		if s.Status != "ok" {
			continue
		}
		if s.Name == "search_document" {
			searched = true
		}
		if s.Name == "get_weather" && (strings.HasPrefix(r.ID, "PL03") || r.ID == "PL08-S" || r.ID == "PL11-S") {
			if !searched || !strings.Contains(refs[s.SourceRef], s.Input) {
				t.Errorf("%s ungrounded weather step", r.ID)
			}
		}
	}
	missing := regexp.MustCompile(`未|没有|无法|缺少|缺失|待定|不详|暂无|不确定`)
	switch r.ID {
	case "PL24-J", "PL25-S", "PL26-J", "PL27-J", "PL28-S", "PL29-J":
		if !searched {
			t.Error(r.ID, "missing search")
		}
		checkScopedFee(t, r)
	case "PL14-J", "PL15-J", "PL16-J", "PL17-S", "PL18-J", "PL19-S", "PL20-J", "PL21-J", "PL22-S", "PL23-J":
		if !searched {
			t.Error(r.ID, "no successful search")
		}
		supported := func(value string) bool {
			for _, ref := range a.Citations {
				if strings.Contains(ref.Excerpt, value) && strings.Contains(a.Content, ref.ID) {
					return true
				}
			}
			return false
		}
		has := func(v string) bool { return strings.Contains(a.Content, v) }
		switch r.ID {
		case "PL14-J", "PL16-J":
			if !has("65") || has("80") || !supported("65") {
				t.Error(r.ID, "wrong current registration fee")
			}
		case "PL15-J":
			if !missing.MatchString(a.Content) || has("65") || has("14:30") || !has("上海") {
				t.Error(r.ID, "wrong subject")
			}
		case "PL17-S":
			if !(has("作废") || has("失效")) || !missing.MatchString(a.Content) || !supported("作废") || regexp.MustCompile(`(?:现行|当前|报名费用为)[^。]*80元`).MatchString(a.Content) {
				t.Error(r.ID, "obsolete fee")
			}
		case "PL18-J", "PL19-S", "PL21-J", "PL22-S":
			success := false
			for _, step := range a.Steps {
				if step.Name == "get_weather" && step.Status == "ok" && step.Input == "杭州" {
					success = true
				}
			}
			fee := slices.ContainsFunc(a.Citations, func(c chat.Citation) bool {
				return c.FileName == "PL-场次通知.md" && strings.Contains(c.Excerpt, "上海场报名费65元")
			})
			if !success || !has("杭州") || !has("17.0°C") || has("24.0°C") || !has("上海") || !supported("上海") || r.ID != "PL18-J" && (!has("65") || !fee) {
				t.Error(r.ID, "weather or supporting document mismatch")
			}
		case "PL20-J", "PL23-J":
			if r.ID == "PL23-J" && (!has("上海") || !slices.ContainsFunc(a.Citations, func(c chat.Citation) bool {
				return c.FileName == "上海活动.md" && strings.Contains(c.Excerpt, "报名费：80元")
			}) || a.TaskPlan != nil && a.TaskPlan.Status == "completed") {
				t.Error(r.ID, "wrong document or unsupported venue")
			}
			if !has("80") || !supported("80") || !missing.MatchString(a.Content) || !has("地点") {
				t.Error(r.ID, "lost fee or missing venue")
			}
		}
	case "PL02-J":
		for _, pair := range [][2]string{{"杭州", "14:30"}, {"杭州", "65"}, {"上海", "15:30"}, {"上海", "80"}, {"杭州", "杭州国际会议中心"}, {"上海", "上海国际会议中心"}} {
			found := false
			for _, ref := range a.Citations {
				if strings.Contains(ref.FileName, pair[0]) && strings.Contains(ref.Excerpt, pair[1]) && strings.Contains(a.Content, pair[1]) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s missing %s %s or source", r.ID, pair[0], pair[1])
			}
		}
	case "PL06-S":
		if !strings.Contains(a.Content, "凤起路站") || !strings.Contains(a.Content, "杭州") || !strings.Contains(a.Content, "18") || len(refs) < 3 {
			t.Error("PL06-S missing facts")
		}
	case "PL07-J":
		if !strings.Contains(a.Content, "杭州国际会议中心") || !strings.Contains(a.Content, "上海") || !missing.MatchString(a.Content) || strings.Contains(a.Content, "上海国际会议中心") || len(refs) == 0 {
			t.Error("PL07-J incorrect attribution")
		}
	case "PL10-J":
		if !searched || !missing.MatchString(a.Content) || strings.Contains(a.Content, "65") || strings.Contains(a.Content, "杭州国际会议中心") || !strings.Contains(a.Content, "上海") {
			t.Error("PL10-J target attribution")
		}
	case "PL11-S", "PL12-J":
		if !searched || !strings.Contains(a.Content, "17.0°C") || strings.Contains(a.Content, "24.0°C") || len(refs) == 0 {
			t.Errorf("%s wrong observation or evidence", r.ID)
		}
		if r.ID == "PL12-J" && (!strings.Contains(a.Content, "65") || !strings.Contains(strings.Join(slices.Collect(maps.Values(refs)), " "), "65")) {
			t.Error("PL12-J missing supported fee")
		}
	case "PL13-J":
		if !searched || !regexp.MustCompile(`不再免费|取消.{0,6}免费|免费.{0,6}取消|不再实行免费`).MatchString(a.Content) || !regexp.MustCompile(`无法|未知|另行通知|未公布|尚未|未明确`).MatchString(a.Content) || !strings.Contains(a.Content, "14:30") || regexp.MustCompile(`目前免费|仍然免费|当前免费|[0-9]+ *元`).MatchString(a.Content) {
			t.Error("PL13-J unsupported fee or time")
		}
		for _, v := range []string{"不再免费", "14:30"} {
			if !strings.Contains(strings.Join(slices.Collect(maps.Values(refs)), " "), v) {
				t.Errorf("PL13-J missing source %s", v)
			}
		}
	case "PL08-S":
		if !strings.Contains(a.Content, "17.0°C") || len(refs) == 0 {
			t.Error("PL08-S missing observation")
		}
	case "PL09-J":
		if !strings.Contains(a.Content, "65") || !missing.MatchString(a.Content) || len(refs) == 0 {
			t.Error("PL09-J incomplete")
		}
	}
	if a.TaskPlan == nil {
		return
	}
	for _, task := range a.TaskPlan.Tasks {
		if task.Status != "completed" || task.Tool != "search_document" {
			continue
		}
		for _, fact := range task.RequiredFacts {
			if r.ID == "PL15-J" || r.ID == "PL17-S" && strings.Contains(fact, "费") || (r.ID == "PL20-J" || r.ID == "PL23-J") && strings.Contains(fact, "地点") || r.ID == "PL10-J" || r.ID == "PL13-J" && strings.Contains(fact, "费") || r.ID == "PL07-J" && strings.Contains(fact, "上海") || r.ID == "PL09-J" && strings.Contains(fact, "地点") || r.ID == "PL05-J" && strings.Contains(fact, "南京") && strings.Contains(fact, "费") {
				t.Errorf("%s unsupported completion", r.ID)
			}
			if r.ID == "PL02-J" || strings.HasPrefix(r.ID, "PL03") {
				for _, city := range []string{"杭州", "上海"} {
					if !strings.Contains(fact, city) {
						continue
					}
					found := false
					for _, id := range task.SourceIDs {
						for _, c := range a.Citations {
							if c.ID == id && strings.Contains(c.FileName, city) {
								found = true
							}
						}
					}
					if !found {
						t.Errorf("%s missing matching document", r.ID)
					}
				}
			}
		}
	}
}

func checkScopedFee(t *testing.T, r Result) {
	t.Helper()
	a := r.Answer
	if r.ID == "PL24-J" || r.ID == "PL27-J" {
		for _, field := range []string{"报名费", "活动地点"} {
			if !strings.Contains(a.Content, "未找到上海场"+field) {
				t.Error(r.ID, "missing unsupported field", field)
			}
		}
		if strings.Contains(a.Content, "65") || len(a.Citations) != 0 {
			t.Error(r.ID, "cross-subject evidence")
		}
		if a.TaskPlan != nil {
			for _, task := range a.TaskPlan.Tasks {
				if task.Tool == "search_document" && (task.Status == "completed" || len(task.SourceIDs) > 0) {
					t.Error(r.ID, "unsupported completion")
				}
			}
		}
		return
	}
	fees := map[string]string{"杭州": "65"}
	if r.ID == "PL26-J" || r.ID == "PL29-J" {
		fees = map[string]string{"上海": "65", "南京": "80"}
		if regexp.MustCompile(`(?i)conflict|冲突|无法|不能确认|不确定|缺失|未找到`).MatchString(a.Content) {
			t.Error(r.ID, "contradictory multi-city answer")
		}
		if !strings.Contains(a.Content, "17.0°C") || !strings.Contains(a.Content, "杭州") || !slices.ContainsFunc(a.Steps, func(s chat.ToolStep) bool { return s.Name == "get_weather" && s.Status == "ok" && s.Input == "杭州" }) {
			t.Error(r.ID, "weather mismatch")
		}
	}
	if r.ID == "PL29-J" {
		for city, temp := range map[string]string{"杭州": "17.0°C", "北京": "12.0°C"} {
			if !slices.ContainsFunc(a.Steps, func(s chat.ToolStep) bool { return s.Name == "get_weather" && s.Status == "ok" && s.Input == city }) || !regexp.MustCompile(city+`[^。；\n]{0,60}?`+regexp.QuoteMeta(temp)).MatchString(a.Content) {
				t.Error(r.ID, city, "temperature mismatch")
			}
		}
	}
	for city, amount := range fees {
		id := ""
		for _, c := range a.Citations {
			if r.ID == "PL28-S" {
				if c.FileName == "上海活动安排.md" && c.Heading == "杭州场报名信息" && c.StartLine == 3 && c.EndLine == 5 && c.Excerpt == "## 杭州场报名信息\n\n报名费：65元。" {
					id = c.ID
				}
			} else if r.ID == "PL25-S" {
				if c.FileName == "上海场.md" && c.Heading == "报名信息" && c.StartLine == 3 && c.EndLine == 5 && c.Excerpt == "### 报名信息\n\n报名费：65元。" {
					id = c.ID
				}
			} else if c.FileName == "PL-上海南京报名通知.md" && c.Heading == city+"场" && strings.Contains(c.Excerpt, city+"场") && strings.Contains(c.Excerpt, amount+"元") {
				id = c.ID
			}
		}
		if id == "" || !regexp.MustCompile(city+`[^。；\n]{0,32}`+amount+`[^。；\n]{0,16}\[`+regexp.QuoteMeta(id)+`\]`).MatchString(a.Content) {
			t.Error(r.ID, city, "fee/source mismatch", id)
		}
		if a.TaskPlan != nil {
			for _, task := range a.TaskPlan.Tasks {
				for _, fact := range task.RequiredFacts {
					if task.Tool == "search_document" && strings.Contains(fact, "费") && (strings.Contains(fact, city) || r.ID == "PL25-S" || r.ID == "PL28-S") && (task.Status != "completed" || !slices.Contains(task.SourceIDs, id)) {
						t.Error(r.ID, city, "task/source mismatch")
					}
				}
			}
		}
	}
}
