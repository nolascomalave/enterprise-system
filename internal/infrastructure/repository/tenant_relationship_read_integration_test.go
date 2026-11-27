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

var errRelationshipReadRollback = errors.New("rollback relationship read test transaction")

func TestTenantRelationshipRepositoryListAndGetByID(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	holdingID, subsidiaryID, outsiderID := uuid.New(), uuid.New(), uuid.New()
	relationshipID := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	tokenEmittedAt := now.Add(-time.Hour)
	repo := repository.NewTenantRelationshipRepository(client)

	// The transaction starts as the subsidiary because the RLS INSERT policy
	// only accepts the subsidiary. The test then switches the PostgreSQL
	// setting directly to exercise SELECT isolation without changing the Ent
	// session context.
	ctxSubsidiary := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: subsidiaryID})

	err := manager.WithinTransaction(ctxSubsidiary, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Holding Corp', $2, 'ACTIVE'),
			       ($3, 'Subsidiary LLC', $4, 'ACTIVE'),
			       ($5, 'Outsider Inc', $6, 'ACTIVE')`,
			holdingID, "holding-"+holdingID.String(),
			subsidiaryID, "subsidiary-"+subsidiaryID.String(),
			outsiderID, "outsider-"+outsiderID.String())
		require.NoError(t, err)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO global.tenant_relationships
				(id, tenant_id_holding, tenant_id_subsidiary, relationship_type, status,
				 requested_at, approved_at, created_at, updated_at)
			VALUES ($1, $2, $3, 'SUBSIDIARY_OF', 'APPROVED', $4, $4, $4, $4)`,
			relationshipID, holdingID, subsidiaryID, now)
		require.NoError(t, err)
		// Invite inserts are holding-only under RLS.
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, holdingID.String())
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO global.tenant_relationship_invites
				(id, relationship_id, token_hash, expires_at, issued_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $6)`,
			uuid.New(), relationshipID, []byte(uuid.New().String()), now.Add(24*time.Hour), tokenEmittedAt, now)
		require.NoError(t, err)

		// Holding sees the relationship with enriched names and token date.
		details, err := repo.List(ctx, holdingID)
		require.NoError(t, err)
		require.Len(t, details, 1)
		assert.Equal(t, "Holding Corp", details[0].HoldingName)
		assert.Equal(t, "Subsidiary LLC", details[0].SubsidiaryName)
		require.NotNil(t, details[0].TokenEmittedAt)
		assert.True(t, tokenEmittedAt.Equal(*details[0].TokenEmittedAt))

		detail, err := repo.GetByID(ctx, holdingID, relationshipID)
		require.NoError(t, err)
		require.NotNil(t, detail)
		assert.Equal(t, relationshipID, detail.ID)
		assert.Equal(t, "Holding Corp", detail.HoldingName)
		assert.Equal(t, "Subsidiary LLC", detail.SubsidiaryName)

		// Subsidiary also sees it.
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, subsidiaryID.String())
		require.NoError(t, err)
		details, err = repo.List(ctx, subsidiaryID)
		require.NoError(t, err)
		require.Len(t, details, 1)

		// Outsider sees nothing, neither through RLS nor GetByID.
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, outsiderID.String())
		require.NoError(t, err)
		var visible int
		rows, err := tx.QueryContext(ctx, `SELECT count(*) FROM global.tenant_relationships`)
		require.NoError(t, err)
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&visible))
		rows.Close()
		assert.Equal(t, 0, visible, "RLS must hide relationships from unrelated tenants")

		details, err = repo.List(ctx, outsiderID)
		require.NoError(t, err)
		assert.Empty(t, details)
		_, err = repo.GetByID(ctx, outsiderID, relationshipID)
		require.ErrorIs(t, err, domain.ErrRelationshipNotFound)

		return errRelationshipReadRollback
	})
	require.ErrorIs(t, err, errRelationshipReadRollback)
}
