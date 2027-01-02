package weather

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/location"
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

func getWeather(ctx context.Context, requestID, city string, fetch func(context.Context, string) (string, error)) tool.Result {
	start := time.Now()
	text, err := fetch(ctx, city)
	log.Printf("auto chat request=%s weather_mcp_ms=%d success=%t timeout=%t canceled=%t",
		requestID, time.Since(start).Milliseconds(), err == nil && strings.TrimSpace(text) != "",
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled))
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded && err != nil {
		return tool.Result{Status: "timeout", Message: "工具调用超时。"}
	}
	if err != nil || strings.TrimSpace(text) == "" {
		return tool.Result{Status: "unavailable", Message: "暂时查不到该城市的实时天气。"}
	}
	if _, reason := ParseObservation(city, text); reason != "" {
		metrics.From(ctx).Count(metrics.WeatherRejected, 1)
		return tool.Result{Status: "unavailable", ErrorCode: reason, Message: ObservationFailure}
	}
	metrics.From(ctx).Count(metrics.WeatherVerified, 1)
	return tool.Result{Status: "ok", Data: []string{strings.TrimSpace(text)}}
}

// Only explicit aliases can establish a cross-language match.
var stationNames = map[string]string{
	"杭州": "hangzhou", "北京": "beijing", "上海": "shanghai", "南京": "nanjing",
	"广州": "guangzhou", "深圳": "shenzhen", "成都": "chengdu", "武汉": "wuhan",
	"天津": "tianjin", "重庆": "chongqing", "宁波": "ningbo", "湖州": "huzhou", "温州": "wenzhou", "绍兴": "shaoxing", "苏州": "suzhou", "无锡": "wuxi", "西安": "xian", "珠海": "zhuhai", "佛山": "foshan", "济南": "jinan", "青岛": "qingdao", "郑州": "zhengzhou", "长沙": "changsha", "厦门": "xiamen", "福州": "fuzhou", "昆明": "kunming", "贵阳": "guiyang", "合肥": "hefei", "大连": "dalian", "沈阳": "shenyang", "南昌": "nanchang", "南宁": "nanning", "太原": "taiyuan", "西宁": "xining", "兰州": "lanzhou", "哈尔滨": "harbin", "长春": "changchun", "海口": "haikou", "石家庄": "shijiazhuang", "拉萨": "lhasa", "乌鲁木齐": "urumqi", "银川": "yinchuan", "呼和浩特": "hohhot", "东莞": "dongguan",
}

func stationName(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	station, ok := strings.CutPrefix(line, "城市: ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(station)
}
func StationMatches(city, text string) bool {
	station := stationName(text)
	return station != "" && station != "站点未提供" && (location.SameCity(station, city) || strings.EqualFold(stationNames[location.CityKey(city)], station))
}

// Reject a known different station before its measurements enter any reply path.
func stationConflict(city, text string) bool {
	if StationMatches(city, text) || stationNames[location.CityKey(city)] == "" {
		return false
	}
	station := location.CityKey(stationName(text))
	for key, name := range stationNames {
		if station == key || station == name {
			return true
		}
	}
	return false
}
