package session

import (
	"GopherAI/common/code"
	historyapp "GopherAI/internal/application/history"
	sessionapp "GopherAI/internal/application/session"
	"GopherAI/internal/transport/httpapi/response"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	sessions *sessionapp.Service
	history  historyapp.Store
}

func NewHandler(sessions *sessionapp.Service, history historyapp.Store) *Handler {
	return &Handler{sessions: sessions, history: history}
}

func (h *Handler) GetUserSessionsByUserName(c *gin.Context) {
	var before *string
	if values, present := c.GetQueryArray("before"); present {
		if len(values) != 1 {
			response.ChatError(c, sessionapp.ErrInvalidSessionCursor)
			return
		}
		before = &values[0]
	}
	page, err := h.sessions.ListSavedSessions(c.Request.Context(), c.GetString("userName"), before)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "sessions": page.Sessions, "nextBefore": page.NextBefore})
}

func (h *Handler) SearchHistory(c *gin.Context) {
	limit := 20
	if value, supplied := c.GetQuery("limit"); supplied {
		var err error
		limit, err = strconv.Atoi(value)
		if err != nil {
			response.ChatError(c, historyapp.ErrInvalidHistorySearch)
			return
		}
	}
	page, err := h.history.SearchHistory(c.Request.Context(), c.GetString("userName"), c.Query("q"), c.Query("before"), limit)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "items": page.Items, "nextBefore": page.NextBefore})
}

func (h *Handler) GetSavedHistory(c *gin.Context) {
	q := c.Request.URL.Query()
	check := q.Has("checkVersion")
	if check && (len(q["checkVersion"]) != 1 || q.Get("checkVersion") != "1" ||
		len(q["since"]) != 1 || len(q["firstTurn"]) != 1 || len(q["lastTurn"]) != 1) {
		response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
		return
	}
	around, aroundGiven := c.GetQueryArray("around")
	after, afterGiven := c.GetQueryArray("after")
	if aroundGiven || afterGiven {
		if (aroundGiven && afterGiven) || c.Request.URL.Query().Has("before") || c.Request.URL.Query().Has("since") ||
			c.Request.URL.Query().Has("firstTurn") || c.Request.URL.Query().Has("lastTurn") {
			response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
			return
		}
		var target uint
		var cursor string
		if aroundGiven {
			if len(around) != 1 {
				response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
				return
			}
			id, err := strconv.ParseUint(around[0], 10, strconv.IntSize)
			if err != nil || id == 0 {
				response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
				return
			}
			target = uint(id)
		} else {
			if len(after) != 1 || after[0] == "" {
				response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
				return
			}
			cursor = after[0]
		}
		page, err := h.history.SavedHistoryWindow(c.Request.Context(), c.GetString("userName"), c.Param("id"), target, cursor)
		writeHistoryPage(c, page, err)
		return
	}
	var before *string
	if values, present := c.GetQueryArray("before"); present {
		if len(values) != 1 {
			response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
			return
		}
		before = &values[0]
	}
	var refresh *historyapp.HistoryRefresh
	if since, present := c.GetQuery("since"); present {
		version, versionErr := strconv.ParseUint(since, 10, 64)
		first, firstErr := strconv.ParseUint(c.Query("firstTurn"), 10, strconv.IntSize)
		last, lastErr := strconv.ParseUint(c.Query("lastTurn"), 10, strconv.IntSize)
		if before != nil || versionErr != nil || firstErr != nil || lastErr != nil || first == 0 || last < first {
			response.ChatError(c, historyapp.ErrInvalidHistoryCursor)
			return
		}
		refresh = &historyapp.HistoryRefresh{CheckVersion: check, Since: version, FirstTurn: uint(first), LastTurn: uint(last)}
	}
	page, err := h.history.SavedHistory(c.Request.Context(), c.GetString("userName"), c.Param("id"), before, refresh)
	writeHistoryPage(c, page, err)
}

func writeHistoryPage(c *gin.Context, page historyapp.HistoryPage, err error) {
	if err != nil {
		response.ChatError(c, err)
		return
	}
	if page.Unchanged {
		c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "unchanged": true, "historyVersion": page.HistoryVersion})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status_code": code.CodeSuccess, "history": page.History, "nextBefore": page.NextBefore,
		"nextAfter": page.NextAfter, "targetMessageId": page.TargetMessageID,
		"total": page.Total, "totalPages": page.TotalPages,
		"historyVersion": page.HistoryVersion, "changed": page.Changed, "changesOverflow": page.ChangesOverflow,
	})
}

func (h *Handler) GetDocumentScope(c *gin.Context) {
	scope, err := h.sessions.GetDocumentScope(c.Request.Context(), c.GetString("userName"), c.Param("id"))
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, scope)
}

func (h *Handler) SaveDocumentScope(c *gin.Context) {
	var req sessionapp.DocumentScopeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ChatError(c, sessionapp.ErrInvalidDocumentScope)
		return
	}
	scope, err := h.sessions.SaveDocumentScope(c.Request.Context(), c.GetString("userName"), c.Param("id"), req)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, scope)
}

func (h *Handler) RenameSession(c *gin.Context) {
	var req struct {
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ChatError(c, sessionapp.ErrInvalidSessionTitle)
		return
	}
	info, err := h.sessions.RenameSession(c.Request.Context(), c.GetString("userName"), c.Param("id"), req.Title)
	if err != nil {
		response.ChatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status_code": code.CodeSuccess, "session": info})
}
