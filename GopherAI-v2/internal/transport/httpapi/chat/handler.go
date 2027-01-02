package chat

import (
	"GopherAI/common/metrics"
	chatapp "GopherAI/internal/application/chat"
	"GopherAI/internal/domain/identity"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/model"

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
	// A lookup can race a POST. Do not reuse a cached 404 or a stale processing state.
	c.Header("Cache-Control", "no-store")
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
	if identity.IsUUID(req.RequestID) {
		requestID = req.RequestID
	}
	requestCtx := c.Request.Context()
	if streaming && requestCtx.Value(http.ServerContextKey) != nil {
		requestCtx = chatapp.WithStreamTransport(requestCtx)
	}
	ctx, meter := metrics.Start(requestCtx, startedAt, requestID, streaming)
	status := model.ChatFailed
	confirmed := false
	events := eventStream{c: c, meter: meter}
	defer func() {
		if c.Request.Context().Err() != nil && events.delivery.TerminalMS == nil {
			if events.delivery.State != "failed" {
				events.delivery.State = "cancelled"
			}
			if !confirmed {
				status = "cancelled"
			}
		}
		if streaming {
			meter.SetDelivery(events.delivery)
		}
		meter.Log(string(status))
	}()
	var start func(chatapp.AutoResult) error
	var delta func(string) error
	var step func(model.ToolStep) error
	var progress func(chatapp.Progress) error
	started := false

	if streaming {
		start = func(result chatapp.AutoResult) error {
			c.Header("Content-Type", "text/event-stream")
			c.Header("Cache-Control", "no-cache")
			c.Header("X-Accel-Buffering", "no")
			started = true
			return events.write("start", result)
		}
		delta = events.delta
		progress = func(value chatapp.Progress) error {
			if value.Plan != nil {
				return events.write(value.Type, value)
			}
			return events.write("progress", value)
		}
		step = func(value model.ToolStep) error {
			return events.write("step", value)
		}
	}
	result, err := h.service.SendAuto(ctx, c.GetString("userName"), chatapp.AutoRequest(req), start, delta, step, progress)
	if err == nil {
		status = result.Status
		confirmed = true
	}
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
	if !started && status == model.ChatCompleted && strings.TrimSpace(result.Content) != "" {
		meter.FirstText()
	}
	if events.err == nil {
		if err := events.writeResult(started, result); err != nil {
			return
		}
	}
}

func (h *Handler) GetExecution(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	r, e := h.service.GetExecution(c.Request.Context(), c.GetString("userName"), c.Param("id"), c.Query("executionId"))
	if e != nil {
		response.ChatError(c, e)
		return
	}
	c.JSON(http.StatusOK, r)
}
