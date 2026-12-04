package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"enterprise-system/internal/common/apperror"
	"enterprise-system/internal/delivery/http/dto"
	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	notificationsinfra "enterprise-system/internal/infrastructure/notifications"
	"enterprise-system/internal/usecase"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type NotificationUseCase interface {
	ListNotifications(ctx context.Context, tenantID, userID uuid.UUID, limit, offset int) (*usecase.NotificationListResult, error)
	MarkNotificationRead(ctx context.Context, tenantID, userID, notificationID uuid.UUID) error
}

type NotificationStream interface {
	Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error)
}

type NotificationHandler struct {
	uc     NotificationUseCase
	stream NotificationStream
}

func NewNotificationHandler(uc NotificationUseCase, stream NotificationStream) *NotificationHandler {
	return &NotificationHandler{uc: uc, stream: stream}
}

func (h *NotificationHandler) session(c *gin.Context) (enttenant.SessionContext, bool) {
	sc, ok := enttenant.SessionContextFrom(c.Request.Context())
	if !ok || sc.TenantID == uuid.Nil || sc.UserID == uuid.Nil {
		c.Error(unauthorizedError(ErrUnauthorized))
		return enttenant.SessionContext{}, false
	}
	return sc, true
}

// Stream godoc
// @Summary      Stream in-app notifications
// @Description  Opens an SSE connection for the authenticated user's tenant. Events targeted at another user are filtered out.
// @Tags         Notifications
// @Produce      text/event-stream
// @Security     BearerAuth
// @Success      200 {string} string "SSE stream"
// @Failure      401 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /notifications/stream [get]
func (h *NotificationHandler) Stream(c *gin.Context) {
	sc, ok := h.session(c)
	if !ok {
		return
	}
	if h.stream == nil {
		c.Error(apperror.NewInternal(fmt.Errorf("notification stream is not configured")))
		return
	}

	ctx := c.Request.Context()
	messages, closeStream, err := h.stream.Subscribe(ctx, notificationsinfra.NotificationChannel(sc.TenantID))
	if err != nil {
		c.Error(apperror.NewInternal(fmt.Errorf("subscribe to notifications: %w", err)))
		return
	}
	defer closeStream()

	applySSECORS(c)
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	if _, err := fmt.Fprint(c.Writer, ": connected\n\n"); err != nil {
		return
	}
	c.Writer.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case payload, ok := <-messages:
			if !ok {
				return
			}
			if !notificationVisibleTo(payload, sc.UserID) {
				continue
			}
			if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", payload); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}

// applySSECORS re-applies the validated origin CORS headers immediately
// before the stream starts. Some proxies/frameworks rewrite headers on the
// first flush, so this is a belt-and-suspenders measure for SSE.
func applySSECORS(c *gin.Context) {
	origin := strings.TrimSpace(CORSAllowedOrigin(c))
	if origin == "" {
		return
	}
	c.Header("Access-Control-Allow-Origin", origin)
	if origin != "*" {
		c.Header("Access-Control-Allow-Credentials", "true")
	}
	c.Header("Access-Control-Allow-Headers", corsAllowHeaders)
	c.Header("Access-Control-Expose-Headers", "Retry-After")
	c.Writer.Header().Add("Vary", "Origin")
}

func notificationVisibleTo(payload []byte, userID uuid.UUID) bool {
	var event domain.NotificationPayload
	if err := json.Unmarshal(payload, &event); err != nil {
		return false
	}
	if event.UserID == nil {
		return true
	}
	return *event.UserID == userID
}

// List godoc
// @Summary      List the current user's notifications
// @Description  Returns tenant-wide and user-targeted notifications with the current user's read state.
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        limit query int false "Page size (default 20, max 100)"
// @Param        offset query int false "Page offset"
// @Success      200 {object} dto.NotificationListEnvelope
// @Failure      400 {object} dto.ErrorResponse
// @Failure      401 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /notifications [get]
func (h *NotificationHandler) List(c *gin.Context) {
	sc, ok := h.session(c)
	if !ok {
		return
	}
	limit, err := parseNonNegativeQuery(c, "limit", 0)
	if err != nil {
		c.Error(err)
		return
	}
	offset, err := parseNonNegativeQuery(c, "offset", 0)
	if err != nil {
		c.Error(err)
		return
	}

	result, err := h.uc.ListNotifications(c.Request.Context(), sc.TenantID, sc.UserID, limit, offset)
	if err != nil {
		c.Error(err)
		return
	}
	response := make([]dto.NotificationResponse, 0, len(result.Notifications))
	for _, notification := range result.Notifications {
		response = append(response, newNotificationResponse(notification))
	}
	c.JSON(http.StatusOK, dto.NotificationListEnvelope{
		Data: response,
		Meta: dto.NotificationListMeta{Limit: result.Limit, Offset: result.Offset, Total: result.Total},
	})
}

func parseNonNegativeQuery(c *gin.Context, name string, fallback int) (int, error) {
	raw := c.Query(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, apperror.NewValidation("invalid_pagination", name+" must be a non-negative integer", err)
	}
	return value, nil
}

// MarkRead godoc
// @Summary      Mark a notification as read
// @Description  Marks a notification as read for the authenticated user.
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Notification UUID"
// @Success      204
// @Failure      400 {object} dto.ErrorResponse
// @Failure      401 {object} dto.ErrorResponse
// @Failure      404 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /notifications/{id}/read [put]
func (h *NotificationHandler) MarkRead(c *gin.Context) {
	sc, ok := h.session(c)
	if !ok {
		return
	}
	notificationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.Error(apperror.NewValidation("invalid_notification_id", "invalid notification id", err))
		return
	}
	if err := h.uc.MarkNotificationRead(c.Request.Context(), sc.TenantID, sc.UserID, notificationID); err != nil {
		c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}

func newNotificationResponse(n *domain.Notification) dto.NotificationResponse {
	if n == nil {
		return dto.NotificationResponse{}
	}
	response := dto.NotificationResponse{
		ID: n.ID.String(), Type: n.Type, Title: n.Title, Body: n.Body,
		ResourceType: n.ResourceType, CreatedAt: n.CreatedAt,
		IsRead: n.IsRead, ReadAt: n.ReadAt,
	}
	if n.ResourceID != nil {
		value := n.ResourceID.String()
		response.ResourceID = &value
	}
	return response
}
