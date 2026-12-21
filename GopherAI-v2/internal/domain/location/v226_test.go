package location

import "testing"

func check226(t *testing.T, q string, want ...string) {
	t.Helper()
	x := ParseWeatherTargets(q)
	for _, city := range []string{"杭州", "南京", "北京", "上海"} {
		allow := false
		for _, w := range want {
			allow = allow || city == w
		}
		if x.Explicit(city) != allow || x.Rejects(city) == allow {
			t.Error(q, city, x)
		}
	}
}
func TestV226_14(t *testing.T) {
	check226(t, "查杭州、北京的天气和上海、南京两场报名费", "杭州", "北京")
	check226(t, "只查杭州气温和上海、南京报名费用", "杭州")
}
func TestV226_15(t *testing.T) {
	check226(t, "上海、南京两场报名费和杭州天气", "杭州")
	check226(t, "上海、南京两场报名费和杭州、北京天气", "杭州", "北京")
	check226(t, "比较杭州和南京活动费用及当地天气", "杭州", "南京")
	check226(t, "查杭州天气并且不要查上海天气", "杭州")
}
