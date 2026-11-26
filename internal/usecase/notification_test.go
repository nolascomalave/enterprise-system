package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"enterprise-system/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeNotificationRepository struct {
	created      *domain.Notification
	createdError error
	outbox       *domain.NotificationEvent
	outboxError  error
	listResult   []*domain.Notification
	listTotal    int
	listErr      error
	listLimit    int
	listOffset   int
	markErr      error
	markCalled   bool
	markAt       time.Time
}

func (r *fakeNotificationRepository) Create(ctx context.Context, notification *domain.Notification) error {
	r.created = notification
	return r.createdError
}
func (r *fakeNotificationRepository) CreateOutbox(ctx context.Context, event *domain.NotificationEvent) error {
	r.outbox = event
	return r.outboxError
}
func (r *fakeNotificationRepository) List(ctx context.Context, tenantID, userID uuid.UUID, limit, offset int) ([]*domain.Notification, int, error) {
	r.listLimit, r.listOffset = limit, offset
	return r.listResult, r.listTotal, r.listErr
}
func (r *fakeNotificationRepository) MarkRead(ctx context.Context, tenantID, userID, notificationID uuid.UUID, at time.Time) error {
	r.markCalled = true
	r.markAt = at
	return r.markErr
}

func notificationTestService(repo *fakeNotificationRepository) *NotificationService {
	return NewNotificationService(repo, newFakeTxManager(), func() time.Time {
		return time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	})
}

func TestSendNotificationCreatesNotificationAndOutbox(t *testing.T) {
	repo := &fakeNotificationRepository{}
	service := notificationTestService(repo)
	tenantID, userID, resourceID := uuid.New(), uuid.New(), uuid.New()

	notification, err := service.SendNotification(
		context.Background(), tenantID, userID,
		"RELATIONSHIP_INVITE", "New invite",
		domain.NotificationResource{Type: "tenant_relationship_invite", ID: resourceID},
	)

	require.NoError(t, err)
	require.NotNil(t, notification)
	assert.Equal(t, tenantID, notification.TenantID)
	require.NotNil(t, notification.UserID)
	assert.Equal(t, userID, *notification.UserID)
	assert.Equal(t, "RELATIONSHIP_INVITE", notification.Type)
	assert.Equal(t, "New invite", notification.Title)
	require.NotNil(t, repo.created)
	require.NotNil(t, repo.outbox)
	assert.Equal(t, "notification.created", repo.outbox.EventType)

	var payload domain.NotificationPayload
	require.NoError(t, json.Unmarshal(repo.outbox.Payload, &payload))
	assert.Equal(t, notification.ID, payload.ID)
	assert.Equal(t, tenantID, payload.TenantID)
	require.NotNil(t, payload.UserID)
	assert.Equal(t, userID, *payload.UserID)
	assert.Equal(t, "tenant_relationship_invite", payload.ResourceType)
	require.NotNil(t, payload.ResourceID)
	assert.Equal(t, resourceID, *payload.ResourceID)
}

func TestSendNotificationSupportsTenantWideNotifications(t *testing.T) {
	repo := &fakeNotificationRepository{}
	service := notificationTestService(repo)
	tenantID := uuid.New()

	notification, err := service.SendNotification(
		context.Background(), tenantID, uuid.Nil,
		"RELATIONSHIP_REQUESTED", "New holding request",
		domain.NotificationResource{Type: "tenant_relationship", ID: uuid.New()},
	)

	require.NoError(t, err)
	assert.Nil(t, notification.UserID)
	require.NotNil(t, repo.outbox)
	var payload domain.NotificationPayload
	require.NoError(t, json.Unmarshal(repo.outbox.Payload, &payload))
	assert.Nil(t, payload.UserID)
}

func TestSendNotificationValidatesInput(t *testing.T) {
	service := notificationTestService(&fakeNotificationRepository{})

	_, err := service.SendNotification(context.Background(), uuid.Nil, uuid.Nil, "TYPE", "Title", domain.NotificationResource{})
	require.ErrorIs(t, err, domain.ErrInvalidNotification)

	_, err = service.SendNotification(context.Background(), uuid.New(), uuid.Nil, "", "Title", domain.NotificationResource{})
	require.ErrorIs(t, err, domain.ErrInvalidNotification)

	_, err = service.SendNotification(context.Background(), uuid.New(), uuid.Nil, "TYPE", " ", domain.NotificationResource{})
	require.ErrorIs(t, err, domain.ErrInvalidNotification)
}

func TestListNotificationsAppliesPagination(t *testing.T) {
	repo := &fakeNotificationRepository{
		listResult: []*domain.Notification{{ID: uuid.New(), Title: "One"}},
		listTotal:  11,
	}
	service := notificationTestService(repo)

	result, err := service.ListNotifications(context.Background(), uuid.New(), uuid.New(), 50, 10)

	require.NoError(t, err)
	assert.Len(t, result.Notifications, 1)
	assert.Equal(t, 11, result.Total)
	assert.Equal(t, 50, result.Limit)
	assert.Equal(t, 10, result.Offset)
	assert.Equal(t, 50, repo.listLimit)
	assert.Equal(t, 10, repo.listOffset)
}

func TestListNotificationsUsesDefaultsAndCapsLimit(t *testing.T) {
	repo := &fakeNotificationRepository{}
	service := notificationTestService(repo)
	tenantID, userID := uuid.New(), uuid.New()

	_, err := service.ListNotifications(context.Background(), tenantID, userID, 0, -1)
	require.NoError(t, err)
	assert.Equal(t, 20, repo.listLimit)
	assert.Equal(t, 0, repo.listOffset)

	_, err = service.ListNotifications(context.Background(), tenantID, userID, 500, 0)
	require.NoError(t, err)
	assert.Equal(t, 100, repo.listLimit)
}

func TestMarkNotificationRead(t *testing.T) {
	repo := &fakeNotificationRepository{}
	service := notificationTestService(repo)

	err := service.MarkNotificationRead(context.Background(), uuid.New(), uuid.New(), uuid.New())

	require.NoError(t, err)
	assert.True(t, repo.markCalled)
	assert.Equal(t, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC), repo.markAt)
}

func TestMarkNotificationReadNotFound(t *testing.T) {
	repo := &fakeNotificationRepository{markErr: domain.ErrNotificationNotFound}
	service := notificationTestService(repo)

	err := service.MarkNotificationRead(context.Background(), uuid.New(), uuid.New(), uuid.New())

	require.ErrorIs(t, err, domain.ErrNotificationNotFound)
}

func TestSendNotificationPropagatesOutboxError(t *testing.T) {
	repo := &fakeNotificationRepository{outboxError: errors.New("outbox down")}
	service := notificationTestService(repo)

	_, err := service.SendNotification(context.Background(), uuid.New(), uuid.Nil, "TYPE", "Title", domain.NotificationResource{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "outbox down")
}
