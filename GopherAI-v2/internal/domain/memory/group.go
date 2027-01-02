package memory

import "slices"

// Record 是一条记忆记录在迁移和修复时需要用到的字段。
// 调用方按原始记录编号升序传入，编号顺序就是事项的变更顺序。
type Record struct {
	ID      uint
	GroupID string
	Status  string
}

// Lifecycles 按删除边界把同一事项名称的历史记录划分成生命周期，返回每条记录所属的序号。
// 连续删除仅作为候选范围，编号归属由 PlanGroups 核对。
func Lifecycles(records []Record) []int {
	lifecycles := make([]int, len(records))
	index, closed := -1, true
	for i := range records {
		if records[i].Status == StatusDeleted {
			if index < 0 {
				index = 0
			}
			lifecycles[i] = index
			closed = true
			continue
		}
		if index < 0 || closed {
			index++
			closed = false
		}
		lifecycles[i] = index
	}
	return lifecycles
}

// AssignGroups 为缺失逻辑编号的记录补齐编号，可重复执行。
// 同一生命周期里已经存在的编号优先复用；没有可用编号时才建立新编号，
// 因此中途退出后重新执行不会把同一事项拆成多个编号。
func AssignGroups(records []Record) []Record {
	plan := PlanGroups(records)
	planned := slices.Clone(records)
	for i, row := range planned {
		if group := plan.Assign[row.ID]; row.GroupID == "" && group != "" {
			planned[i].GroupID = group
		}
	}
	return planned
}

// GroupPlan 是一次历史逻辑编号整理的规划结果。
type GroupPlan struct {
	// Assign 是记录编号到目标逻辑编号的映射，包含补齐缺失编号和修复错误关联。
	Assign map[uint]string
	// Remap 是旧逻辑编号到新逻辑编号的映射，用于同步改写历史快照。
	Remap map[string]string
	// Missing 是缺少逻辑编号的记录数量。
	Missing int
	// Conflicts 是同一生命周期出现多个逻辑编号的事项数量。
	Conflicts int
	// Unresolved 是无法可靠判断、保持原样的事项数量。
	Unresolved int
}

// PlanGroups 为同一会话、同一事项名称的记录规划逻辑编号。
// 同一生命周期只有一个编号时直接沿用并补齐缺失记录；出现多个编号时优先保留当前有效
// 记录的编号，把同一生命周期的其他历史版本归到该编号并记录需要改写的快照；
// 同一个编号跨越了删除边界、或没有任何可靠依据时保持原样，不做自动合并。
func PlanGroups(records []Record) GroupPlan {
	plan := GroupPlan{Assign: make(map[uint]string, len(records)), Remap: make(map[string]string)}
	lifecycles := Lifecycles(records)
	order := make([]int, 0, len(records))
	members := make(map[int][]int, len(records))
	for i := range records {
		scope := lifecycles[i]
		if _, ok := members[scope]; !ok {
			order = append(order, scope)
		}
		members[scope] = append(members[scope], i)
		if records[i].GroupID == "" {
			plan.Missing++
		}
	}
	// 同一个编号出现在多个生命周期时，无法判断历史快照属于哪一次事项，保留原样。
	owners := make(map[string]int, len(records))
	ambiguous := make(map[int]bool, len(order))
	for _, scope := range order {
		for _, i := range members[scope] {
			group := records[i].GroupID
			if group == "" {
				continue
			}
			if owner, ok := owners[group]; ok && owner != scope {
				ambiguous[owner], ambiguous[scope] = true, true
				continue
			}
			owners[group] = scope
		}
	}
	for _, scope := range order {
		ids := make([]string, 0, len(members[scope]))
		for _, i := range members[scope] {
			if group := records[i].GroupID; group != "" && !slices.Contains(ids, group) {
				ids = append(ids, group)
			}
		}
		deleted, missing := 0, false
		for _, i := range members[scope] {
			if records[i].Status == StatusDeleted {
				deleted++
			}
			missing = missing || records[i].GroupID == ""
		}
		// 连续删除可能来自多次重建。已经分别编号时无需修复，缺少依据时留给人工核对。
		if !ambiguous[scope] && deleted == len(members[scope]) && !missing {
			continue
		}
		if ambiguous[scope] || (deleted > 0 && len(ids) > 1) || (deleted > 1 && missing) {
			if len(ids) > 1 {
				plan.Conflicts++
			}
			plan.Unresolved++
			continue
		}
		target := ""
		switch len(ids) {
		case 0:
			target = NewGroupID()
		case 1:
			target = ids[0]
		default:
			plan.Conflicts++
			target = activeGroup(records, members[scope])
			if target == "" {
				plan.Unresolved++
				continue
			}
			for _, id := range ids {
				if id != target {
					plan.Remap[id] = target
				}
			}
		}
		for _, i := range members[scope] {
			if records[i].GroupID != target {
				plan.Assign[records[i].ID] = target
			}
		}
	}
	return plan
}

// activeGroup 只有唯一有效记录且其余都是旧版本时才允许合并。
func activeGroup(records []Record, members []int) string {
	target := ""
	for _, i := range members {
		row := records[i]
		if row.Status == StatusSuperseded {
			continue
		}
		if row.Status != StatusActive || row.GroupID == "" || target != "" {
			return ""
		}
		target = row.GroupID
	}
	return target
}
