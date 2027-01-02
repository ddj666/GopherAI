package document

import (
	"GopherAI/common/code"
	documentapp "GopherAI/internal/application/document"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct{ service *documentapp.Service }

func NewHandler(service *documentapp.Service) *Handler { return &Handler{service: service} }

func (h *Handler) Context(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	doc, ok := documentapp.ParseID(c.Param("id"))
	section, valid := documentapp.ParseID(c.Param("sectionId"))
	radius, err := strconv.Atoi(c.DefaultQuery("radius", "1"))
	if !ok || !valid || err != nil || radius < 0 || radius > 2 {
		c.JSON(http.StatusBadRequest, gin.H{"status_msg": "原文位置或范围无效。"})
		return
	}
	name, sections, err := h.service.SectionContext(c.Request.Context(), c.GetString("userName"), doc, section, radius)
	writeResult(c, http.StatusOK, gin.H{"documentId": strconv.FormatUint(uint64(doc), 10), "targetSectionId": strconv.FormatUint(uint64(section), 10), "fileName": name, "sections": sections}, err)
}

func (h *Handler) List(c *gin.Context) {
	docs, err := h.service.List(c.Request.Context(), c.GetString("userName"))
	writeResult(c, http.StatusOK, gin.H{"documents": docs}, err)
}

func (h *Handler) Get(c *gin.Context) {
	id, ok := documentapp.ParseID(c.Param("id"))
	if !ok {
		writeResult(c, 0, nil, gorm.ErrRecordNotFound)
		return
	}
	doc, content, err := h.service.Get(c.Request.Context(), c.GetString("userName"), id)
	writeResult(c, http.StatusOK, gin.H{"document": doc, "content": content}, err)
}

func (h *Handler) Delete(c *gin.Context) {
	id, ok := documentapp.ParseID(c.Param("id"))
	if !ok {
		writeResult(c, 0, nil, gorm.ErrRecordNotFound)
		return
	}
	err := h.service.Delete(c.Request.Context(), c.GetString("userName"), id)
	writeResult(c, http.StatusOK, gin.H{}, err)
}

func (h *Handler) Upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, documentapp.MaxBytes+(64<<10))
	header, err := c.FormFile("file")
	if form := c.Request.MultipartForm; form != nil {
		defer form.RemoveAll()
	}
	var sizeError *http.MaxBytesError
	if errors.As(err, &sizeError) || (err == nil && header.Size > documentapp.MaxBytes) {
		writeResult(c, 0, nil, documentapp.ErrTooLarge)
		return
	}
	if err != nil {
		writeResult(c, 0, nil, documentapp.ErrInvalidDocument)
		return
	}
	source, err := header.Open()
	if err != nil {
		writeResult(c, 0, nil, err)
		return
	}
	defer source.Close()
	doc, err := h.service.Upload(c.Request.Context(), c.GetString("userName"), header.Filename, source)
	writeResult(c, http.StatusCreated, gin.H{"document": doc}, err)
}

func writeResult(c *gin.Context, successStatus int, payload gin.H, err error) {
	switch {
	case err == nil:
		payload["status_code"] = code.CodeSuccess
		c.JSON(successStatus, payload)
	case errors.Is(err, documentapp.ErrTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"status_msg": err.Error()})
	case errors.Is(err, documentapp.ErrInvalidDocument):
		c.JSON(http.StatusBadRequest, gin.H{"status_msg": err.Error()})
	case errors.Is(err, documentapp.ErrNotRetryable), errors.Is(err, documentapp.ErrLibraryFull):
		c.JSON(http.StatusConflict, gin.H{"status_msg": err.Error()})
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, gin.H{"status_msg": "找不到该资料。"})
	default:
		log.Printf("document request failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"status_msg": "暂时无法处理文档，请重试。"})
	}
}

func (h *Handler) Reindex(c *gin.Context) {
	id, ok := documentapp.ParseID(c.Param("id"))
	if !ok {
		writeResult(c, 0, nil, gorm.ErrRecordNotFound)
		return
	}
	err := h.service.Reindex(c.Request.Context(), c.GetString("userName"), id)
	writeResult(c, http.StatusAccepted, gin.H{}, err)
}
