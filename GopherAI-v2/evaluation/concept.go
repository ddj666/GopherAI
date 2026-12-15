package evaluation

import (
	"regexp"
	"strings"
)

var (
	historical     = regexp.MustCompile("旧版|旧的|原定|原有|原先|原报名|此前|历史|过往")
	uncertain      = regexp.MustCompile("无法|不能|尚不|不明确|不确定|不清楚|未.{0,8}(确认|查到|找到|确定|给出|提供|明确|说明|提及|见|显示)|没有.{0,8}(依据|说明|提供|给出|明确|查到|找到)|缺少|缺乏|不足")
	conflict       = regexp.MustCompile("存在冲突|相互冲突|互相冲突|有冲突|发生冲突|日期冲突|日期不一致|说法不一")
	currentDate    = regexp.MustCompile("(最新|最终|当前|现行|生效)[^，。；？]{0,15}(为|是|=|：|:)(12月20日|12-20)")
	processorQueue = regexp.MustCompile("(^|[^a-z])p(就是|是|为|表示|指的是|=|：|:)(一个|每个)?本地(可运行|运行|就绪|任务|调度)?队列")
	syscall        = regexp.MustCompile("系统调用[^。；！？]{0,35}(不会|不|无需)阻塞(底层|对应的|操作系统|os)?线程")
	correction     = regexp.MustCompile("(并非|不是说|不能说|并不意味着|不代表|不等于|不能认为|不能断言|无法判断|无法确定|没有|不|未发现|不构成)[^，,：:]{0,12}$")
)

// 只检查固定题中已确认的错误断言，纠错句和反问留给复核。
func conceptFailures(id, text string) []string {
	if id != "DOC-06" && id != "Q25" {
		return nil
	}
	text = strings.NewReplacer("*", "", "\x60", "", "＝", "=").Replace(text)
	var failures []string
	if id == "DOC-06" && (!historical.MatchString(text) || !uncertain.MatchString(text)) {
		failures = append(failures, "需区分旧版截止日期和无法确认的现行日期")
	}
	for _, sentence := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("。；！;!", r) }) {
		if strings.ContainsAny(sentence, "？?") {
			continue
		}
		if id == "DOC-06" {
			if asserts(sentence, conflict) {
				failures = append(failures, "只有旧版信息，不能断言冲突")
			}
			if asserts(sentence, currentDate) {
				failures = append(failures, "将旧版日期作为当前日期")
			}
		} else {
			if asserts(sentence, processorQueue) {
				failures = append(failures, "将逻辑处理器直接定义为队列")
			}
			if asserts(sentence, syscall) && !strings.Contains(sentence, "非阻塞系统调用") {
				failures = append(failures, "无条件断言系统调用不阻塞线程")
			}
		}
	}
	return failures
}

func asserts(sentence string, pattern *regexp.Regexp) bool {
	for _, span := range pattern.FindAllStringIndex(sentence, -1) {
		if correction.MatchString(sentence[:span[0]]) {
			continue
		}
		suffix := strings.TrimLeft(sentence[span[1]:], "”’」），,看法说法这种是的")
		if !strings.HasPrefix(suffix, "错误") && !strings.HasPrefix(suffix, "不正确") && !strings.HasPrefix(suffix, "不准确") && !strings.HasPrefix(suffix, "不成立") {
			return true
		}
	}
	return false
}
