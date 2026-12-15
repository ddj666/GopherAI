package middleware

import (
	"GopherAI/common/code"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/utils/myjwt"
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// StripQueryToken preserves legacy query authentication without logging the token in request URLs.
func StripQueryToken(c *gin.Context) {
	if c.Request.URL.RawQuery == "" {
		return
	}
	query := c.Request.URL.Query()
	if !query.Has("token") {
		return
	}
	if token := query.Get("token"); token != "" && !strings.HasPrefix(c.GetHeader("Authorization"), "Bearer ") {
		c.Request.Header.Set("Authorization", "Bearer "+token)
	}
	query.Del("token")
	c.Request.URL.RawQuery = query.Encode()
	c.Request.RequestURI = c.Request.URL.RequestURI()
}

func Auth(userExists func(context.Context, string) (bool, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, bearer := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !bearer {
			token = ""
		}
		userName, ok := myjwt.ParseToken(token)
		if !ok {
			var result response.Response
			c.AbortWithStatusJSON(http.StatusUnauthorized, result.CodeOf(code.CodeInvalidToken))
			return
		}

		exists, err := userExists(c.Request.Context(), userName)
		if err != nil {
			var result response.Response
			c.AbortWithStatusJSON(http.StatusInternalServerError, result.CodeOf(code.CodeServerBusy))
			return
		}
		if !exists {
			var result response.Response
			c.AbortWithStatusJSON(http.StatusUnauthorized, result.CodeOf(code.CodeUserNotExist))
			return
		}

		c.Set("userName", userName)
		c.Next()
	}
}
