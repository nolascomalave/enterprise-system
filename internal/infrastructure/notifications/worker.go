package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"enterprise-system/internal/domain"
	"github.com/google/uuid"
)

type outboxRepository interface {
	ListTenantIDs(ctx context.Context) ([]uuid.UUID, error)
	ListPendingOutbox(ctx context.Context, tenantID uuid.UUID, limit int) ([]*domain.NotificationEvent, error)
	MarkOutboxProcessed(ctx context.Context, tenantID, eventID uuid.UUID, at time.Time) error
}

type tenantBinder interface {
	BindTenant(ctx context.Context, tenantID, userID, sessionID uuid.UUID) context.Context
}

type transactionManager interface {
	WithinTransaction(ctx context.Context, fn func(context.Context) error) error
}

type Worker struct {
	repo      outboxRepository
	publisher domain.NotificationPublisher
	tx        transactionManager
	binder    tenantBinder
	interval  time.Duration
	batchSize int
	now       func() time.Time
	logger    *slog.Logger
}

func NewWorker(
	repo outboxRepository,
	publisher domain.NotificationPublisher,
	tx transactionManager,
	binder tenantBinder,
	interval time.Duration,
) *Worker {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	return &Worker{
		repo: repo, publisher: publisher, tx: tx, binder: binder,
		interval: interval, batchSize: 100, now: time.Now,
		logger: slog.Default(),
	}
}

func NotificationChannel(tenantID uuid.UUID) string {
	return "tenant:" + tenantID.String() + ":notifications"
}

// ProcessOnce scans every active tenant's pending outbox events, publishes
// them to Redis and marks them processed in the same transaction.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	if w == nil || w.repo == nil || w.publisher == nil || w.tx == nil || w.binder == nil {
		return fmt.Errorf("notifications: nil worker dependency")
	}
	tenantIDs, err := w.repo.ListTenantIDs(ctx)
	if err != nil {
		return fmt.Errorf("list notification tenants: %w", err)
	}
	for _, tenantID := range tenantIDs {
		boundCtx := w.binder.BindTenant(ctx, tenantID, uuid.Nil, uuid.Nil)
		if err := w.tx.WithinTransaction(boundCtx, func(txCtx context.Context) error {
			events, err := w.repo.ListPendingOutbox(txCtx, tenantID, w.batchSize)
			if err != nil {
				return fmt.Errorf("list pending outbox: %w", err)
			}
			channel := NotificationChannel(tenantID)
			for _, event := range events {
				if err := w.publisher.Publish(txCtx, channel, event.Payload); err != nil {
					return fmt.Errorf("publish notification event: %w", err)
				}
				if err := w.repo.MarkOutboxProcessed(txCtx, tenantID, event.ID, w.now().UTC()); err != nil {
					return fmt.Errorf("mark outbox processed: %w", err)
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("process notification tenant %s: %w", tenantID, err)
		}
	}
	return nil
}

// Run polls until the context is cancelled.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil {
				w.logger.Warn("notification worker failed", "error", err)
			}
		}
	}
}
