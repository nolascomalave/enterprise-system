package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotificationNotFound = errors.New("notification not found")
	ErrInvalidNotification  = errors.New("invalid notification")
)

// Notification is an in-app message. A nil UserID means the notification is
// visible to every user of the tenant; read state is always per user.
type Notification struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	UserID       *uuid.UUID
	Type         string
	Title        string
	Body         string
	ResourceType string
	ResourceID   *uuid.UUID
	CreatedAt    time.Time
	IsRead       bool
	ReadAt       *time.Time
}

type NotificationResource struct {
	Type string
	ID   uuid.UUID
}

// NotificationPayload is the Redis/SSE representation of a notification.
type NotificationPayload struct {
	ID           uuid.UUID  `json:"id"`
	TenantID     uuid.UUID  `json:"tenant_id"`
	UserID       *uuid.UUID `json:"user_id"`
	Type         string     `json:"type"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	ResourceType string     `json:"resource_type,omitempty"`
	ResourceID   *uuid.UUID `json:"resource_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

type NotificationEvent struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	EventType string
	Payload   []byte
	CreatedAt time.Time
}

type NotificationRepository interface {
	Create(ctx context.Context, notification *Notification) error
	CreateOutbox(ctx context.Context, event *NotificationEvent) error
	List(ctx context.Context, tenantID, userID uuid.UUID, limit, offset int) ([]*Notification, int, error)
	MarkRead(ctx context.Context, tenantID, userID, notificationID uuid.UUID, at time.Time) error
}

// NotificationOutboxRepository is the worker-side port. Methods run under the
// tenant context so RLS stays enforced.
type NotificationOutboxRepository interface {
	ListTenantIDs(ctx context.Context) ([]uuid.UUID, error)
	ListPendingOutbox(ctx context.Context, tenantID uuid.UUID, limit int) ([]*NotificationEvent, error)
	MarkOutboxProcessed(ctx context.Context, tenantID, eventID uuid.UUID, at time.Time) error
}

type NotificationPublisher interface {
	Publish(ctx context.Context, channel string, payload []byte) error
}
