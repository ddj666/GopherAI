package mysql

import (
	"GopherAI/model"
	"testing"
)

func TestV232Migration(t *testing.T) {
	db := openTestDB(t)
	if e := db.AutoMigrate(&model.ChatTurn{}, &model.ExternalMessageReceipt{}); e != nil {
		t.Fatal(e)
	}
	m := db.Migrator()
	for _, field := range []string{"WorkerID", "LeaseToken", "HeartbeatAt", "LeaseUntil", "StopRequestedAt", "ErrorCode"} {
		if !m.HasColumn(&model.ChatTurn{}, field) {
			t.Fatal(field)
		}
	}
	if !m.HasIndex(&model.ChatTurn{}, "idx_chat_turn_lease") || !m.HasIndex(&model.ExternalMessageReceipt{}, "uk_external_event") {
		t.Fatal("missing indexes")
	}
}
