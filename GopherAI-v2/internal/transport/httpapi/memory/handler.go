package memory

import (
	"GopherAI/common/code"
	memory "GopherAI/internal/application/memory"
	"GopherAI/internal/transport/httpapi/response"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *memory.Service }

func NewHandler(service *memory.Service) *Handler { return &Handler{service: service} }

func (h *Handler) ListMemories(c *gin.Context) {
	items, err := h.service.ListMemories(c.Request.Context(), c.GetString("userName"), c.Param("id"))
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "memories": items})
}

func (h *Handler) SaveMemory(c *gin.Context) {
	var id uint
	if c.Request.Method == http.MethodPatch {
		var ok bool
		id, ok = memoryID(c)
		if !ok {
			return
		}
	}
	var input memory.MemoryInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ChatError(c, memory.ErrInvalidMemory)
		return
	}
	item, err := h.service.SaveMemory(c.Request.Context(), c.GetString("userName"), c.Param("id"), id, input)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	c.JSON(status, gin.H{"status_code": code.CodeSuccess, "memory": item})
}

func (h *Handler) DeleteMemory(c *gin.Context) {
	id, ok := memoryID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteMemory(c.Request.Context(), c.GetString("userName"), c.Param("id"), id); err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess})
}

func memoryID(c *gin.Context) (uint, bool) {
	value, err := strconv.ParseUint(c.Param("memoryId"), 10, strconv.IntSize)
	if err != nil || value == 0 {
		response.ChatError(c, memory.ErrInvalidMemory)
		return 0, false
	}
	return uint(value), true
}
