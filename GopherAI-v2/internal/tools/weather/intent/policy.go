package intent

import (
	"GopherAI/internal/domain/directive"
	"GopherAI/internal/domain/location"
	"regexp"
	"strings"
)

const Name = "get_weather"

var request = regexp.MustCompile(`^(?:请|帮我|请帮我)?(?:只|仅|再)?(?:查询|查一下|查|看看)[\p{Han}a-zA-Z ]{1,15}天气$`)
var forecasts = regexp.MustCompile("预报|气候|空气质量|台风|降雪|预警")

func Policy() directive.Policy {
	return directive.Policy{Name: Name, UnbackedReading: unbackedReading, Names: []string{"天气预报", "天气"}, Hints: []string{"气温", "温度"}, Request: request.MatchString, NeedsContext: func(s string) bool { return location.HasWeatherIntent(s) || forecasts.MatchString(s) }}
}

const unit = `(?:度|级|km/h|m/s|公里每小时|米每秒|mph|节)`
const humidity = `(?:湿度|humidity)`
const MeasurementPattern = `(?i)气温|` + humidity + `|风速|风力|摄氏|华氏|百分之|temperature|wind speed|[°℃℉]|[0-9]\s*` + unit

// Only complete, independently present measurements are evidence.
// The unit vocabulary is shared with the existing observation renderer.
const scalar = `[+−-]?[0-9０-９]+(?:[.．][0-9０-９]+)?\s*`

var reading = regexp.MustCompile(`(?i)` + humidity + `[\s:：为=]*(` + scalar + `)%|` + scalar + `(?:°[CF]?|[℃℉]|` + unit + `)`)

// Preserve the type of a percentage, without treating emphasis or the
// separator between label and value as part of the observed quantity.
var readingFormat = strings.NewReplacer("**", "", "__", "", "％", "%")

func measurements(s string) []string {
	matches := reading.FindAllStringSubmatch(readingFormat.Replace(s), -1)
	var values []string
	for _, m := range matches {
		if m[1] != "" {
			values = append(values, "humidity:"+strings.TrimSpace(m[1])+"%")
		} else {
			values = append(values, m[0])
		}
	}
	return values
}
func unbackedReading(basis, answer string) bool {
	claims := measurements(answer)
	if len(claims) == 0 {
		return false
	}
	known := map[string]bool{}
	for _, v := range measurements(basis) {
		known[v] = true
	}
	for _, v := range claims {
		if !known[v] {
			return true
		}
	}
	return false
}
