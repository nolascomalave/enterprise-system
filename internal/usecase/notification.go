package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"enterprise-system/internal/domain"
	"github.com/google/uuid"
)

const (
	defaultNotificationLimit = 20
	maxNotificationLimit     = 100
)

type NotificationListResult struct {
	Notifications []*domain.Notification
	Total         int
	Limit         int
	Offset        int
}

// NotificationSender is the narrow port used by other use cases to enqueue
// notifications inside their own transaction.
type NotificationSender interface {
	SendNotification(
		ctx context.Context,
		tenantID, userID uuid.UUID,
		notificationType, title string,
		resource domain.NotificationResource,
	) (*domain.Notification, error)
}

type NotificationService struct {
	repo domain.NotificationRepository
	tx   TransactionManager
	now  func() time.Time
}

func NewNotificationService(repo domain.NotificationRepository, tx TransactionManager, now func() time.Time) *NotificationService {
	if now == nil {
		now = time.Now
	}
	return &NotificationService{repo: repo, tx: tx, now: now}
}

func (s *NotificationService) SendNotification(
	ctx context.Context,
	tenantID, userID uuid.UUID,
	notificationType, title string,
	resource domain.NotificationResource,
) (*domain.Notification, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("notifications: nil dependencies"))
	}
	notificationType = strings.TrimSpace(notificationType)
	title = strings.TrimSpace(title)
	if tenantID == uuid.Nil || notificationType == "" || title == "" {
		return nil, validationError("invalid_notification", "tenant_id, type and title are required", domain.ErrInvalidNotification)
	}

	now := s.now().UTC()
	id, err := uuid.NewV7()
	if err != nil {
		return nil, internalError(fmt.Errorf("generate notification id: %w", err))
	}
	notification := &domain.Notification{
		ID: id, TenantID: tenantID, Type: notificationType,
		Title: title, ResourceType: strings.TrimSpace(resource.Type),
		CreatedAt: now,
	}
	if userID != uuid.Nil {
		notification.UserID = &userID
	}
	if resource.ID != uuid.Nil {
		notification.ResourceID = &resource.ID
	}

	payload, err := json.Marshal(domain.NotificationPayload{
		ID: notification.ID, TenantID: notification.TenantID,
		UserID: notification.UserID, Type: notification.Type,
		Title: notification.Title, Body: notification.Body,
		ResourceType: notification.ResourceType, ResourceID: notification.ResourceID,
		CreatedAt: notification.CreatedAt,
	})
	if err != nil {
		return nil, internalError(fmt.Errorf("marshal notification payload: %w", err))
	}
	eventID, err := uuid.NewV7()
	if err != nil {
		return nil, internalError(fmt.Errorf("generate outbox event id: %w", err))
	}
	event := &domain.NotificationEvent{
		ID: eventID, TenantID: tenantID, EventType: "notification.created",
		Payload: payload, CreatedAt: now,
	}

	if err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, notification); err != nil {
			return fmt.Errorf("create notification: %w", err)
		}
		if err := s.repo.CreateOutbox(ctx, event); err != nil {
			return fmt.Errorf("create notification outbox event: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return notification, nil
}

func (s *NotificationService) ListNotifications(
	ctx context.Context,
	tenantID, userID uuid.UUID,
	limit, offset int,
) (*NotificationListResult, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("notifications: nil dependencies"))
	}
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return nil, validationError("invalid_notification", "tenant_id and user_id are required", domain.ErrInvalidNotification)
	}
	if limit <= 0 {
		limit = defaultNotificationLimit
	}
	if limit > maxNotificationLimit {
		limit = maxNotificationLimit
	}
	if offset < 0 {
		offset = 0
	}

	var (
		notifications []*domain.Notification
		total         int
	)
	_, err := readWithinTransaction(ctx, s.tx, func(ctx context.Context) (struct{}, error) {
		var err error
		notifications, total, err = s.repo.List(ctx, tenantID, userID, limit, offset)
		return struct{}{}, err
	})
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	return &NotificationListResult{
		Notifications: notifications, Total: total, Limit: limit, Offset: offset,
	}, nil
}

func (s *NotificationService) MarkNotificationRead(
	ctx context.Context,
	tenantID, userID, notificationID uuid.UUID,
) error {
	if s == nil || s.repo == nil || s.tx == nil {
		return internalError(errors.New("notifications: nil dependencies"))
	}
	if tenantID == uuid.Nil || userID == uuid.Nil || notificationID == uuid.Nil {
		return validationError("invalid_notification", "tenant_id, user_id and notification_id are required", domain.ErrInvalidNotification)
	}
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.MarkRead(ctx, tenantID, userID, notificationID, s.now().UTC()); err != nil {
			if errors.Is(err, domain.ErrNotificationNotFound) {
				return notFoundError("notification_not_found", "notification not found", err)
			}
			return fmt.Errorf("mark notification read: %w", err)
		}
		return nil
	})
	return err
}
