package weather

import (
	"GopherAI/internal/agent/tool"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var citationIDPattern = regexp.MustCompile(`^[DF][1-9][0-9]*$`)

func ParseArguments(raw string) (city, source string, result tool.Result) {
	var args struct {
		City      string `json:"city"`
		SourceRef string `json:"sourceRef"`
	}
	if json.Unmarshal([]byte(raw), &args) != nil {
		return "", "", tool.Result{Status: "invalid", Message: "需要城市名与可选的资料引用编号。"}
	}
	return validateArguments(args.City, args.SourceRef)
}
func validateArguments(city, source string) (string, string, tool.Result) {
	city = strings.Join(strings.Fields(city), " ")
	switch strings.ToLower(city) {
	case "", "这里", "那里", "这儿", "那儿", "当地", "本地", "当前位置", "所在城市", "该城市", "该市", "这个城市", "那个城市", "here", "there":
		return "", "", tool.Result{Status: "invalid", Message: "尚未确定城市。请询问用户具体城市，不要用代词查询天气。"}
	}
	if utf8.RuneCountInString(city) > 80 || strings.ContainsFunc(city, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !strings.ContainsRune(" -'’.·", r)
	}) {
		return "", "", tool.Result{Status: "invalid", Message: "请用户补充或确认城市。"}
	}
	source = strings.TrimSpace(source)
	if source != "" && !citationIDPattern.MatchString(source) {
		return city, "", tool.Result{Status: "invalid", Message: "请使用本轮检索返回的引用编号，例如 D1。"}
	}
	return city, source, tool.Result{}
}
