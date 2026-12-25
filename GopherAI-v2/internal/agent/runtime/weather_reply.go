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
			code := step.ErrorCode
			if code == "" {
				// Older saved steps carried only the display text.
				switch step.Output {
				case "工具调用超时。":
					code = "timeout"
				case "工具阶段时间不足，未能开始查询。":
					code = "not_started"
				case "暂时查不到该城市的实时天气。":
					code = "unavailable"
				}
			}
			switch code {
			case "timeout":
				lines = append(lines, step.Input+"天气查询超时，暂时无法确认。")
			case "not_started":
				lines = append(lines, step.Input+"天气未能在时限内开始查询，暂时无法确认。")
			case "unavailable":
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

const weatherNotice = "工具阶段已结束。系统已逐城市展示实时天气或查询失败信息，并标注城市来源，但没有展示具体地点。如果用户问了地点，必须逐项输出「补充：城市的活动地点为原文完整场馆名 [D编号]」，不要省略场馆。不要调用工具，不要复述天气或观测值。如果要求比较或建议，单独一行写「补充：更推荐某地，因为…」，必须给出明确选择，只以晴雨和体感作解释，禁止列出气温、风速、湿度、温度等字段名或数值，否则整行将被过滤。只补充用户确实问到的其他事项，未问历史时不提历史。先检查用户原问题和已有上下文。每一项都要输出，不能省略，每项单独一行，以「补充：」开头，资料事实标注本轮引用。没有其他问题时只输出「无」。"

// 在整行通过检查前不下发，避免跨 delta 的错误数字进入页面和停止快照。
var weatherClaim = regexp.MustCompile(`(?i)气温|温度|湿度|风速|风力|摄氏|华氏|百分之|humidity|temperature|wind speed|[°℃℉]|[0-9]\s*(?:度|级|km/h|m/s|公里每小时|米每秒|mph|节)`)

// Keep qualitative advice, but never let it supply a second set of readings.
var qualitativeAdvice = regexp.MustCompile(`建议|推荐|适合|适宜|出行|带伞|防晒`)
var numericClaim = regexp.MustCompile(`[0-9０-９零〇一二两三四五六七八九十百千万%％°℃℉]`)

func unsafeWeatherClaim(line string) bool {
	return weatherClaim.MatchString(line) && (!qualitativeAdvice.MatchString(line) || numericClaim.MatchString(line))
}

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
	stream func(string) error, steps []chat.ToolStep, checked ...scheduleReply,
) (string, []chat.Citation, error) {
	var fixed scheduleReply
	if len(checked) > 0 {
		fixed = checked[0]
	}
	lines := weatherLines(steps, refs)
	if len(fixed.lines) > 0 {
		if fixed.weather && len(lines) == 0 {
			lines = []string{"本轮未取得有效天气观测，无法确认实时天气。"}
		}
		lines = append(fixed.lines, lines...)
	}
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
	if len(fixed.lines) > 0 && !fixed.supplement {
		return answer.String(), refs.Sources(answer.String()), nil
	}
	appendExtra := func(line string) error {
		extra, ok := strings.CutPrefix(strings.TrimSpace(line), "补充：")
		if !ok {
			extra, ok = strings.CutPrefix(strings.TrimSpace(line), "补充:")
		}
		// A supported document line can survive a missing formatting prefix.
		if !ok && len(refs.DocumentIDs()) > 0 {
			clean := strings.TrimSpace(line)
			if citation.ContainsMarker(clean) && len(refs.Sources(clean)) > 0 || strings.Contains(clean, "未找到") && strings.Contains(clean, "无法确认") {
				extra, ok = clean, true
			}
		}
		extra = strings.TrimSpace(extra)
		if !ok || extra == "" || extra == "无" || unsafeWeatherClaim(extra) || unsupportedPercentage(extra, refs) {
			return nil
		}
		if len(fixed.lines) > 0 && (protectedClaim.MatchString(extra) || strings.Contains(extra, "签到") && !strings.Contains(extra, "签到地点")) {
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
	notice := evidenceNotice(weatherNotice, steps, refs)
	if len(fixed.lines) > 0 {
		notice = evidenceNotice("系统已展示核实的日程、举办城市、地铁站及天气结果。其他问题请分别以「补充：」开头单独一行作答，引用本轮对应资料。不要重复已展示的信息，没有其他内容时只写无。", steps, refs)
	}
	if len(fixed.lines) == 0 && len(refs.DocumentIDs()) > 0 {
		notice += "\n优先输出所问资料中的每个字段，部分任务缺信息也必须保留其他已查到的值。每行严格使用「补充：对象 字段 值 [D编号]」，缺失项另起一行「补充：本轮未找到对象的某字段，无法确认」。不要用表格。"
	}
	text, _, err := generateModelReply(ctx, requestID, notice, llm, refs, promptTokens, messages, lastContent, delta)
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
