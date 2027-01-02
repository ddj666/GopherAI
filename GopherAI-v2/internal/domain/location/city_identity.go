package location

import "strings"

// CityKey compares already validated names. Never use a comparison key as
// evidence or as a replacement for the original MCP argument.
func CityKey(city string) string {
	name := strings.ToLower(strings.Join(strings.Fields(city), " "))
	if base, ok := strings.CutSuffix(name, "市"); ok {
		if _, known := cityAliases[base]; known {
			return base
		}
	}
	return name
}

func SameCity(a, b string) bool {
	k := CityKey(a)
	return k != "" && k == CityKey(b)
}

// Keep in sync with the recovery UI via testdata/city_identity.json.
// Similar-looking districts and ambiguous province names remain distinct.
var cityAliases = func() map[string]struct{} {
	names := strings.Fields("北京 上海 天津 重庆 杭州 宁波 湖州 温州 绍兴 南京 苏州 无锡 成都 西安 武汉 深圳 广州 珠海 佛山 济南 青岛 郑州 长沙 厦门 福州 昆明 贵阳 合肥 大连 沈阳 南昌 南宁 太原 西宁 兰州 哈尔滨 长春 海口 石家庄 拉萨 乌鲁木齐 银川 呼和浩特 东莞")
	aliases := make(map[string]struct{}, len(names))
	for _, name := range names {
		aliases[name] = struct{}{}
	}
	return aliases
}()
