package image

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/history"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/llm"
	imagetool "GopherAI/internal/tools/image"
	"GopherAI/model"
	eino "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
)

type assets struct{ model.ImageAsset }

func (a *assets) ReadHistoryImage(_ context.Context, user, session, id string, before uint) (uint, error) {
	if user != "fixture" || session != "s" || before <= 2 {
		return 0, mysqlstore.ErrNotFound
	}
	return 2, nil
}
func (a *assets) ReadImageAsset(context.Context, string, string) (model.ImageAsset, error) {
	return a.ImageAsset, nil
}
func (a *assets) SaveImageAsset(_ context.Context, asset model.ImageAsset) error {
	a.ImageAsset = asset
	return nil
}

type capture struct {
	eino.ToolCallingChatModel
	calls int
	t     *testing.T
}

func (m *capture) Generate(_ context.Context, msgs []*schema.Message, opts ...eino.Option) (*schema.Message, error) {
	m.calls++
	p := eino.GetCommonOptions(&eino.Options{}, opts...)
	parts := msgs[0].MultiContent
	if p.MaxTokens == nil || *p.MaxTokens != 512 || len(p.Tools) > 0 || len(parts) != 2 || !strings.HasPrefix(parts[1].ImageURL.URL, "data:image/") {
		m.t.Fatal("image request changed")
	}
	return schema.AssistantMessage("两条线", nil), nil
}
func TestManagedImageReadback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHAT_IMAGE_DIR", dir)
	path := filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte("fixture"))))
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	f, err := os.Create(filepath.Join(path, id))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	base := &capture{t: t}
	provider := llm.NewManagedProvider(llm.ProviderFunc(func(context.Context) (eino.ToolCallingChatModel, error) { return base, nil }), budget.Admit)
	store := &assets{}
	service := NewService(store, imagetool.NewDescriber(provider))
	scope := history.Scope{UserName: "fixture", SessionID: "s", QuestionID: 3}
	for range 2 {
		text, err := service.Describe(t.Context(), scope, id)
		if err != nil || text != "两条线" {
			t.Fatal(err)
		}
	}
	scope.UserName = "other"
	if _, err := service.Describe(t.Context(), scope, id); err == nil || base.calls != 1 || store.UserName != "fixture" || store.ImageID != id || store.TurnID != 2 {
		t.Fatal("image ownership or reuse")
	}
}
