package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"errors"
	"github.com/google/uuid"
	"testing"
)

func TestV233AccountLimit(t *testing.T) {
	db := openTestDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.Document{}, &model.SessionDocument{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: uuid.NewString()}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, v := range []any{&model.ChatTurn{}, &model.Message{}, &model.Session{}} {
			db.Unscoped().Where("user_name=?", user.Username).Delete(v)
		}
		db.Unscoped().Delete(&user)
	})
	type result struct {
		turn model.ChatTurn
		err  error
	}
	results := make(chan result, 8)
	send := func(id string) {
		store := NewLimitedChatStore(db, 3)
		turn, _, _, e := store.PrepareTurn(t.Context(), user.Username, PrepareTurnInput{Question: "parallel", RequestID: id, ExecutionID: uuid.NewString()}, &PreparedTurn{}, nil)
		results <- result{turn, e}
	}
	for i := 0; i < 8; i++ {
		go send(uuid.NewString())
	}
	var kept []model.ChatTurn
	for i := 0; i < 8; i++ {
		r := <-results
		if r.err == nil {
			kept = append(kept, r.turn)
		} else if !errors.Is(r.err, chat.ErrAccountBusy) {
			t.Error(r.err)
		}
	}
	if len(kept) != 3 {
		t.Fatalf("admitted %d", len(kept))
	}
	send(kept[0].RequestID)
	if r := <-results; r.err != nil || r.turn.SessionID != kept[0].SessionID {
		t.Fatal("duplicate at limit", r.err)
	}
	for _, v := range []any{&model.ChatTurn{}, &model.Message{}, &model.Session{}} {
		var n int64
		if err := db.Unscoped().Model(v).Where("user_name=?", user.Username).Count(&n).Error; err != nil || n != 3 {
			t.Fatalf("%T %d %v", v, n, err)
		}
	}
	expire232(t, db, &kept[0])
	send(uuid.NewString())
	if r := <-results; r.err != nil {
		t.Fatal(r.err)
	}
}
