package chat

import (
	"GopherAI/common/metrics"
	chatapp "GopherAI/internal/application/chat"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/model"
	"GopherAI/utils"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *chatapp.Service
}

func NewHandler(service *chatapp.Service) *Handler {
	return &Handler{service: service}
}
func (h *Handler) GetProgress(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	since, err := strconv.ParseUint(c.DefaultQuery("since", "0"), 10, 64)
	if err != nil {
		response.ChatError(c, chatapp.ErrInvalidAutoRequest)
		return
	}
	result, err := h.service.GetProgress(c.Request.Context(), c.GetString("userName"), c.Param("id"), c.Query("executionId"), since)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	res := struct {
		response.Response
		chatapp.ProgressResult
	}{ProgressResult: result}
	res.Success()
	c.JSON(http.StatusOK, res)
}

func (h *Handler) GetAutoResult(c *gin.Context) {
	result, err := h.service.GetAutoResult(c.Request.Context(), c.GetString("userName"), c.Param("id"))
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) StopAuto(c *gin.Context) {
	var request stopRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.ChatError(c, chatapp.ErrInvalidAutoRequest)
		return
	}
	result, err := h.service.StopAuto(c.Request.Context(), c.GetString("userName"), c.Param("id"), request.ExecutionID)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) SendAuto(c *gin.Context) {
	h.sendAuto(c, false)
}

func (h *Handler) StreamAuto(c *gin.Context) {
	h.sendAuto(c, true)
}

func (h *Handler) sendAuto(c *gin.Context, streaming bool) {
	startedAt := time.Now()
	var req sendRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ChatError(c, chatapp.ErrInvalidAutoRequest)
		return
	}
	requestID := ""
	if utils.IsUUID(req.RequestID) {
		requestID = req.RequestID
	}
	ctx, meter := metrics.Start(c.Request.Context(), startedAt, requestID, streaming)
	status := model.ChatFailed
	defer func() {
		if c.Request.Context().Err() != nil {
			status = "cancelled"
		}
		meter.Log(string(status))
	}()
	var start func(chatapp.AutoResult) error
	var delta func(string) error
	var step func(model.ToolStep) error
	var progress func(chatapp.Progress) error
	started := false
	deltaCount := 0
	if streaming {
		start = func(result chatapp.AutoResult) error {
			c.Header("Content-Type", "text/event-stream")
			c.Header("Cache-Control", "no-cache")
			c.Header("X-Accel-Buffering", "no")
			started = true
			return writeAutoEvent(c, "start", result)
		}
		delta = func(text string) error {
			deltaCount++
			err := writeAutoEvent(c, "delta", gin.H{"content": text, "sequence": deltaCount})
			if err == nil && strings.TrimSpace(text) != "" {
				meter.FirstText()
			}
			return err
		}
		progress = func(value chatapp.Progress) error {
			if value.Plan != nil {
				return writeAutoEvent(c, value.Type, value)
			}
			return writeAutoEvent(c, "progress", value)
		}
		step = func(value model.ToolStep) error {
			return writeAutoEvent(c, "step", value)
		}
	}
	result, err := h.service.SendAuto(ctx, c.GetString("userName"), chatapp.AutoRequest(req), start, delta, step, progress)
	if c.Request.Context().Err() != nil {
		return
	}
	if err != nil {
		// Once the stream is open an unconfirmed commit is an interrupted stream.
		if !started {
			response.ChatError(c, err)
		}
		return
	}
	status = result.Status
	if !started && status == model.ChatCompleted && strings.TrimSpace(result.Content) != "" {
		meter.FirstText()
	}
	writeResult(c, started, result, deltaCount)
}
