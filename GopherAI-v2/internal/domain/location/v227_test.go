package location

import "testing"

func TestV227_14(t *testing.T) {
	for _, mod := range []string{"两地", "各自", "两个城市", "各地"} {
		weather := "杭州、北京" + mod + "的天气"
		for _, q := range []string{weather + "和上海、南京报名费", "上海、南京报名费和" + weather, "上海、南京报名费，再查" + weather} {
			check226(t, q, "杭州", "北京")
		}
	}
}
func TestV227_15(t *testing.T) {
	check226(t, "比较杭州和南京活动费用及当地天气", "杭州", "南京")
	check226(t, "比较杭州和南京活动费用，再查两地的天气", "杭州", "南京")
	check226(t, "查杭州天气并且不要查上海天气", "杭州")
	if CitySource("杭州", "那明天呢？", []string{"杭州天气"}) != OriginHistory {
		t.Error("history")
	}
	x := ParseWeatherTargets("先查资料中的举办城市，再查当地天气")
	if !x.Supports("上海", "", "举办城市：上海") || x.Supports("南京", "", "从南京出发") {
		t.Fatal(x)
	}
}
