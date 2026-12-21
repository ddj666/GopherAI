package location

import "testing"

func TestV223_07(t *testing.T) {
	if CitySource("上海", "那里呢", []string{"不要查上海天气"}) != OriginUnknown {
		t.Fatal("excluded history")
	}
	if !ParseWeatherTargets("只查杭州天气，另查上海活动地点").Rejects("上海") {
		t.Fatal("background city")
	}
	x := ParseWeatherTargets("从上海出发，查举办地天气")
	if !x.Supports("杭州", "", "举办城市为杭州") || x.Supports("杭州", "", "杭州") || x.Supports("上海", "", "上海出发") {
		t.Fatal(x)
	}
}
func TestV223_08(t *testing.T) {
	x := ParseWeatherTargets("查询举办地天气，不要查询出发地")
	if !x.Supports("杭州", "", "举办地杭州。杭州出发") || x.Supports("上海", "", "主班车从上海出发") {
		t.Fatal(x)
	}
}
func TestV223_10(t *testing.T) {
	for _, q := range []string{"分别查询举办地和出发地天气", "查询举办地、出发地天气"} {
		x := ParseWeatherTargets(q)
		if !x.Supports("杭州", "", "举办地杭州") || !x.Supports("上海", "", "出发地上海") {
			t.Fatal(x)
		}
	}
	x := ParseWeatherTargets("查询杭州天气，再查资料中举办地天气")
	if !x.Explicit("杭州") || !x.Supports("上海", "", "举办地上海") {
		t.Fatal(x)
	}
}
