package location

import (
	"strings"
	"testing"
)

func TestV230WeatherMetrics(t *testing.T) {
	for _, q := range []string{"先从资料查活动举办城市，再告诉我当地现在的天气和温度。", "从交通指南查主班车的出发地，再查那个城市现在的天气和温度。", "查举办城市，再查杭州和南京两地的天气和温度"} {
		x := ParseWeatherTargets(q)
		if q == "查举办城市，再查杭州和南京两地的天气和温度" {
			if x.Supports("上海", "", "举办城市：上海。") || !x.Explicit("南京") {
				t.Fatal(q, x)
			}
			continue
		}
		h := x.Supports("杭州", "", "本次活动的实际举办城市是杭州。")
		b := x.Supports("上海", "", "主班车从上海出发。")
		if h == b || h != (strings.HasPrefix(q, "先")) {
			t.Fatal(q, x, h, b)
		}
	}
}
