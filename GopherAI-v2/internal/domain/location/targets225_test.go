package location

import (
	"slices"
	"testing"
)

func TestSplitQueryActions(t *testing.T) {
	for _, join := range []string{"并", "再", "然后", "顺便", "同时", "另外", "并且"} {
		if got := splitQueryActions("只查杭州天气" + join + "帮我查一下上海报名费"); !slices.Equal(got, []string{"只查杭州天气", "帮我查一下上海报名费"}) {
			t.Error(got)
		}
	}
}
func TestWeatherActionScope(t *testing.T) {
	for _, q := range []string{"杭州天气和上海场报名费", "上海报名费和杭州天气", "查询杭州气温并查询上海活动地点", "先查上海报名费再查杭州天气", "查杭州天气同时查询上海场资料"} {
		x := ParseWeatherTargets(q)
		if !x.Explicit("杭州") || !x.Rejects("上海") {
			t.Error(q, x)
		}
	}
	for _, q := range []string{"杭州和上海天气怎么样？", "杭州与上海的气温分别是多少？", "查杭州、上海的天气。", "杭州及上海今天会下雨吗？", "查杭州天气再查上海天气"} {
		x := ParseWeatherTargets(q)
		if !x.Explicit("杭州") || !x.Explicit("上海") {
			t.Error(q, x)
		}
	}
}
func TestWeatherActionExclusions(t *testing.T) {
	for _, q := range []string{"查杭州天气并且不要查上海天气", "查杭州天气，别查上海天气", "只查杭州天气并且不再查上海天气"} {
		x := ParseWeatherTargets(q)
		if !x.Explicit("杭州") || !x.Excludes("上海") {
			t.Error(q, x)
		}
	}
}
func TestWeatherActionReferences(t *testing.T) {
	for _, q := range []string{"先查资料中的举办城市再查当地天气", "查一下通知中的举办地，然后告诉我那里会不会下雨。", "查询杭州天气再查活动举办城市的天气"} {
		x := ParseWeatherTargets(q)
		if !x.Supports("上海", "", "举办城市是上海") {
			t.Error(q, x)
		}
	}
	if CitySource("杭州", "那明天呢？", []string{"杭州天气怎么样？"}) != OriginHistory {
		t.Error("history")
	}
}
