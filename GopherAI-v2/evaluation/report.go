package evaluation

import (
	chatapp "GopherAI/internal/application/chat"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Result struct {
	TimedOut  bool     `json:"timedOut,omitempty"`
	Manual    *Review  `json:"manualReview,omitempty"`
	Weighted  *float64 `json:"weightedScore,omitempty"`
	Phase     string   `json:"phase,omitempty"`
	Iteration int      `json:"iteration,omitempty"`
	Case
	Answer          chatapp.AutoResult `json:"answer"`
	WeatherCities   []string           `json:"weatherCities,omitempty"`
	Metrics         map[string]any     `json:"metrics,omitempty"`
	Failures        []string           `json:"failures,omitempty"`
	ExecutionError  string             `json:"executionError,omitempty"`
	ReviewChecklist []string           `json:"reviewChecklist,omitempty"`
}

type Report struct {
	Agent       *AgentBaseline `json:"agent,omitempty"`
	Manual      *ReviewSummary `json:"manualSummary,omitempty"`
	Performance *Performance   `json:"performance,omitempty"`
	Original    Score          `json:"original"`
	Extended    Score          `json:"extended"`
	GeneratedAt time.Time      `json:"generatedAt"`
	Results     []Result       `json:"results"`
	Passed      int            `json:"passed"`
	Failed      int            `json:"failed"`
	Errors      int            `json:"errors"`
	ReviewCount int            `json:"reviewCount"`
	Facts       Score          `json:"facts"`
	Sources     Score          `json:"sources"`
	Tools       Score          `json:"tools"`
}

type Score struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

// 句号后紧跟的编号仍标注前句，不跨行或跨越其他正文。
var trailingMarkers = regexp.MustCompile(`。([ \t]*(?:\[D[1-9][0-9]*\][ \t]*)+)`)

func evidenceClauses(text string) []string {
	text = trailingMarkers.ReplaceAllString(text, "${1}。")
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("，。；！？;\n", r) })
}

var markers = regexp.MustCompile(`(?:\[|【)(D[1-9][0-9]*)(?:\]|】)`)

func (r *Report) add(result Result) {
	defer func() {
		r.Results = append(r.Results, result)
		passed := result.ExecutionError == "" && len(result.Failures) == 0
		switch result.Suite {
		case "extended":
			r.Extended.check(passed)
		case "agent", "performance":
			return
		default:
			r.Original.check(passed)
		}
	}()
	if result.ExecutionError != "" {
		r.Errors++
		return
	}
	text := normalize(result.Answer.Content)
	for _, word := range result.Forbidden {
		if strings.Contains(text, normalize(word)) {
			result.Failures = append(result.Failures, "出现不应使用的内容 "+word)
		}
	}
	if result.Sentences > 0 && len(strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("。！？!?", r) })) != result.Sentences {
		result.Failures = append(result.Failures, "句数不符合要求")
	}
	for _, alternatives := range result.Facts {
		passed := slices.ContainsFunc(alternatives, func(word string) bool { return strings.Contains(text, normalize(word)) })
		r.Facts.check(passed)
		if !passed {
			result.Failures = append(result.Failures, fmt.Sprintf("缺少事实 %s", strings.Join(alternatives, " 或 ")))
		}
	}

	result.Failures = append(result.Failures, conceptFailures(result.ID, text)...)
	toolsOK := false
	if result.Agent != nil {
		toolsOK = agentTools(result)
	} else {
		checkWeatherValues(&result)
		nextTool := 0
		toolsOK = true
		for _, step := range result.Answer.Steps {
			validStatus := step.Status == "ok" || step.Status == "completed"
			if result.Setup == "weather-error" && step.Name == "get_weather" {
				validStatus = step.Status == "failed"
			}
			if !slices.Contains(result.Tools, step.Name) || !validStatus {
				toolsOK = false
			}
			if nextTool < len(result.Tools) && result.Tools[nextTool] == step.Name {
				nextTool++
			}
		}
		toolsOK = toolsOK && nextTool == len(result.Tools) &&
			(result.City == "" && len(result.WeatherCities) == 0 || slices.Equal(result.WeatherCities, []string{result.City}))
	}
	r.Tools.check(toolsOK)
	if !toolsOK {
		result.Failures = append(result.Failures, "工具、执行结果、顺序或天气城市不符合要求")
	}
	if result.Agent == nil {
		for index, step := range result.Answer.Steps {
			for _, prior := range result.Answer.Steps[:index] {
				if prior.Name == step.Name && prior.Input == step.Input {
					result.Failures = append(result.Failures, "记录到重复工具步骤 "+step.Name)
					break
				}
			}
		}
	}
	validIDs := make(map[string]bool)
	validFiles := make(map[string]bool)
	for _, citation := range result.Answer.Citations {
		file, err := dataset.ReadFile("fixtures/" + citation.FileName)
		lines := strings.Split(string(file), "\n")
		valid := citation.ID != "" && !validIDs[citation.ID] && citation.DocumentID > 0 && err == nil && slices.Contains(result.Documents, citation.FileName) &&
			citation.StartLine > 0 && citation.EndLine >= citation.StartLine && citation.EndLine <= len(lines) && normalize(citation.Excerpt) != ""
		if valid {
			text := normalize(strings.Join(lines[citation.StartLine-1:citation.EndLine], "\n"))
			valid = strings.Contains(text, normalize(citation.Excerpt))
		}
		if !valid {
			result.Failures = append(result.Failures, "引用编号、范围或原文有误 "+citation.FileName+" "+citation.ID)
			continue
		}
		validIDs[citation.ID] = true
		validFiles[citation.FileName] = true
	}
	for _, file := range result.Sources {
		r.Sources.check(validFiles[file])
		if !validFiles[file] {
			result.Failures = append(result.Failures, "缺少有效来源 "+file)
		}
	}
	for _, match := range markers.FindAllStringSubmatch(result.Answer.Content, -1) {
		if !validIDs[match[1]] {
			result.Failures = append(result.Failures, "正文使用无效编号 "+match[1])
		}
	}

	// 专项题要求事实、引用标记和对应原文在同一个短句中配对。
	var clauses []string
	if len(result.Evidence) > 0 {
		clauses = evidenceClauses(result.Answer.Content)
	}
	for fact, file := range result.Evidence {
		supported := false
		for _, clause := range clauses {
			if !strings.Contains(normalize(clause), normalize(fact)) {
				continue
			}
			for _, ref := range result.Answer.Citations {
				if validIDs[ref.ID] && ref.FileName == file && strings.Contains(clause, "["+ref.ID+"]") && strings.Contains(normalize(ref.Excerpt), normalize(fact)) {
					supported = true
				}
			}
		}
		if !supported {
			result.Failures = append(result.Failures, "事实缺少就近原文支持 "+fact+" "+file)
		}
	}
	result.ReviewChecklist = []string{"确认回答表达的事实正确，并实际解决了问题"}
	if len(result.Answer.Citations) > 0 {
		result.ReviewChecklist = append(result.ReviewChecklist, "逐项确认引用原文支持对应结论")
	}
	if result.Review != "" {
		result.ReviewChecklist = append(result.ReviewChecklist, result.Review)
	}
	if result.Suite != "performance" {
		r.ReviewCount++
	}
	if len(result.Failures) == 0 {
		r.Passed++
	} else {
		r.Failed++
	}
}

func (s *Score) check(ok bool) {
	s.Total++
	if ok {
		s.Passed++
	}
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}
