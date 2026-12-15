package evaluation

import (
	"encoding/json"
	"fmt"
	"os"
)

type Review struct {
	Accuracy     int    `json:"accuracy"`
	Relevance    int    `json:"relevance"`
	Completeness int    `json:"completeness"`
	Evidence     *int   `json:"evidence"`
	Expression   int    `json:"expression"`
	Comment      string `json:"comment"`
	Supported    *int   `json:"supportedCitations,omitempty"`
}

type ReviewSummary struct {
	Count     int     `json:"count"`
	Mean      float64 `json:"mean"`
	Citations Score   `json:"citations"`
}

// ScoreReviews 只读取已有报告，不重新请求模型。缺少评分的题目仍留在待复核清单。
func ScoreReviews(path string) (Report, error) {
	var report Report
	raw, err := os.ReadFile(path)
	if err != nil {
		return report, err
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return Report{}, err
	}
	if report.Performance != nil || len(report.Results) == 0 {
		return Report{}, fmt.Errorf("需要 AI 质量报告")
	}
	report.ReviewCount = 0
	summary := &ReviewSummary{}
	seen := map[string]bool{}
	for i := range report.Results {
		item := &report.Results[i]
		if item.ID == "" || seen[item.ID] || item.Suite == "" {
			return Report{}, fmt.Errorf("无效或重复题号 %q", item.ID)
		}
		seen[item.ID] = true
		item.Weighted = nil
		if item.ExecutionError != "" {
			continue
		}
		v := item.Manual
		if v == nil {
			report.ReviewCount++
			continue
		}
		values := []int{v.Accuracy, v.Relevance, v.Completeness, v.Expression}
		weights := []int{35, 20, 20, 10}
		citations := len(item.Answer.Citations)
		if v.Evidence != nil {
			values = append(values, *v.Evidence)
			weights = append(weights, 15)
		} else if citations > 0 || len(item.Sources) > 0 {
			return Report{}, fmt.Errorf("%s 缺少依据评分", item.ID)
		}
		if citations > 0 {
			if v.Supported == nil || *v.Supported < 0 || *v.Supported > citations {
				return Report{}, fmt.Errorf("%s 请核对支持结论的引用条数", item.ID)
			}
			summary.Citations.Total += citations
			summary.Citations.Passed += *v.Supported
		}
		sum, total := 0, 0
		for j, n := range values {
			if n < 1 || n > 5 {
				return Report{}, fmt.Errorf("%s 每项分数须在 1 到 5 之间", item.ID)
			}
			sum += weights[j] * n
			total += weights[j]
		}
		score := float64(sum) / float64(total)
		item.Weighted = &score
		summary.Mean += score
		summary.Count++
	}
	if summary.Count > 0 {
		summary.Mean /= float64(summary.Count)
	}
	report.Manual = summary
	return report, nil
}
