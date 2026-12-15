package middleware

import (
	"GopherAI/common/code"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/utils/myjwt"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAuthRejectsDeletedAccount(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	const fixture = "[jwtConfig]\nkey = 'local-jwt-test-only'\nexpire_duration = 1\n"
	if err := os.WriteFile("config/config.toml", []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	token, err := myjwt.GenerateToken(1, "gone-account")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		exists     bool
		lookupErr  error
		wantStatus int
		wantCode   code.Code
	}{
		{"deleted account", false, nil, http.StatusUnauthorized, code.CodeUserNotExist},
		{"lookup failure", false, errors.New("db down"), http.StatusInternalServerError, code.CodeServerBusy},
		{"alive account", true, nil, http.StatusOK, 0},
	}

	gin.SetMode(gin.TestMode)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			userExists := func(context.Context, string) (bool, error) { return testCase.exists, testCase.lookupErr }
			router := gin.New()
			router.Use(Auth(userExists))
			router.GET("/check", func(c *gin.Context) {
				c.String(http.StatusOK, c.GetString("userName"))
			})

			request := httptest.NewRequest(http.MethodGet, "/check", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("got HTTP %d, want %d", recorder.Code, testCase.wantStatus)
			}
			if testCase.wantStatus == http.StatusOK {
				if recorder.Body.String() != "gone-account" {
					t.Fatalf("userName = %q, want gone-account", recorder.Body.String())
				}
				return
			}
			var result response.Response
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if result.StatusCode != testCase.wantCode {
				t.Fatalf("status code = %d, want %d", result.StatusCode, testCase.wantCode)
			}
		})
	}
}
