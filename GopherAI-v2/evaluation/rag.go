package evaluation

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/data/rag"
	"GopherAI/model"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const ragK = 5
const relevantGrade = 2

type ragLabel struct {
	FileName    string `json:"fileName"`
	SectionKey  string `json:"sectionKey"`
	Relevance   int    `json:"relevance"`
	EvidenceKey string `json:"evidenceKey,omitempty"`
}

type ragCase struct {
	Split            string       `json:"split,omitempty"`
	Category         string       `json:"category,omitempty"`
	ID               string       `json:"id"`
	Query            string       `json:"query"`
	Strategy         rag.Strategy `json:"strategy"`
	Documents        []string     `json:"documents"`
	RelevantSections []ragLabel   `json:"relevantSections"`
}

type RAGScores struct {
	Recall            float64 `json:"recallAt5"`
	Precision         float64 `json:"precisionAt5"`
	ReturnedPrecision float64 `json:"returnedPrecision"`
	MRR               float64 `json:"mrr"`
	NDCG              float64 `json:"ndcgAt5"`
}

type RAGReport struct {
	Recall           *recallSummary `json:"candidateRecall,omitempty"`
	Retriever        string         `json:"retriever,omitempty"`
	CompleteEvidence Score          `json:"completeEvidence"`
	Dataset          string         `json:"dataset"`
	K                int            `json:"k"`
	Metrics          RAGScores      `json:"metrics"`
	Answerable       int            `json:"answerable"`
	FalseRecall      float64        `json:"noAnswerFalseRecallRate"`
	NoAnswer         Score          `json:"noAnswer"`
	MeanSearchMs     float64        `json:"meanSearchMs"`
	Cases            []ragResult    `json:"cases"`
	Comparison       *ragComparison `json:"comparison,omitempty"`
}

type ragComparison struct {
	NoAnswerChanges map[string]bool      `json:"noAnswerChanges,omitempty"`
	Metrics         RAGScores            `json:"metricDelta"`
	NoAnswer        int                  `json:"noAnswerPassedDelta"`
	Cases           map[string]RAGScores `json:"caseDeltas,omitempty"`
}

type ragResult struct {
	Timing *metrics.Retrieval `json:"timing,omitempty"`
	Routes *routeStats        `json:"routes,omitempty"`
	ragCase
	Metrics        *RAGScores `json:"metrics,omitempty"`
	CorrectNoMatch *bool      `json:"correctNoMatch,omitempty"`
	SearchMs       float64    `json:"searchMs"`
	Results        []ragHit   `json:"results"`
	Findings       []string   `json:"findings,omitempty"`
}

type ragHit struct {
	FileName   string `json:"fileName"`
	SectionKey string `json:"sectionKey"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	Relevance  int    `json:"relevance"`
}

type sectionIdentity struct{ file, heading string }

func RunRAG() (RAGReport, error)         { return runRAG(true, "", nil) }
func RunOriginalRAG() (RAGReport, error) { return runRAG(false, "", nil) }
func RunHybridBaseline(split string) (RAGReport, error) {
	switch split {
	case "all", "dev", "test":
		return runRAG(true, split, nil)
	}
	return RAGReport{}, fmt.Errorf("无效分组 %q", split)
}

func runRAG(extended bool, split string, exp *experiment) (RAGReport, error) {
	casesJSON, err := dataset.ReadFile("rag_cases.json")
	if err != nil {
		return RAGReport{}, err
	}
	var cases []ragCase
	if err := json.Unmarshal(casesJSON, &cases); err != nil {
		return RAGReport{}, err
	}
	if len(cases) == 0 {
		return RAGReport{}, fmt.Errorf("RAG 测试集为空")
	}
	hash := sha256.New()
	hash.Write(bytes.ReplaceAll(casesJSON, []byte("\r\n"), []byte("\n")))
	if extended {
		data, err := dataset.ReadFile("rag_extended.json")
		if err != nil {
			return RAGReport{}, err
		}
		var extra []ragCase
		if err := json.Unmarshal(data, &extra); err != nil {
			return RAGReport{}, err
		}
		cases = append(cases, extra...)
		hash.Write(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	}
	snapshots := make(map[string]rag.Snapshot)
	// 固定原始六份资料及其顺序，避免其他评测新增文件改变文档编号和基线指纹。
	paths := []string{
		"fixtures/交通指南.md", "fixtures/技术验收资料.md", "fixtures/报名说明.md",
		"fixtures/检索资料副本.md", "fixtures/活动变更通知.md", "fixtures/活动安排.md",
	}
	if extended {
		paths = append(paths, "fixtures/杭州活动安排.md", "fixtures/杭州交通指南.md",
			"fixtures/杭州活动变更通知.md", "fixtures/其他城市活动.md", "fixtures/会务手册.md")
	}
	if split != "" {
		if split != "all" {
			cases = nil
			paths = nil
			hash.Reset()
		} else {
			for i := range cases {
				cases[i].Split = "regression"
			}
		}
		hash.Write([]byte("hybrid-v1:" + split))
		for _, group := range []string{"dev", "test"} {
			if split != "all" && split != group {
				continue
			}
			data, err := dataset.ReadFile("rag_" + group + ".json")
			if err != nil {
				return RAGReport{}, err
			}
			var extra []ragCase
			if err = json.Unmarshal(data, &extra); err != nil {
				return RAGReport{}, err
			}
			if len(extra) != 30 {
				return RAGReport{}, fmt.Errorf("%s 应包含 30 题", group)
			}
			hash.Write(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
			for _, item := range extra {
				if item.Split != group || (item.Category == "absent") != (len(item.RelevantSections) == 0) {
					return RAGReport{}, fmt.Errorf("%s 分组或标注不符", item.ID)
				}
				for _, file := range item.Documents {
					path := "fixtures/" + file
					if !slices.Contains(paths, path) {
						paths = append(paths, path)
					}
				}
			}
			cases = append(cases, extra...)
		}
	}
	for i, path := range paths {
		content, err := dataset.ReadFile(path)
		if err != nil {
			return RAGReport{}, err
		}
		hash.Write([]byte(path))
		hash.Write(bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n")))
		name := strings.TrimPrefix(path, "fixtures/")
		snapshots[name] = rag.Snapshot{Document: model.Document{ID: uint(i + 1), FileName: name}, Sections: rag.Split(string(content), true)}
	}
	if exp != nil {
		if err := exp.prepare(snapshots); err != nil {
			return RAGReport{}, err
		}
	}
	report := RAGReport{Dataset: hex.EncodeToString(hash.Sum(nil)), K: ragK}
	ids := make(map[string]bool)
	for _, test := range cases {
		if ids[test.ID] || test.ID == "" || strings.TrimSpace(test.Query) == "" || len(test.Documents) == 0 ||
			(test.Strategy != rag.Relevance && test.Strategy != rag.Coverage) {
			return RAGReport{}, fmt.Errorf("RAG 用例 %q 的编号、关键词、资料范围或策略无效", test.ID)
		}
		ids[test.ID] = true
		result, err := runRAGCase(test, snapshots, exp)
		if err != nil {
			return RAGReport{}, fmt.Errorf("%s: %w", test.ID, err)
		}
		report.Cases = append(report.Cases, result)
		report.MeanSearchMs += result.SearchMs
		if result.Metrics != nil {
			report.Answerable++
			m := result.Metrics
			evidence := map[string]bool{}
			for _, label := range test.RelevantSections {
				if label.Relevance >= relevantGrade {
					k := label.EvidenceKey
					if k == "" {
						k = label.FileName + "\x00" + label.SectionKey
					}
					evidence[k] = true
				}
			}
			if h := result.Routes; h != nil {
				if report.Recall == nil {
					report.Recall = &recallSummary{}
				}
				n := float64(len(evidence))
				report.Recall.Lexical += float64(h.Keyword) / n
				report.Recall.Vector += float64(h.Vector) / n
				report.Recall.Ranked += float64(h.Fused) / n
				report.Recall.Unique += h.Unique
			}
			if len(evidence) > 1 {
				report.CompleteEvidence.check(m.Recall == 1)
			}
			report.Metrics.Recall += m.Recall
			report.Metrics.Precision += m.Precision
			report.Metrics.ReturnedPrecision += m.ReturnedPrecision
			report.Metrics.MRR += m.MRR
			report.Metrics.NDCG += m.NDCG
		} else {
			report.NoAnswer.check(*result.CorrectNoMatch)
		}
	}
	if report.NoAnswer.Total > 0 {
		report.FalseRecall = float64(report.NoAnswer.Total-report.NoAnswer.Passed) / float64(report.NoAnswer.Total)
	}
	report.MeanSearchMs /= float64(len(cases))
	if report.Answerable > 0 {
		n := float64(report.Answerable)
		if r := report.Recall; r != nil {
			r.Lexical /= n
			r.Vector /= n
			r.Ranked /= n
		}
		m := &report.Metrics
		m.Recall /= n
		m.Precision /= n
		m.ReturnedPrecision /= n
		m.MRR /= n
		m.NDCG /= n
	}
	return report, nil
}

func runRAGCase(test ragCase, snapshots map[string]rag.Snapshot, exp *experiment) (ragResult, error) {
	var scope []rag.Snapshot
	sections := make(map[sectionIdentity]int)
	for _, name := range test.Documents {
		snapshot, found := snapshots[name]
		if !found {
			return ragResult{}, fmt.Errorf("资料 %q 不存在", name)
		}
		scope = append(scope, snapshot)
		for _, section := range snapshot.Sections {
			sections[sectionIdentity{name, section.Heading}]++
		}
	}
	labels := make(map[sectionIdentity]ragLabel)
	ideal := make(map[string]int)
	for _, label := range test.RelevantSections {
		key := sectionIdentity{label.FileName, label.SectionKey}
		if sections[key] != 1 || label.Relevance < 0 || label.Relevance > 3 {
			return ragResult{}, fmt.Errorf("标注须指向范围内唯一段落，且评分在 0 到 3 内：%s / %s", key.file, key.heading)
		}
		if _, exists := labels[key]; exists {
			return ragResult{}, fmt.Errorf("重复标注：%s / %s", key.file, key.heading)
		}
		if label.EvidenceKey == "" {
			label.EvidenceKey = key.file + "\x00" + key.heading
		}
		labels[key] = label
		ideal[label.EvidenceKey] = max(ideal[label.EvidenceKey], label.Relevance)
	}

	start := time.Now()
	var hits []rag.Match
	var recall rag.Recall
	if exp == nil {
		hits = rag.Search(scope, test.Query, test.Strategy)
	} else {
		var err error
		recall, err = exp.retriever.Retrieve(context.Background(), 1, scope, test.Query, test.Strategy)
		if err != nil {
			return ragResult{}, err
		}
		hits = recall.Matches
	}
	elapsed := time.Since(start)
	result := ragResult{ragCase: test, SearchMs: float64(elapsed) / float64(time.Millisecond), Results: []ragHit{}}
	if exp != nil {
		result.Timing = &recall.Timing
		result.Routes = measureRecall(recall, scope, labels, !exp.retriever.VectorOnly)
		if test.Split == "dev" {
			result.Routes.calibrate(recall, scope, labels)
		}
	}
	retrieval := make([]ragLabel, 0, ragK)
	for _, hit := range hits[:min(ragK, len(hits))] {
		label := labels[sectionIdentity{hit.FileName, hit.Heading}]
		retrieval = append(retrieval, label)
		result.Results = append(result.Results, ragHit{hit.FileName, hit.Heading, hit.StartLine, hit.EndLine, label.Relevance})
	}
	return gradeRAG(result, retrieval, ideal), nil
}

func gradeRAG(result ragResult, retrieval []ragLabel, ideal map[string]int) ragResult {
	var idealGrades []int
	totalRelevant := 0
	for _, grade := range ideal {
		idealGrades = append(idealGrades, grade)
		if grade >= relevantGrade {
			totalRelevant++
		}
	}
	if totalRelevant == 0 {
		correct := len(retrieval) == 0
		result.CorrectNoMatch = &correct
		if !correct {
			result.Findings = append(result.Findings, "无答案用例返回了段落")
		}
		return result
	}
	slices.SortFunc(idealGrades, func(a, b int) int { return cmp.Compare(b, a) })
	var idealDCG, dcg float64
	for i, grade := range idealGrades[:min(ragK, len(idealGrades))] {
		idealDCG += discountedGain(grade, i)
	}
	metrics := RAGScores{}
	matches := 0
	returnedEvidence := make(map[string]bool)
	countedRelevant := make(map[string]bool)
	lastHit := -1
	for i, label := range retrieval {
		if label.Relevance > 0 && !returnedEvidence[label.EvidenceKey] {
			dcg += discountedGain(label.Relevance, i)
			returnedEvidence[label.EvidenceKey] = true
		}
		if label.Relevance >= relevantGrade && !countedRelevant[label.EvidenceKey] {
			countedRelevant[label.EvidenceKey] = true
			matches++
			lastHit = i
			if metrics.MRR == 0 {
				metrics.MRR = 1 / float64(i+1)
			}
		}
	}
	for i, label := range retrieval {
		if label.Relevance == 0 && i < lastHit {
			result.Findings = append(result.Findings, fmt.Sprintf("第 %d 名无关，排在有效命中之前", i+1))
		}
	}
	missing := make(map[string]bool)
	for _, label := range result.RelevantSections {
		key := label.EvidenceKey
		if key == "" {
			key = label.FileName + "\x00" + label.SectionKey
		}
		if label.Relevance >= relevantGrade && !countedRelevant[key] && !missing[key] {
			result.Findings = append(result.Findings, "遗漏 "+label.FileName+" / "+label.SectionKey)
			missing[key] = true
		}
	}
	metrics.Recall = float64(matches) / float64(totalRelevant)
	metrics.Precision = float64(matches) / ragK
	if len(retrieval) > 0 {
		metrics.ReturnedPrecision = float64(matches) / float64(len(retrieval))
	}
	metrics.NDCG = dcg / idealDCG
	result.Metrics = &metrics
	return result
}

func discountedGain(grade, index int) float64 {
	gain := (1 << uint(grade)) - 1
	return float64(gain) / math.Log2(float64(index+2))
}

func (r *RAGReport) Compare(baseline RAGReport) error {
	if r.Dataset != baseline.Dataset || r.K != baseline.K || len(r.Cases) != len(baseline.Cases) ||
		r.Answerable != baseline.Answerable || r.NoAnswer.Total != baseline.NoAnswer.Total {
		return fmt.Errorf("RAG 基线与当前测试集或评分范围不一致")
	}
	comparison := &ragComparison{
		Metrics:         r.Metrics.delta(baseline.Metrics),
		NoAnswer:        r.NoAnswer.Passed - baseline.NoAnswer.Passed,
		Cases:           make(map[string]RAGScores),
		NoAnswerChanges: make(map[string]bool),
	}
	for i, current := range r.Cases {
		previous := baseline.Cases[i]
		if current.ID != previous.ID || (current.Metrics == nil) != (previous.Metrics == nil) {
			return fmt.Errorf("RAG 基线用例 %d 不一致", i+1)
		}
		if current.Metrics == nil {
			if current.CorrectNoMatch == nil || previous.CorrectNoMatch == nil {
				return fmt.Errorf("RAG 基线缺少无答案用例 %s 的结果", current.ID)
			}
			if *current.CorrectNoMatch != *previous.CorrectNoMatch {
				comparison.NoAnswerChanges[current.ID] = *current.CorrectNoMatch
			}
		} else {
			delta := current.Metrics.delta(*previous.Metrics)
			if delta != (RAGScores{}) {
				comparison.Cases[current.ID] = delta
			}
		}
	}
	r.Comparison = comparison
	return nil
}

func (s RAGScores) delta(old RAGScores) RAGScores {
	return RAGScores{s.Recall - old.Recall, s.Precision - old.Precision, s.ReturnedPrecision - old.ReturnedPrecision, s.MRR - old.MRR, s.NDCG - old.NDCG}
}
