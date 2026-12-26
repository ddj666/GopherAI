package httpapi

import (
	"GopherAI/common/code"
	"GopherAI/config"
	"GopherAI/internal/transport/httpapi/chat"
	"GopherAI/internal/transport/httpapi/middleware"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/utils/myjwt"
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestProtectedRoutesRejectExpiredCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	const fixtureConfig = "[jwtConfig]\nkey = 'local-auth-test-only'\nexpire_duration = -1\n"
	if err := os.WriteFile("config/config.toml", []byte(fixtureConfig), 0600); err != nil {
		t.Fatal(err)
	}
	conf := config.GetConfig()
	previousExpiry := conf.ExpireDuration
	t.Cleanup(func() { conf.ExpireDuration = previousExpiry })
	conf.ExpireDuration = -1
	const username = "auth-fixture"
	expiredToken, err := myjwt.GenerateToken(1, username)
	if err != nil {
		t.Fatal(err)
	}
	conf.ExpireDuration = 1
	validToken, err := myjwt.GenerateToken(1, username)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	previousWriter := gin.DefaultWriter
	previousLogWriter := log.Writer()
	gin.DefaultWriter = &logs
	log.SetOutput(&logs)
	t.Cleanup(func() {
		gin.DefaultWriter = previousWriter
		log.SetOutput(previousLogWriter)
	})
	exists := func(context.Context, string) (bool, error) { return true, nil }
	router := NewRouter(Handlers{Chat: chat.NewHandler(nil), UserExists: exists})
	router.GET("/auth-check", middleware.Auth(exists), func(c *gin.Context) {
		if c.GetString("userName") != username || c.Query("token") != "" || c.Query("view") != "list" {
			c.Status(http.StatusBadRequest)
			return
		}
		c.Status(http.StatusNoContent)
	})
	for _, check := range []struct {
		name, method, path, bearer string
	}{
		{"missing", http.MethodGet, "/api/v1/AI/chat/sessions", ""},
		{"owner", http.MethodGet, "/api/v1/user/me", ""},
		{"progress", http.MethodGet, "/api/v1/AI/chat/requests/id/progress", ""},
		{"source", http.MethodGet, "/api/v1/file/documents/1/sections/1/context", ""},
		{"expired ordinary", http.MethodPost, "/api/v1/AI/chat/auto", expiredToken},
		{"expired streaming", http.MethodPost, "/api/v1/AI/chat/auto/stream", expiredToken},
		{"invalid format", http.MethodGet, "/api/v1/AI/chat/sessions", "invalid-test-token"},
	} {
		t.Run(check.name, func(t *testing.T) {
			req := httptest.NewRequest(check.method, check.path, nil)
			if check.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+check.bearer)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("got HTTP %d, want 401", recorder.Code)
			}
			var result response.Response
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || result.StatusCode != code.CodeInvalidToken {
				t.Fatalf("got status code %d, want %d (decode error: %v)", result.StatusCode, code.CodeInvalidToken, err)
			}
		})
	}
	legacy := httptest.NewRequest(http.MethodGet, "/auth-check?view=list&token="+url.QueryEscape(validToken), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, legacy)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("legacy query authentication returned HTTP %d, want 204", recorder.Code)
	}
	if !strings.Contains(logs.String(), "/auth-check?view=list") || strings.Contains(logs.String(), validToken) || strings.Contains(logs.String(), expiredToken) {
		t.Fatal("request log should preserve the view query but omit credentials")
	}
}
