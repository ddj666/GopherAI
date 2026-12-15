// memory-migrate 是历史记忆逻辑编号的维护入口。
// 复用应用配置里的数据库连接，不在命令行传递数据库密码；正式批量修复前应暂停写入
// 或使用维护窗口，避免多个实例同时修改同一批历史数据。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"GopherAI/common/mysql"
	"GopherAI/config"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/model"
)

func main() {
	check := flag.Bool("check", false, "只检查需要补齐或修复的逻辑编号")
	apply := flag.Bool("apply", false, "执行编号迁移和修复")
	verify := flag.Bool("verify", false, "复核迁移结果，仍有问题时返回非零退出码")
	flag.Parse()

	modes := 0
	for _, enabled := range []bool{*check, *apply, *verify} {
		if enabled {
			modes++
		}
	}
	if modes != 1 {
		fmt.Fprintln(os.Stderr, "请指定 --check、--apply 或 --verify 其中一个。")
		os.Exit(2)
	}

	if err := config.InitConfig(); err != nil {
		log.Fatal(err)
	}
	db, err := mysql.Open()
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()
	if !db.Migrator().HasColumn(&model.SessionMemory{}, "memory_group_id") {
		log.Fatal("session_memories 缺少 memory_group_id 字段，请先启动一次应用完成结构升级。")
	}

	ctx := context.Background()
	if *apply {
		report, err := mysqlstore.RepairMemoryGroups(ctx, db)
		if err != nil {
			log.Fatal(err)
		}
		printReport("修复完成", report)
		return
	}
	report, err := mysqlstore.CheckMemoryGroups(ctx, db)
	if err != nil {
		log.Fatal(err)
	}
	printReport("检查结果", report)
	if *verify && (report.MissingRecords > 0 || report.ConflictGroups > 0 || report.Unresolved > 0) {
		os.Exit(1)
	}
}

func printReport(title string, report mysqlstore.MemoryGroupReport) {
	fmt.Printf("%s：扫描会话 %d 个，需要整理 %d 个，缺少编号 %d 条，编号冲突 %d 组，"+
		"需改写快照 %d 条，本次改写编号 %d 个，无法自动判断 %d 组\n",
		title, report.Sessions, report.PendingSessions, report.MissingRecords,
		report.ConflictGroups, report.SnapshotRows, report.RemappedGroups, report.Unresolved)
}
