package memory

import "testing"

// M20：同一生命周期里已经存在编号时，迁移必须复用它，
// 缺失编号的历史版本补到同一个编号下。
func TestAssignGroupsReusesLifecycleNumber(t *testing.T) {
	records := []Record{
		{ID: 1, GroupID: "g1", Status: StatusSuperseded},
		{ID: 2, Status: StatusSuperseded},
		{ID: 3, Status: StatusActive},
	}
	planned := AssignGroups(records)
	for i, record := range planned {
		if record.GroupID != "g1" {
			t.Fatalf("记录 %d 的编号 = %q, want g1", record.ID, record.GroupID)
		}
		if records[i].GroupID != "" && record.GroupID != records[i].GroupID {
			t.Fatalf("记录 %d 的编号被改写：%q → %q", record.ID, records[i].GroupID, record.GroupID)
		}
	}
}

// M20：删除之后重新出现的同名事项属于新的生命周期，必须使用新编号。
func TestAssignGroupsStartsNewNumberAfterDelete(t *testing.T) {
	records := []Record{
		{ID: 1, Status: StatusActive},
		{ID: 2, Status: StatusDeleted},
		{ID: 3, Status: StatusActive},
	}
	planned := AssignGroups(records)
	if planned[0].GroupID == "" || planned[1].GroupID != planned[0].GroupID {
		t.Fatalf("删除前的记录没有归入同一编号：%#v", planned)
	}
	if planned[2].GroupID == planned[0].GroupID {
		t.Fatalf("删除后重建的事项复用了旧编号：%q", planned[2].GroupID)
	}
}

// 连续的删除记录来自同一次删除，不能按每一行切分生命周期。
func TestLifecyclesKeepsDeletedRunTogether(t *testing.T) {
	records := []Record{
		{ID: 1, Status: StatusActive},
		{ID: 2, Status: StatusDeleted},
		{ID: 3, Status: StatusDeleted},
		{ID: 4, Status: StatusActive},
		{ID: 5, Status: StatusActive},
	}
	got := Lifecycles(records)
	want := []int{0, 0, 0, 1, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("记录 %d 的生命周期 = %d, want %d", records[i].ID, got[i], want[i])
		}
	}
}

// M24：同一生命周期出现多个编号时，保留当前有效记录的编号，其余历史版本归到该编号，
// 并给出需要同步改写的快照映射。
func TestPlanGroupsRepairsConflictingNumbers(t *testing.T) {
	records := []Record{
		{ID: 1, GroupID: "g1", Status: StatusSuperseded},
		{ID: 2, GroupID: "g2", Status: StatusActive},
	}
	plan := PlanGroups(records)
	if plan.Conflicts != 1 {
		t.Fatalf("编号冲突数 = %d, want 1", plan.Conflicts)
	}
	if plan.Assign[1] != "g2" {
		t.Fatalf("历史版本的编号 = %q, want g2", plan.Assign[1])
	}
	if plan.Remap["g1"] != "g2" {
		t.Fatalf("快照改写映射 = %#v, want g1→g2", plan.Remap)
	}
}

// 同一个编号跨越了删除边界时无法判断快照属于哪一次事项，保留原样并记录异常。
func TestPlanGroupsKeepsAmbiguousNumber(t *testing.T) {
	records := []Record{
		{ID: 1, GroupID: "g1", Status: StatusDeleted},
		{ID: 2, GroupID: "g1", Status: StatusActive},
	}
	plan := PlanGroups(records)
	if plan.Unresolved != 2 {
		t.Fatalf("无法判断的事项数 = %d, want 2", plan.Unresolved)
	}
	if len(plan.Assign) != 0 || len(plan.Remap) != 0 {
		t.Fatalf("不应自动合并：assign=%#v remap=%#v", plan.Assign, plan.Remap)
	}
}

// 缺少编号的记录补齐后不再算作缺失。
func TestPlanGroupsAssignsMissingNumbers(t *testing.T) {
	records := []Record{
		{ID: 1, Status: StatusActive},
		{ID: 2, Status: StatusSuperseded},
	}
	plan := PlanGroups(records)
	if plan.Missing != 2 {
		t.Fatalf("缺失编号数 = %d, want 2", plan.Missing)
	}
	if plan.Assign[1] == "" || plan.Assign[1] != plan.Assign[2] {
		t.Fatalf("补齐结果 = %#v", plan.Assign)
	}
}

func TestIndependentDeletedGroups(t *testing.T) {
	rows := []Record{{1, "A", StatusDeleted}, {2, "B", StatusDeleted}}
	plan := PlanGroups(rows)
	if len(plan.Assign)+len(plan.Remap)+plan.Unresolved != 0 {
		t.Fatal(plan)
	}
	rows = append(rows, Record{3, "", StatusDeleted})
	plan = PlanGroups(rows)
	if plan.Unresolved != 1 || len(plan.Assign)+len(plan.Remap) != 0 || AssignGroups(rows)[2].GroupID != "" {
		t.Fatal(plan)
	}
}
