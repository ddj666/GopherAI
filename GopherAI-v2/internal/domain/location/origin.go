package location

import (
	"regexp"
	"strings"
)

type CityOrigin int

const (
	OriginUnknown CityOrigin = iota
	OriginQuestion
	OriginHistory
	OriginDocument
)

var documentTarget = regexp.MustCompile(`举办(城市|地)|活动(地点|城市)|出发(城市|地)|所在城市|主班车|备选班车|(?:资料|通知|文档|文件).{0,15}(?:当地|该城市|城市|地点|那里)`)
var followUp = regexp.MustCompile(`那里|那边|当地|该市|该城市|那个城市|这座城市|那儿|^(那|那么)?(明天|后天|今天|现在|今晚).{0,8}呢`)
var multiple = regexp.MustCompile(`[、，,和与及或/]|以及|还有|\s+and\s+`)

// CitySource classifies the request only. Document evidence is checked at dispatch.
func CitySource(city, q string, users []string) CityOrigin {
	q = strings.TrimSpace(q)
	targets := ParseWeatherTargets(q)
	if targets.Excludes(city) {
		return OriginUnknown
	}
	if targets.Explicit(city) {
		return OriginQuestion
	}
	if targets.roles != 0 || targets.document {
		return OriginDocument
	}
	if targets.direct != "" || targets.negative != "" {
		return OriginUnknown
	}
	if city == "" || !followUp.MatchString(q) {
		return OriginUnknown
	}
	for i := len(users) - 1; i >= 0; i-- {
		prev := strings.TrimSpace(users[i])
		if prev == "" || prev == q {
			continue
		}
		if !denied.MatchString(prev) && !multiple.MatchString(prev) && !documentTarget.MatchString(prev) && CityInText(city, prev) {
			return OriginHistory
		}
		break
	}
	return OriginUnknown
}
