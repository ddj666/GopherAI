package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"gorm.io/gorm/logger"
)

func TestRequestSummary(t *testing.T) {
	var out bytes.Buffer
	old := chatLogger
	chatLogger = slog.New(slog.NewJSONHandler(&out, nil))
	t.Cleanup(func() { chatLogger = old })
	ctx, m := Start(context.Background(), time.Now().Add(-time.Second), "request", true)
	m.Model(ToolDecision)(&Usage{Input: 100, Output: 10, Cached: 40, CacheKnown: true})
	m.Model(Summary)(&Usage{Input: 300, Output: 20, Cached: 240, CacheKnown: true})
	m.Model(AnswerFallback)(nil)
	m.Tool()
	m.DecisionRound()
	m.RAGSections(2)
	sql := func() (string, int64) { return "private SQL", 1 }
	log := DatabaseLogger(logger.Discard)
	log.Trace(context.WithValue(ctx, databaseKey{}, DBHistory), time.Now().Add(-15*time.Millisecond), sql, nil)
	log.Trace(context.Background(), time.Now(), sql, nil)
	m.Log("failed")
	var row map[string]any
	if err := json.Unmarshal(out.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	stages := row["model_groups"].(map[string]any)
	if stages["decision"].(map[string]any)["input_tokens"] != float64(100) || stages["summary"].(map[string]any)["output_tokens"] != float64(20) || stages["fallback"].(map[string]any)["input_tokens"] != nil {
		t.Fatal(stages)
	}
	groups := row["db_groups"].(map[string]any)
	if groups["history"].(map[string]any)["queries"] != float64(1) {
		t.Fatalf("history group = %v", groups)
	}
	if row["model_calls"] != float64(3) || row["summary_calls"] != float64(1) || row["tool_calls"] != float64(1) || row["fallback_count"] != float64(1) ||
		row["decision_rounds"] != float64(1) || row["rag_sections"] != float64(2) ||
		row["usage_missing_calls"] != float64(1) || row["db_queries"] != float64(1) || row["history_ms"].(float64) < 15 ||
		row["input_tokens"] != nil || row["cache_hit_rate"] != 0.7 || row["first_decision_ms"] == nil || row["final_first_text_ms"] != nil || row["first_text_ms"] != nil || bytes.Contains(out.Bytes(), []byte("private SQL")) {
		t.Errorf("unexpected metrics: %s", out.String())
	}
}

func TestSummaryJobIsLoggedSeparately(t *testing.T) {
	var out bytes.Buffer
	old := chatLogger
	chatLogger = slog.New(slog.NewJSONHandler(&out, nil))
	t.Cleanup(func() { chatLogger = old })

	_, chat := Start(t.Context(), time.Now(), "same-request", false)
	ctx, job := Start(context.Background(), time.Now(), "same-request", false)
	chat.Model(FinalAnswer)(&Usage{Input: 10, Output: 5})
	chat.Log("completed")
	job.Model(Summary)(&Usage{Input: 200, Output: 40, Cached: 50, CacheKnown: true})
	DatabaseLogger(logger.Discard).Trace(context.WithValue(ctx, databaseKey{}, DBSummary),
		time.Now().Add(-time.Millisecond), func() (string, int64) { return "private SQL", 1 }, nil)
	job.LogSummary("save_failed")

	decoder := json.NewDecoder(&out)
	var request, summary map[string]any
	if err := decoder.Decode(&request); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(&summary); err != nil {
		t.Fatal(err)
	}
	if request["msg"] != "chat_metrics" || request["summary_calls"] != float64(0) ||
		request["input_tokens"] != float64(10) || request["db_queries"] != float64(0) {
		t.Fatalf("chat metrics contain summary work: %+v", request)
	}
	if summary["msg"] != "summary_metrics" || summary["request_id"] != request["request_id"] ||
		summary["status"] != "save_failed" || summary["summary_calls"] != float64(1) ||
		summary["input_tokens"] != float64(200) || summary["output_tokens"] != float64(40) ||
		summary["db_queries"] != float64(1) || summary["model_ms"] == nil {
		t.Fatalf("summary work isn't recorded separately: %+v", summary)
	}
}
