package repository

import (
	"context"
	"database/sql"
	"time"

	"enterprise-system/ent"
	"enterprise-system/ent/subscription"
	"enterprise-system/internal/domain"
	"github.com/google/uuid"
)

var (
	_ domain.NotificationRepository       = (*NotificationRepository)(nil)
	_ domain.NotificationOutboxRepository = (*NotificationRepository)(nil)
)

type NotificationRepository struct {
	client *ent.Client
}

func NewNotificationRepository(client *ent.Client) *NotificationRepository {
	return &NotificationRepository{client: client}
}

func (r *NotificationRepository) withClient(ctx context.Context, fn func(*ent.Client) error) error {
	if r == nil {
		return errNilClient
	}
	return execute(ctx, r.client, fn)
}

func nullableUUID(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return *id
}

func (r *NotificationRepository) Create(ctx context.Context, n *domain.Notification) error {
	if n == nil {
		return domain.ErrInvalidNotification
	}
	return r.withClient(ctx, func(client *ent.Client) error {
		_, err := client.ExecContext(ctx, `
			INSERT INTO tenants.notifications
				(id, tenant_id, user_id, type, title, body, resource_type, resource_id, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9)`,
			n.ID, n.TenantID, nullableUUID(n.UserID), n.Type, n.Title, n.Body,
			n.ResourceType, nullableUUID(n.ResourceID), n.CreatedAt,
		)
		return repoError(err)
	})
}

func (r *NotificationRepository) CreateOutbox(ctx context.Context, event *domain.NotificationEvent) error {
	if event == nil {
		return domain.ErrInvalidNotification
	}
	return r.withClient(ctx, func(client *ent.Client) error {
		_, err := client.ExecContext(ctx, `
			INSERT INTO tenants.notification_outbox
				(id, tenant_id, event_type, payload, created_at)
			VALUES ($1, $2, $3, $4::jsonb, $5)`,
			event.ID, event.TenantID, event.EventType, string(event.Payload), event.CreatedAt,
		)
		return repoError(err)
	})
}

func (r *NotificationRepository) List(
	ctx context.Context,
	tenantID, userID uuid.UUID,
	limit, offset int,
) ([]*domain.Notification, int, error) {
	var (
		result []*domain.Notification
		total  int
	)
	err := r.withClient(ctx, func(client *ent.Client) error {
		countRows, err := client.QueryContext(ctx, `
			SELECT count(*)
			  FROM tenants.notifications
			 WHERE tenant_id = $1 AND (user_id IS NULL OR user_id = $2)`,
			tenantID, userID,
		)
		if err != nil {
			return repoError(err)
		}
		if countRows.Next() {
			if err := countRows.Scan(&total); err != nil {
				countRows.Close()
				return repoError(err)
			}
		}
		if err := countRows.Err(); err != nil {
			countRows.Close()
			return repoError(err)
		}
		countRows.Close()

		rows, err := client.QueryContext(ctx, `
			SELECT n.id, n.tenant_id, n.user_id, n.type, n.title, n.body,
			       n.resource_type, n.resource_id, n.created_at, r.read_at
			  FROM tenants.notifications n
			  LEFT JOIN tenants.notification_reads r
			    ON r.notification_id = n.id AND r.user_id = $2 AND r.tenant_id = n.tenant_id
			 WHERE n.tenant_id = $1 AND (n.user_id IS NULL OR n.user_id = $2)
			 ORDER BY n.created_at DESC, n.id DESC
			 LIMIT $3 OFFSET $4`,
			tenantID, userID, limit, offset,
		)
		if err != nil {
			return repoError(err)
		}
		defer rows.Close()

		result = make([]*domain.Notification, 0)
		for rows.Next() {
			var (
				userIDRaw, resourceType, resourceIDRaw sql.NullString
				readAt                                 sql.NullTime
				notification                           domain.Notification
			)
			if err := rows.Scan(
				&notification.ID, &notification.TenantID, &userIDRaw,
				&notification.Type, &notification.Title, &notification.Body,
				&resourceType, &resourceIDRaw, &notification.CreatedAt, &readAt,
			); err != nil {
				return repoError(err)
			}
			if userIDRaw.Valid {
				parsed, err := uuid.Parse(userIDRaw.String)
				if err != nil {
					return repoError(err)
				}
				notification.UserID = &parsed
			}
			notification.ResourceType = resourceType.String
			if resourceIDRaw.Valid {
				parsed, err := uuid.Parse(resourceIDRaw.String)
				if err != nil {
					return repoError(err)
				}
				notification.ResourceID = &parsed
			}
			if readAt.Valid {
				notification.IsRead = true
				read := readAt.Time
				notification.ReadAt = &read
			}
			result = append(result, &notification)
		}
		return repoError(rows.Err())
	})
	return result, total, err
}

func (r *NotificationRepository) MarkRead(
	ctx context.Context,
	tenantID, userID, notificationID uuid.UUID,
	at time.Time,
) error {
	return r.withClient(ctx, func(client *ent.Client) error {
		res, err := client.ExecContext(ctx, `
			INSERT INTO tenants.notification_reads (notification_id, user_id, tenant_id, read_at)
			SELECT n.id, $2, n.tenant_id, $4
			  FROM tenants.notifications n
			 WHERE n.id = $1 AND n.tenant_id = $3
			   AND (n.user_id IS NULL OR n.user_id = $2)
			ON CONFLICT (notification_id, user_id)
			DO UPDATE SET read_at = EXCLUDED.read_at`,
			notificationID, userID, tenantID, at,
		)
		if err != nil {
			return repoError(err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return repoError(err)
		}
		if affected == 0 {
			return domain.ErrNotificationNotFound
		}
		return nil
	})
}

func (r *NotificationRepository) ListTenantIDs(ctx context.Context) ([]uuid.UUID, error) {
	var result []uuid.UUID
	err := r.withClient(ctx, func(client *ent.Client) error {
		rows, err := client.Subscription.Query().
			Where(
				subscription.StatusEQ(subscription.StatusACTIVE),
				subscription.DeletedAtIsNil(),
			).
			Order(ent.Asc(subscription.FieldID)).
			All(ctx)
		if err != nil {
			return repoError(err)
		}
		result = make([]uuid.UUID, 0, len(rows))
		for _, row := range rows {
			result = append(result, row.ID)
		}
		return nil
	})
	return result, err
}

func (r *NotificationRepository) ListPendingOutbox(ctx context.Context, tenantID uuid.UUID, limit int) ([]*domain.NotificationEvent, error) {
	if limit <= 0 {
		return []*domain.NotificationEvent{}, nil
	}
	var result []*domain.NotificationEvent
	err := r.withClient(ctx, func(client *ent.Client) error {
		rows, err := client.QueryContext(ctx, `
			SELECT id, tenant_id, event_type, payload, created_at
			  FROM tenants.notification_outbox
			 WHERE tenant_id = $1 AND processed_at IS NULL
			 ORDER BY created_at ASC
			 LIMIT $2`, tenantID, limit)
		if err != nil {
			return repoError(err)
		}
		defer rows.Close()
		result = make([]*domain.NotificationEvent, 0)
		for rows.Next() {
			var event domain.NotificationEvent
			if err := rows.Scan(&event.ID, &event.TenantID, &event.EventType, &event.Payload, &event.CreatedAt); err != nil {
				return repoError(err)
			}
			result = append(result, &event)
		}
		return repoError(rows.Err())
	})
	return result, err
}

func (r *NotificationRepository) MarkOutboxProcessed(ctx context.Context, tenantID, eventID uuid.UUID, at time.Time) error {
	return r.withClient(ctx, func(client *ent.Client) error {
		_, err := client.ExecContext(ctx, `
			UPDATE tenants.notification_outbox
			   SET processed_at = $3
			 WHERE id = $1 AND tenant_id = $2 AND processed_at IS NULL`,
			eventID, tenantID, at,
		)
		return repoError(err)
	})
}
