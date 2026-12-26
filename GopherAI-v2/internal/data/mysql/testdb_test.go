package mysql

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"GopherAI/model"

	"github.com/google/uuid"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// messageIDBase 保证测试里的用户消息编号互不重复：chat_turns.user_message_id 是唯一索引。
var messageIDBase = uint32(time.Now().UnixNano() % 1_000_000_000)

// 集成测试只连接显式配置的独立数据库，避免误连开发库。
func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	host := os.Getenv("GOPHERAI_TEST_DB_HOST")
	if host == "" {
		t.Skip("未配置 GOPHERAI_TEST_DB_HOST，跳过集成测试")
	}
	port := envOrDefault("GOPHERAI_TEST_DB_PORT", "3306")
	user := envOrDefault("GOPHERAI_TEST_DB_USER", "root")
	password := os.Getenv("GOPHERAI_TEST_DB_PASSWORD")
	database := envOrDefault("GOPHERAI_TEST_DB_NAME", "gopherai_acc")
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local", user, password, host, port, database)
	db, err := gorm.Open(gormmysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("连接测试数据库失败：%v", err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatalf("获取测试连接池失败：%v", err)
	}
	// 后登记的清理先执行，确保删除测试数据后再释放连接。
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Errorf("关闭测试连接池失败：%v", err)
		}
	})
	if err := db.AutoMigrate(
		new(model.Session),
		new(model.SessionMemory),
		new(model.SessionSummary),
		new(model.ChatTurn), new(model.ExternalMessageReceipt),
		new(model.Message),
		new(model.MemorySnapshotCleanupJob),
	); err != nil {
		t.Fatalf("准备测试表失败：%v", err)
	}
	return db
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// testSession 是集成测试里的账号和会话。
type testSession struct {
	owner   string
	session string
}

// newTestSession 建立独立账号和会话，并在测试结束后清理数据。
func newTestSession(t *testing.T, db *gorm.DB) testSession {
	t.Helper()
	// 账号名受字段长度限制，用测试名的摘要保证唯一且足够短。
	sum := sha256.Sum256([]byte(t.Name()))
	owner := "itest-" + hex.EncodeToString(sum[:])[:12]
	session := uuid.NewString()
	if err := db.Create(&model.Session{ID: session, UserName: owner, Title: "集成测试"}).Error; err != nil {
		t.Fatalf("创建测试会话失败：%v", err)
	}
	t.Cleanup(func() {
		db.Where("user_name = ?", owner).Delete(&model.ChatTurn{})
		db.Where("user_name = ?", owner).Delete(&model.SessionMemory{})
		db.Where("user_name = ?", owner).Delete(&model.MemorySnapshotCleanupJob{})
		db.Where("user_name = ?", owner).Delete(&model.SessionSummary{})
		db.Unscoped().Where("id = ?", session).Delete(&model.Session{})
	})
	return testSession{owner: owner, session: session}
}

// insertMemory 直接写入一条记忆记录，用来构造历史数据。
func insertMemory(t *testing.T, db *gorm.DB, owner, session, key, content, status, group string) model.SessionMemory {
	t.Helper()
	row := model.SessionMemory{
		UserName: owner, SessionID: session, MemoryKey: key, Kind: "decision",
		Content: content, Status: status, MemoryGroupID: group,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("写入测试记忆失败：%v", err)
	}
	return row
}

// insertTurn 写入一条带记忆快照的问答记录。
func insertTurn(t *testing.T, db *gorm.DB, owner, session string, snapshot string, version int) model.ChatTurn {
	t.Helper()
	turn := model.ChatTurn{
		UserName: owner, RequestID: uuid.NewString(), ExecutionID: uuid.NewString(),
		SessionID: session, UserMessageID: uint(atomic.AddUint32(&messageIDBase, 1)),
		Status: model.ChatCompleted, MemorySnapshot: snapshot, MemorySnapshotVersion: version,
	}
	if err := db.Create(&turn).Error; err != nil {
		t.Fatalf("写入测试问答失败：%v", err)
	}
	return turn
}

// insertProcessingTurn 写入一条仍在处理中的问答记录。
func insertProcessingTurn(t *testing.T, db *gorm.DB, owner, session string) model.ChatTurn {
	t.Helper()
	turn := model.ChatTurn{
		UserName: owner, RequestID: uuid.NewString(), ExecutionID: uuid.NewString(),
		SessionID: session, UserMessageID: uint(atomic.AddUint32(&messageIDBase, 1)),
		Status: model.ChatProcessing, MemorySnapshotVersion: -1,
	}
	if err := db.Create(&turn).Error; err != nil {
		t.Fatalf("写入测试问答失败：%v", err)
	}
	if err := claimTurn(db, &turn, "fixture"); err != nil {
		t.Fatal(err)
	}
	return turn
}

// sessionRevision 读取会话当前的记忆版本。
func sessionRevision(t *testing.T, db *gorm.DB, owner, session string) uint64 {
	t.Helper()
	var row model.Session
	if err := db.Select("memory_revision").Where("id = ? AND user_name = ?", session, owner).Take(&row).Error; err != nil {
		t.Fatalf("读取会话记忆版本失败：%v", err)
	}
	return row.MemoryRevision
}
