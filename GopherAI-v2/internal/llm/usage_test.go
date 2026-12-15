package llm

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestLogUsageDerivesMissTokens(t *testing.T) {
	var buffer bytes.Buffer
	flags := log.Flags()
	log.SetOutput(&buffer)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(flags)
	}()

	LogUsage("req-1", "final", &schema.Message{ResponseMeta: &schema.ResponseMeta{
		Usage: &schema.TokenUsage{
			PromptTokens:       100,
			CompletionTokens:   20,
			PromptTokenDetails: schema.PromptTokenDetails{CachedTokens: 60},
		},
	}})
	line := buffer.String()
	for _, want := range []string{"request=req-1", "stage=final", "prompt_tokens=100", "cached_tokens=60", "cache_miss_tokens=40", "completion_tokens=20"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line misses %q: %q", want, line)
		}
	}
}

func TestPromptTokensOf(t *testing.T) {
	if got := PromptTokensOf(nil); got != 0 {
		t.Fatalf("PromptTokensOf(nil) = %d, want 0", got)
	}
	if got := PromptTokensOf(&schema.Message{}); got != 0 {
		t.Fatalf("PromptTokensOf(no meta) = %d, want 0", got)
	}
	if got := PromptTokensOf(&schema.Message{ResponseMeta: &schema.ResponseMeta{}}); got != 0 {
		t.Fatalf("PromptTokensOf(no usage) = %d, want 0", got)
	}
	message := &schema.Message{ResponseMeta: &schema.ResponseMeta{
		Usage: &schema.TokenUsage{PromptTokens: 128, PromptTokenDetails: schema.PromptTokenDetails{CachedTokens: 64}},
	}}
	if got := PromptTokensOf(message); got != 128 {
		t.Fatalf("PromptTokensOf = %d, want 128", got)
	}
}

func TestLogUsageSkipsMissingUsage(t *testing.T) {
	var buffer bytes.Buffer
	flags := log.Flags()
	log.SetOutput(&buffer)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(flags)
	}()

	LogUsage("req-2", "final", nil)
	LogUsage("req-2", "final", &schema.Message{})
	LogUsage("req-2", "final", &schema.Message{ResponseMeta: &schema.ResponseMeta{}})
	if buffer.Len() != 0 {
		t.Fatalf("expected no log output, got %q", buffer.String())
	}
}
