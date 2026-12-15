package evaluation

import "testing"

func TestConceptChecks(t *testing.T) {
	for _, tc := range []struct {
		id, text string
		want     int
	}{
		{"DOC-06", "报名截止日期存在冲突，无法确定：旧版报名截止日期为12月20日。", 1},
		{"DOC-06", "旧版是12月20日，最新日期为12月20日。", 2},
		{"DOC-06", "旧版截止日期为12月20日，当前无法确认，不存在冲突。", 0},
		{"Q25", "P=本地可运行队列。遇到系统调用时会被挂起让出，不阻塞底层线程。", 2},
		{"Q25", "P不是本地运行队列，它持有本地运行队列。不能说所有系统调用都不会阻塞线程。", 0},
	} {
		if got := conceptFailures(tc.id, normalize(tc.text)); len(got) != tc.want {
			t.Errorf("%s: %v", tc.text, got)
		}
	}
}
