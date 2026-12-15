package runtime

import (
	"context"
	"regexp"
	"strings"

	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// 每座城市使用已校验的查询名。MCP 的城市行可能是英文站点名。
var observation = regexp.MustCompile(`^城市: [^\n]+\n温度: (-?[0-9]+(?:\.[0-9]+)?°C)\n天气: ([^\n\[\]【】]+)\n湿度: ((?:100|[0-9]{1,2})%)\n风速: ([0-9]+(?:\.[0-9]+)? km/h)$`)

func weatherLines(steps []chat.ToolStep, refs *citation.Registry) []string {
	var lines []string
	for _, step := range steps {
		if step.Name != "get_weather" || step.Input == "" {
			continue
		}
		if step.Status != "ok" {
			if step.Output == "暂时查不到该城市的实时天气。" {
				lines = append(lines, "暂时查不到"+step.Input+"的实时天气，请稍后重试。")
			}
			continue
		}
		fields := observation.FindStringSubmatch(strings.TrimSpace(step.Output))
		if fields == nil {
			lines = append(lines, step.Input+"的天气数据不完整，暂时无法确认。")
			continue
		}
		city := step.Input
		if refs.Resolve(step.SourceRef) != nil {
			city += " [" + step.SourceRef + "]"
		}
		lines = append(lines, city+"，当前天气为"+fields[2]+"，气温 "+fields[1]+"，湿度 "+fields[3]+"，风速 "+fields[4]+"。")
	}
	return lines
}

const weatherNotice = "工具阶段已结束。系统已逐城市展示实时天气或查询失败信息，并标注地点来源。不要调用工具，不要复述天气或观测值。仅回答用户另外提出的问题或建议，每项单独一行，以「补充：」开头，资料事实标注本轮引用。没有其他问题时只输出「无」。"

// 在整行通过检查前不下发，避免跨 delta 的错误数字进入页面和停止快照。
var weatherClaim = regexp.MustCompile(`(?i)气温|温度|湿度|风速|风力|摄氏|华氏|百分之|humidity|temperature|wind speed|[°℃℉]|[0-9]\s*(?:度|级|km/h|m/s|公里每小时|米每秒|mph|节)`)

var percentage = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*[%％]`)

// 资料与天气混合提问时，保留有原文依据的退款等百分比。
func unsupportedPercentage(line string, refs *citation.Registry) bool {
	values := percentage.FindAllString(line, -1)
	if len(values) == 0 {
		return false
	}
	sources := refs.Sources(line)
	for _, value := range values {
		supported := false
		for _, source := range sources {
			if !strings.Contains(line, "["+source.ID+"]") {
				continue
			}
			for _, original := range percentage.FindAllString(source.Excerpt, -1) {
				if original == value {
					supported = true
					break
				}
			}
			if supported {
				break
			}
		}
		if !supported {
			return true
		}
	}
	return false
}

func generateFinalReply(ctx context.Context, requestID string, llm model.ToolCallingChatModel,
	refs *citation.Registry, promptTokens *int, messages []*schema.Message, lastContent string,
	stream func(string) error, steps []chat.ToolStep,
) (string, []chat.Citation, error) {
	lines := weatherLines(steps, refs)
	if len(lines) == 0 {
		return generateModelReply(ctx, requestID, evidenceNotice(finalAnswerNotice, steps, refs), llm, refs, promptTokens, messages, lastContent, stream)
	}
	var answer strings.Builder
	emit := func(line string) error {
		if answer.Len() > 0 {
			line = "\n\n" + line
		}
		if stream != nil {
			if err := stream(line); err != nil {
				return err
			}
		}
		answer.WriteString(line)
		return nil
	}
	for _, line := range lines {
		if err := emit(line); err != nil {
			return "", nil, err
		}
	}
	appendExtra := func(line string) error {
		extra, ok := strings.CutPrefix(strings.TrimSpace(line), "补充：")
		extra = strings.TrimSpace(extra)
		if !ok || extra == "" || extra == "无" || weatherClaim.MatchString(extra) || unsupportedPercentage(extra, refs) {
			return nil
		}
		return emit(extra)
	}
	var pending strings.Builder
	var delta func(string) error
	if stream != nil {
		delta = func(chunk string) error {
			for {
				line, rest, more := strings.Cut(chunk, "\n")
				pending.WriteString(line)
				if !more {
					return nil
				}
				if err := appendExtra(pending.String()); err != nil {
					return err
				}
				pending.Reset()
				chunk = rest
			}
		}
	}
	text, _, err := generateModelReply(ctx, requestID, evidenceNotice(weatherNotice, steps, refs), llm, refs, promptTokens, messages, lastContent, delta)
	if err != nil {
		return "", nil, err
	}
	if stream != nil {
		text = pending.String()
	}
	for _, line := range strings.Split(text, "\n") {
		if err := appendExtra(line); err != nil {
			return "", nil, err
		}
	}
	result := answer.String()
	return result, refs.Sources(result), nil
}
