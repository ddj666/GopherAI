package image

import (
	"GopherAI/common/chatimage"
	"GopherAI/common/code"
	"GopherAI/internal/transport/httpapi/response"
	"GopherAI/model"
	"context"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	save func(context.Context, string, io.Reader) (model.ChatImage, error)
}

func NewHandler(save func(context.Context, string, io.Reader) (model.ChatImage, error)) *Handler {
	return &Handler{save: save}
}

func (h *Handler) UploadChatImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, chatimage.MaxBytes+(64<<10))
	fileHeader, err := c.FormFile("image")
	if form := c.Request.MultipartForm; form != nil {
		defer form.RemoveAll()
	}
	res := new(response.Response)
	if err != nil || fileHeader.Size > chatimage.MaxBytes {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidChatImage))
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	defer file.Close()

	record, err := h.save(c.Request.Context(), c.GetString("userName"), file)
	if errors.Is(err, chatimage.ErrInvalidImage) {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidChatImage))
		return
	}
	if err != nil {
		c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
		return
	}
	c.JSON(http.StatusOK, struct {
		response.Response
		ImageID string `json:"imageId"`
		model.ImageDimensions
	}{Response: res.CodeOf(code.CodeSuccess), ImageID: record.ID, ImageDimensions: record.ImageDimensions})
}

func GetChatImage(c *gin.Context) {
	file, mime, err := chatimage.Open(c.GetString("userName"), c.Param("imageId"))
	if err != nil {
		res := new(response.Response)
		if errors.Is(err, os.ErrNotExist) {
			c.JSON(http.StatusNotFound, res.CodeOf(code.CodeRecordNotFound))
		} else {
			c.JSON(http.StatusInternalServerError, res.CodeOf(code.CodeServerBusy))
		}
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Header("Content-Type", mime)
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, "", info.ModTime(), file)
}
