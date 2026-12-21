package loop

import "testing"

func TestFactLabels(t *testing.T) {
	for _, tc := range []struct {
		label, text string
		want        bool
	}{
		{"活动举办城市", "本次活动的实际举办城市是广州", true},
		{"活动地点最近地铁站", "最近的地铁站是西门站", true},
		{"报名资格条件", "报名资格 申请人必须年满十八周岁", true},
		{"报名年龄要求", "申请人必须年满二十周岁", true},
		{"报名年龄要求", "年龄待定", false},
		{"最近地铁站", "公交站在门口", false},
		{"出发城市", "举办城市为广州", false},
	} {
		if supportsFact(tc.label, tc.text) != tc.want {
			t.Errorf("%s: %s", tc.label, tc.text)
		}
	}
}
