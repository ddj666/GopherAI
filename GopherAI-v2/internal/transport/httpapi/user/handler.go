package user

import (
	"GopherAI/common/code"
	"GopherAI/internal/transport/httpapi/response"
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type LoginResponse struct {
	response.Response
	Token string `json:"token,omitempty"`
}

type Handler struct {
	id    func(context.Context, string) (int64, error)
	login func(context.Context, string, string) (string, code.Code)
}

func NewHandler(id func(context.Context, string) (int64, error), login func(context.Context, string, string) (string, code.Code)) *Handler {
	return &Handler{id: id, login: login}
}

func (h *Handler) Me(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := h.id(c.Request.Context(), c.GetString("userName"))
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status_msg": "暂时无法确认账号。"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "userId": strconv.FormatInt(id, 10)})
}

func (h *Handler) Login(c *gin.Context) {

	req := new(LoginRequest)
	res := new(LoginResponse)
	if err := c.ShouldBindJSON(req); err != nil {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
		return
	}

	token, code_ := h.login(c.Request.Context(), req.Username, req.Password)
	if code_ != code.CodeSuccess {
		c.JSON(http.StatusOK, res.CodeOf(code_))
		return
	}

	res.Success()
	res.Token = token
	c.JSON(http.StatusOK, res)

}
