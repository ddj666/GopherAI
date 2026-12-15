package evaluation

import (
	chatapp "GopherAI/internal/application/chat"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (r *runner) seedHistory(ctx context.Context, setup string) (string, error) {
	conversation := model.Session{ID: uuid.NewString(), UserName: r.account, Title: "固定记忆验收"}
	first := map[string]string{
		"short":    "请按顺序列出两个缓存设计要点。",
		"topics":   "我们决定项目代号为青竹-832。",
		"frontend": "前端决定使用 Vue。",
		"database": "主数据库选择 MySQL。",
		"old":      "本次项目正式决定使用 MySQL 作为主数据库。",
		"updated":  "当前活动预算定为 3000 元。",
		"expand":   "我确定这次内部活动的代号是青枝-4729。",
	}[setup]
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&conversation).Error; err != nil {
			return err
		}
		rounds := 29
		switch setup {
		case "short", "database":
			rounds = 1
		case "frontend":
			rounds = 2
		case "deleted", "empty":
			rounds = 0
		}
		for i := 1; i <= rounds; i++ {
			question := fmt.Sprintf("这是第 %d 项签到准备记录。", i)
			switch {
			case i == 1:
				question = first
			case setup == "frontend":
				question = "改用 React，替代之前的前端框架。"
			case setup == "topics":
				question = fmt.Sprintf("第 %d 项：%s", i, []string{"午餐安排", "交通路线", "签到时间", "场地布置"}[i%4])
			case i == 25 && setup == "updated":
				question = "我刚确定预算改为 5000 元。以后都用这个数。"
			}
			user := model.Message{SessionID: conversation.ID, UserName: r.account, Content: question, IsUser: true}
			reply := model.Message{SessionID: conversation.ID, UserName: r.account, Content: "已记录。"}
			if setup == "short" {
				reply.Content = "第一点是缓存容量，第二点是缓存失效。"
			}
			if err := tx.Create(&user).Error; err != nil {
				return err
			}
			if err := tx.Create(&reply).Error; err != nil {
				return err
			}
			turn := model.ChatTurn{SessionID: conversation.ID, UserName: r.account, RequestID: uuid.NewString(),
				UserMessageID: user.ID, ReplyID: &reply.ID, Status: model.ChatCompleted, TrackedDocuments: true}
			if err := tx.Create(&turn).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return conversation.ID, err
}

func (r *runner) uploadImage(ctx context.Context) (string, error) {
	graphic := image.NewRGBA(image.Rect(0, 0, 240, 160))
	draw.Draw(graphic, graphic.Bounds(), image.NewUniform(color.RGBA{20, 75, 220, 255}), image.Point{}, draw.Src)
	yellow := color.RGBA{255, 220, 0, 255}
	for _, center := range []int{65, 175} {
		const radius = 32
		for y := -radius; y <= radius; y++ {
			for x := -radius; x <= radius; x++ {
				if x*x+y*y <= radius*radius {
					graphic.SetRGBA(center+x, 80+y, yellow)
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, graphic); err != nil {
		return "", err
	}
	var result struct{ ImageID string }
	err := r.upload(ctx, "/AI/chat/images", "image", "two-circles.png", buf.Bytes(), &result)
	if err == nil && result.ImageID == "" {
		err = fmt.Errorf("验收图片缺少编号")
	}
	return result.ImageID, err
}

// 只在管理接口创建偏好，聊天原文中不留下偏好内容。
func (r *runner) deletedPreference(ctx context.Context, id string) error {
	store := mysqlstore.NewMemoryStore(r.db)
	item, err := store.Save(ctx, r.account, id, 0, memory.Input{Key: "界面配色", Kind: "preference", Content: "偏好琥珀紫色"})
	if err != nil {
		return err
	}
	return store.Delete(ctx, r.account, id, item.ID)
}

// 旧问题使用已停止的问答和原始 V2 快照，再插入一轮较新的决定。
func (r *runner) retryFixture(ctx context.Context, req *chatapp.AutoRequest) error {
	id, err := r.seedHistory(ctx, "empty")
	if err != nil {
		return err
	}
	req.SessionID, req.Retry, req.ExecutionID = id, true, uuid.NewString()
	store := mysqlstore.NewMemoryStore(r.db)
	entry, err := store.Save(ctx, r.account, id, 0, memory.Input{Key: "项目框架", Kind: "decision", Content: "采用 React"})
	if err != nil {
		return err
	}
	snapshot := memory.Snapshot{Version: memory.SnapshotGroups, Items: []memory.SnapshotItem{{MemoryID: entry.ID, MemoryGroupID: entry.MemoryGroupID, Key: entry.MemoryKey, Kind: entry.Kind, Content: entry.Content}}}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := model.Message{SessionID: id, UserName: r.account, IsUser: true, Content: req.Question}
		if err := tx.Create(&q).Error; err != nil {
			return err
		}
		turn := model.ChatTurn{SessionID: id, UserName: r.account, RequestID: req.RequestID, ExecutionID: uuid.NewString(), UserMessageID: q.ID, Status: model.ChatStopped, DocumentMode: "all", MemorySnapshot: snapshot.Encode(), MemorySnapshotVersion: snapshot.Version}
		if err := tx.Create(&turn).Error; err != nil {
			return err
		}
		newer := model.Message{SessionID: id, UserName: r.account, IsUser: true, Content: "以后框架改为 Vue。"}
		reply := model.Message{SessionID: id, UserName: r.account, Content: "已记录。"}
		if err := tx.Create(&newer).Error; err != nil {
			return err
		}
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
		return tx.Create(&model.ChatTurn{SessionID: id, UserName: r.account, RequestID: uuid.NewString(), ExecutionID: uuid.NewString(), UserMessageID: newer.ID, ReplyID: &reply.ID, Status: model.ChatCompleted, TrackedDocuments: true}).Error
	})
}
