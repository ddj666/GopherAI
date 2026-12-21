package location

import "testing"

func TestV224_05(t *testing.T) {
	x := ParseWeatherTargets("只查杭州的天气，顺便查一下通知里的城市。")
	if x.Supports("上海", "", "举办城市：上海。") || !x.Explicit("杭州") {
		t.Fatal(x)
	}
}
func TestV224_06(t *testing.T) {
	for _, s := range []string{"气温", "湿度", "风力", "天气", "带伞", " weather", " rain"} {
		x := ParseWeatherTargets("只查杭州" + s + "，顺便查上海场报名费。")
		if !x.Rejects("上海") || !x.Explicit("杭州") {
			t.Fatal(s, x)
		}
	}
}
func TestV224_13(t *testing.T) {
	if CitySource("杭州", "只查杭州气温，顺便查上海场报名费。", nil) != OriginQuestion {
		t.Fatal()
	}
}
func TestV224_14(t *testing.T) {
	x := ParseWeatherTargets("查杭州天气，再查通知里举办地的天气")
	if !x.Explicit("杭州") || !x.Supports("上海", "", "举办城市：上海") {
		t.Fatal(x)
	}
	if !ParseWeatherTargets("先查通知里的举办城市，再查当地天气").Supports("杭州", "", "举办城市：杭州") {
		t.Fatal("lost dependency")
	}
}
