package rag

import "testing"

func TestContextualAliases(t *testing.T) {
	docs := []Snapshot{{Sections: Split("# 入场提示\n请在前台签到。\n\n# 交通\n地铁站在北门。\n\n# 车位\n停车场在东门。\n\n# 日程\n九点开场。", true)}}
	for _, tc := range []struct{ query, title string }{
		{"何时报到", "入场提示"}, {"地铁在哪站下", "交通"}, {"自驾停在哪", "车位"}, {"演出什么时候开始", "日程"},
	} {
		hits := Search(docs, tc.query, Relevance)
		if len(hits) != 1 || hits[0].Heading != tc.title {
			t.Errorf("%s: %+v", tc.query, hits)
		}
	}
	for _, query := range []string{"地铁票价", "开车多久", "会议何时结束", "报名费", "讲座报名何时开始", "演出几点开始售票"} {
		if hits := Search(docs, query, Relevance); len(hits) != 0 {
			t.Errorf("%s: %+v", query, hits)
		}
	}
}

func TestDistinctFieldsBeforeFileCutoff(t *testing.T) {
	docs := []Snapshot{{Sections: Split("# 费用\n费用甲\n\n# 费用乙\n费用乙\n\n# 费用丙\n费用丙\n\n# 交通\n集合出发地在北门", true)}}
	for _, strategy := range []Strategy{Relevance, Coverage} {
		hits := Search(docs, "费用 出发城市", strategy)
		if len(hits) != 3 || hits[0].Heading != "费用" || hits[1].Heading != "交通" || hits[1].StartLine != 10 {
			t.Errorf("%s: %+v", strategy, hits)
		}
	}
}
