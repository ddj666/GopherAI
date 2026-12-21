package runtime

import (
	"GopherAI/config"
	"os"
	"slices"
	"testing"
)

func TestV227_01(t *testing.T) {
	run226(t, scenario226{"sub_shanghai", "请查上海场的活动地点和报名费用", "# 上海活动\n\n## 杭州场报名信息\n\n报名费：65元。", "", false})
}
func TestV227_02(t *testing.T) {
	run226(t, scenario226{"sub_hangzhou", "请查杭州场的活动地点和报名费用", "# 上海活动\n\n## 杭州场报名信息\n\n报名费：65元。", "", true})
}
func TestV227_03(t *testing.T) {
	run226(t, scenario226{"sub_control", "请查上海场的活动地点和报名费用", "# 上海活动\n\n## 杭州场\n\n### 报名信息\n\n报名费：65元。", "", false})
}
func TestV227_09(t *testing.T) {
	run226(t, scenario226{"reverse_control", "上海、南京两场报名费和杭州、北京的天气", "上海场报名费65元。南京场报名费80元。", "上海", false})
}
func TestV227_10(t *testing.T) {
	run226(t, scenario226{"reverse_shanghai", "上海、南京两场报名费和杭州、北京两地的天气", "上海场报名费65元。南京场报名费80元。", "上海", false})
}
func TestV227_11(t *testing.T) {
	run226(t, scenario226{"reverse_nanjing", "上海、南京两场报名费和杭州、北京两地的天气", "上海场报名费65元。南京场报名费80元。", "南京", false})
}
func TestV227_12(t *testing.T) {
	run226(t, scenario226{"reverse_hangzhou", "上海、南京两场报名费和杭州、北京两地的天气", "上海场报名费65元。南京场报名费80元。", "杭州", true})
}
func TestV227_13(t *testing.T) {
	run226(t, scenario226{"reverse_beijing", "上海、南京两场报名费和杭州、北京两地的天气", "上海场报名费65元。南京场报名费80元。", "北京", true})
}
func TestV227_07(t *testing.T) { plan227(t, "上海") }
func TestV227_08(t *testing.T) { plan227(t, "杭州") }
func plan227(t *testing.T, city string) {
	t.Helper()

	old := config.AgentSettings()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config/config.toml", []byte("[agent]\nplanningEnabled=true\nparallelEnabled=true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.InitConfig(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { config.GetConfig().Agent = old })
	tc := scenario226{"planned", "请查" + city + "场的活动地点和报名费用", "# 上海活动\n\n## 杭州场报名信息\n\n报名费：65元。", "", city == "杭州"}
	a, b := execute226(t, tc, false), execute226(t, tc, true)
	if a.Content != b.Content || !slices.Equal(a.Citations, b.Citations) || !tc.allowed && len(a.Citations) != 0 || tc.allowed && (len(a.Citations) != 1 || a.Citations[0].Heading != "杭州场报名信息") {
		t.Fatal(a.Content, b.Content)
	}
}
