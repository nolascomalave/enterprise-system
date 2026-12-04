package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/infrastructure/repository"
	"enterprise-system/internal/infrastructure/transaction"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errNotificationsRollback = errors.New("rollback notifications test transaction")

func TestNotificationRepositoryCreateListReadAndOutbox(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	tenantA := uuid.New()
	userA, userB := uuid.New(), uuid.New()
	ctxA := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantA})
	repo := repository.NewNotificationRepository(client)
	now := time.Now().UTC().Truncate(time.Second)

	err := manager.WithinTransaction(ctxA, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Tenant A', $2, 'ACTIVE')`,
			tenantA, "notif-a-"+tenantA.String())
		require.NoError(t, err)

		ctxA = enttenant.WithSessionContext(ctx, enttenant.SessionContext{TenantID: tenantA})

		makeNotification := func(tenantID uuid.UUID, userID *uuid.UUID, title string, at time.Time) *domain.Notification {
			return &domain.Notification{
				ID: uuid.New(), TenantID: tenantID, UserID: userID,
				Type: "TEST", Title: title, CreatedAt: at,
			}
		}
		mine := makeNotification(tenantA, &userA, "Mine", now.Add(-3*time.Minute))
		otherUser := makeNotification(tenantA, &userB, "Other user", now.Add(-2*time.Minute))
		broadcast := makeNotification(tenantA, nil, "Broadcast", now.Add(-time.Minute))
		require.NoError(t, repo.Create(ctxA, mine))
		require.NoError(t, repo.Create(ctxA, otherUser))
		require.NoError(t, repo.Create(ctxA, broadcast))

		notifications, total, err := repo.List(ctxA, tenantA, userA, 20, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		require.Len(t, notifications, 2)
		assert.Equal(t, "Broadcast", notifications[0].Title)
		assert.Equal(t, "Mine", notifications[1].Title)
		assert.False(t, notifications[1].IsRead)

		require.NoError(t, repo.MarkRead(ctxA, tenantA, userA, mine.ID, now))
		require.NoError(t, repo.MarkRead(ctxA, tenantA, userA, broadcast.ID, now))
		notifications, _, err = repo.List(ctxA, tenantA, userA, 20, 0)
		require.NoError(t, err)
		for _, notification := range notifications {
			assert.True(t, notification.IsRead)
			require.NotNil(t, notification.ReadAt)
		}

		require.ErrorIs(t, repo.MarkRead(ctxA, tenantA, userA, otherUser.ID, now), domain.ErrNotificationNotFound)

		event := &domain.NotificationEvent{
			ID: uuid.New(), TenantID: tenantA, EventType: "notification.created",
			Payload: []byte(`{"title":"Mine"}`), CreatedAt: now,
		}
		require.NoError(t, repo.CreateOutbox(ctxA, event))
		pending, err := repo.ListPendingOutbox(ctxA, tenantA, 10)
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.Equal(t, event.ID, pending[0].ID)
		require.NoError(t, repo.MarkOutboxProcessed(ctxA, tenantA, event.ID, now))
		pending, err = repo.ListPendingOutbox(ctxA, tenantA, 10)
		require.NoError(t, err)
		assert.Empty(t, pending)

		tenants, err := repo.ListTenantIDs(ctxA)
		require.NoError(t, err)
		assert.Contains(t, tenants, tenantA)
		return errNotificationsRollback
	})
	require.ErrorIs(t, err, errNotificationsRollback)
}

func TestNotificationRepositoryListTenantIDsOutsideTransaction(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	repo := repository.NewNotificationRepository(client)
	tenantID := uuid.New()
	ctx := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantID})

	err := manager.WithinTransaction(ctx, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Worker Tenant', $2, 'ACTIVE')`,
			tenantID, "worker-"+tenantID.String())
		return err
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = manager.WithinTransaction(ctx, func(ctx context.Context) error {
			tx, ok := transaction.TxFromContext(ctx)
			if !ok {
				return nil
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM global.subscriptions WHERE id = $1`, tenantID)
			return err
		})
	})

	tenants, err := repo.ListTenantIDs(context.Background())

	require.NoError(t, err)
	assert.Contains(t, tenants, tenantID)
}
