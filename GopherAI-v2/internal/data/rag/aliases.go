package rag

import "strings"

// 仅扩展能够识别用途的检索字段，不改写问题、资料及引用。
func fieldAliases(term string) []string {
	has := func(options ...string) bool {
		for _, word := range options {
			if strings.Contains(term, word) {
				return true
			}
		}
		return false
	}
	timeQuestion := has("几点", "啥时", "何时", "什么时候", "时间")
	switch {
	case term == "报到" || has("报到") && (timeQuestion || has("地点", "在哪", "哪里", "哪儿")):
		return []string{"签到"}
	case term == "签到":
		return []string{"报到"}
	case has("地铁", "轨道交通") && has("哪站", "哪一站", "什么站", "哪里下", "哪儿下", "在哪下"):
		return []string{"地铁站", "轨道交通站"}
	case has("开车", "自驾", "停车") && has("停哪", "停在哪", "哪里停", "哪儿停", "哪里可以停", "哪儿可以停"):
		return []string{"停车场", "停车位", "停车区", "停放车辆"}
	case has("讲座", "活动", "演出", "会议", "论坛") && has("开始", "开场") && timeQuestion &&
		!has("报名", "售票", "购票", "检票", "签到", "入场", "直播", "撤场", "散场"):
		return []string{"开场", "活动开始", "演出开始", "会议开始", "讲座开始", "论坛开始"}
	case term == "出发城市" || term == "出发地点" || term == "始发城市":
		return []string{"出发地", "始发地", "出发点"}
	case term == "举办城市" || term == "举办地点":
		return []string{"举办地", "举办城市"}
	}
	return nil
}
