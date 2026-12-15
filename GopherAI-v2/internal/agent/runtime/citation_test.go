package runtime

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	weathertool "GopherAI/internal/tools/weather"
	"context"
	"strings"
	"testing"

	eino "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func verifyWeatherSource(references *citation.Registry, city, source, question string, history []*schema.Message) string {
	return weathertool.VerifySource(city, source, question, history, references.Resolve(source), true).Status
}

func TestWeatherCitationUsesTheValidatedSource(t *testing.T) {
	references := citation.New([]uint{12, 18})
	for _, ref := range []chat.Citation{
		{ID: "D1", DocumentID: 12, Excerpt: "备用班车从杭州出发。"},
		{ID: "D2", DocumentID: 18, Excerpt: "实际举办城市为杭州。"},
		{ID: "D3", DocumentID: 19, Excerpt: "活动在杭州举行。"},
		{ID: "D4", DocumentID: 12, Heading: "主班车出发地", Excerpt: "主班车从上海出发，杭州也有备选出发点。"},
	} {
		references.Add(ref)
	}
	for _, ref := range []string{"", "D1", "D3", "D9"} {
		if verifyWeatherSource(references, "杭州", ref, "举办地现在的天气", nil) != "invalid" {
			t.Fatalf("accepted source %q", ref)
		}
	}
	if verifyWeatherSource(references, "上海", "D2", "举办地现在的天气", nil) != "invalid" {
		t.Fatal("accepted an excerpt that lacks the requested city")
	}
	if verifyWeatherSource(references, "杭州", "", "请查杭州的天气", nil) != "" {
		t.Fatal("an explicit user-supplied city needs no citation")
	}
	if verifyWeatherSource(references, "杭州市", "D2", "举办地现在的天气", nil) != "" {
		t.Fatal("the verified source must support the city name")
	}
	if verifyWeatherSource(references, "杭州", "D4", "查主班车出发城市的天气", nil) != "invalid" ||
		verifyWeatherSource(references, "上海", "D4", "查主班车出发城市的天气", nil) != "" {
		t.Fatal("the primary departure city must be supported by the cited excerpt")
	}
	references.RecordWeather("杭州", "D2")
	got := references.Sources("杭州小雨。")
	if len(got) != 1 || got[0].ID != "D2" {
		t.Fatalf("weather citation must use the recorded reference: %+v", got)
	}
}

type citationStreamModel struct {
	eino.ToolCallingChatModel
	chunks []*schema.Message
}

func (s citationStreamModel) Stream(context.Context, []*schema.Message, ...eino.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray(s.chunks), nil
}

func TestFinalReplyValidatesCitationMarkersAcrossChunks(t *testing.T) {
	references := citation.New([]uint{12})
	for _, ref := range []chat.Citation{
		{ID: "D1", DocumentID: 12, Excerpt: "实际举办城市为杭州。"},
		{ID: "D2", DocumentID: 18, Excerpt: "不在本轮资料范围。"},
	} {
		references.Add(ref)
	}
	input := []string{"杭州【", " ", "D", "1", " ", "】，［D", "99]附近[ D", "2 ]，详情[D1", "］。"}
	messages := make([]*schema.Message, 0, len(input)+1)
	for _, chunk := range input {
		messages = append(messages, schema.AssistantMessage(chunk, nil))
	}
	messages = append(messages, stoppedReply(""))
	var segments []string
	streamed, refs, err := generateFinalReply(t.Context(), "test", citationStreamModel{chunks: messages}, references, new(int), nil, "",
		func(text string) error {
			segments = append(segments, text)
			return nil
		}, nil)
	const want = "杭州[D1]，附近，详情[D1]。"
	if err != nil || streamed != want || strings.Join(segments, "") != want || len(refs) != 1 || refs[0].ID != "D1" {
		t.Fatalf("got %q, %#v, %+v, %v", streamed, segments, refs, err)
	}
	for _, segment := range segments {
		if strings.Contains(citation.WithoutDocumentMarkers(segment), "[D") {
			t.Fatalf("a citation was split across emitted segments: %q", segment)
		}
	}
	ordinary, refs, err := generateFinalReply(t.Context(), "test", &scriptedChat{
		replies: []*schema.Message{stoppedReply(strings.Join(input, ""))},
	}, references, new(int), nil, "", nil, nil)
	if err != nil || ordinary != streamed || len(refs) != 1 {
		t.Fatalf("ordinary result differed: %q, %+v, %v", ordinary, refs, err)
	}
}
