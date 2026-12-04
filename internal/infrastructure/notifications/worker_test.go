package notifications

import (
	"context"
	"errors"
	"testing"
	"time"

	"enterprise-system/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeOutboxRepository struct {
	tenants        []uuid.UUID
	events         map[uuid.UUID][]*domain.NotificationEvent
	listErr        error
	listPendingErr error
	marked         []uuid.UUID
	markErr        error
}

func (r *fakeOutboxRepository) ListTenantIDs(ctx context.Context) ([]uuid.UUID, error) {
	return r.tenants, r.listErr
}
func (r *fakeOutboxRepository) ListPendingOutbox(ctx context.Context, tenantID uuid.UUID, limit int) ([]*domain.NotificationEvent, error) {
	if r.listPendingErr != nil {
		return nil, r.listPendingErr
	}
	return r.events[tenantID], nil
}
func (r *fakeOutboxRepository) MarkOutboxProcessed(ctx context.Context, tenantID, eventID uuid.UUID, at time.Time) error {
	r.marked = append(r.marked, eventID)
	return r.markErr
}

type fakePublisher struct {
	channel string
	payload []byte
	calls   int
	err     error
}

func (p *fakePublisher) Publish(ctx context.Context, channel string, payload []byte) error {
	p.calls++
	p.channel, p.payload = channel, payload
	return p.err
}

type fakeBinder struct {
	tenantID uuid.UUID
	calls    int
}

func (b *fakeBinder) BindTenant(ctx context.Context, tenantID, userID, sessionID uuid.UUID) context.Context {
	b.calls++
	b.tenantID = tenantID
	return ctx
}

type fakeTx struct{ calls int }

func (t *fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	t.calls++
	return fn(ctx)
}

func TestNotificationWorkerPublishesAndMarksEvents(t *testing.T) {
	tenantID, eventID := uuid.New(), uuid.New()
	repo := &fakeOutboxRepository{
		tenants: []uuid.UUID{tenantID},
		events: map[uuid.UUID][]*domain.NotificationEvent{tenantID: {{
			ID: eventID, TenantID: tenantID, EventType: "notification.created",
			Payload: []byte(`{"id":"x"}`),
		}}},
	}
	publisher := &fakePublisher{}
	binder := &fakeBinder{}
	tx := &fakeTx{}
	worker := NewWorker(repo, publisher, tx, binder, time.Second)

	require.NoError(t, worker.ProcessOnce(context.Background()))

	assert.Equal(t, tenantID, binder.tenantID)
	assert.Equal(t, 1, publisher.calls)
	assert.Equal(t, "tenant:"+tenantID.String()+":notifications", publisher.channel)
	assert.JSONEq(t, `{"id":"x"}`, string(publisher.payload))
	assert.Equal(t, []uuid.UUID{eventID}, repo.marked)
}

func TestNotificationWorkerPublishesAllTenants(t *testing.T) {
	tenantA, tenantB := uuid.New(), uuid.New()
	eventA, eventB := uuid.New(), uuid.New()
	repo := &fakeOutboxRepository{
		tenants: []uuid.UUID{tenantA, tenantB},
		events: map[uuid.UUID][]*domain.NotificationEvent{
			tenantA: {{ID: eventA, TenantID: tenantA, Payload: []byte(`{}`)}},
			tenantB: {{ID: eventB, TenantID: tenantB, Payload: []byte(`{}`)}},
		},
	}
	publisher := &fakePublisher{}
	worker := NewWorker(repo, publisher, &fakeTx{}, &fakeBinder{}, time.Second)

	require.NoError(t, worker.ProcessOnce(context.Background()))
	assert.Equal(t, 2, publisher.calls)
	assert.ElementsMatch(t, []uuid.UUID{eventA, eventB}, repo.marked)
}

func TestNotificationWorkerDoesNotMarkWhenPublishFails(t *testing.T) {
	tenantID := uuid.New()
	repo := &fakeOutboxRepository{
		tenants: []uuid.UUID{tenantID},
		events:  map[uuid.UUID][]*domain.NotificationEvent{tenantID: {{ID: uuid.New(), TenantID: tenantID}}},
	}
	worker := NewWorker(repo, &fakePublisher{err: errors.New("redis down")}, &fakeTx{}, &fakeBinder{}, time.Second)

	err := worker.ProcessOnce(context.Background())

	require.Error(t, err)
	assert.Empty(t, repo.marked)
}

func TestNotificationWorkerPropagatesTenantListingError(t *testing.T) {
	repo := &fakeOutboxRepository{listErr: errors.New("db down")}
	worker := NewWorker(repo, &fakePublisher{}, &fakeTx{}, &fakeBinder{}, time.Second)

	err := worker.ProcessOnce(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "db down")
}

func TestNotificationWorkerProcessesTenantWithoutEvents(t *testing.T) {
	tenantID := uuid.New()
	repo := &fakeOutboxRepository{
		tenants: []uuid.UUID{tenantID},
		events:  map[uuid.UUID][]*domain.NotificationEvent{},
	}
	publisher := &fakePublisher{}
	binder := &fakeBinder{}
	worker := NewWorker(repo, publisher, &fakeTx{}, binder, time.Second)

	require.NoError(t, worker.ProcessOnce(context.Background()))
	assert.Equal(t, tenantID, binder.tenantID)
	assert.Zero(t, publisher.calls)
}
