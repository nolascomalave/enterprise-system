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
	"enterprise-system/internal/usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRevokeRelationshipRollback = errors.New("rollback revoke relationship test transaction")

func TestRevokeApprovedRelationshipPersistsRevocationFields(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	holdingID, subsidiaryID := uuid.New(), uuid.New()
	relationshipID := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)

	ctxSubsidiary := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: subsidiaryID})
	repo := repository.NewTenantRelationshipRepository(client)
	service := usecase.NewTenantRelationshipService(repo, manager, time.Now)

	err := manager.WithinTransaction(ctxSubsidiary, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Holding Revoke', $2, 'ACTIVE'),
			       ($3, 'Subsidiary Revoke', $4, 'ACTIVE')`,
			holdingID, "holding-revoke-"+holdingID.String(),
			subsidiaryID, "subsidiary-revoke-"+subsidiaryID.String())
		require.NoError(t, err)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO global.tenant_relationships
				(id, tenant_id_holding, tenant_id_subsidiary, relationship_type, status,
				 requested_at, approved_at, created_at, updated_at)
			VALUES ($1, $2, $3, 'SUBSIDIARY_OF', 'APPROVED', $4, $4, $4, $4)`,
			relationshipID, holdingID, subsidiaryID, now)
		require.NoError(t, err)

		// Switch to holding directly in the test transaction so the revoke
		// action runs under the participant that owns the operation.
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, holdingID.String())
		require.NoError(t, err)

		revoked, err := service.RevokeApprovedRelationship(ctx, usecase.RevokeApprovedRelationshipInput{
			RelationshipID: relationshipID,
			HoldingID:      holdingID,
			Reason:         "Compliance review",
		})
		require.NoError(t, err)
		assert.Equal(t, domain.RelationshipRevoked, revoked.Status)
		require.NotNil(t, revoked.RevokedAt)
		assert.Equal(t, "Compliance review", revoked.RevocationReason)
		assert.Nil(t, revoked.CanceledAt)

		var (
			status, revocationReason string
			revokedAt, canceledAt    *time.Time
			rejectionReason          *string
		)
		rows, err := tx.QueryContext(ctx, `
			SELECT status, revoked_at, revocation_reason, canceled_at, rejection_reason
			  FROM global.tenant_relationships
			 WHERE id = $1`, relationshipID)
		require.NoError(t, err)
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&status, &revokedAt, &revocationReason, &canceledAt, &rejectionReason))
		rows.Close()

		assert.Equal(t, "REVOKED", status)
		require.NotNil(t, revokedAt)
		assert.Equal(t, "Compliance review", revocationReason)
		assert.Nil(t, canceledAt, "revocation must not write canceled_at")
		assert.Nil(t, rejectionReason, "revocation must not write rejection_reason")

		return errRevokeRelationshipRollback
	})
	require.ErrorIs(t, err, errRevokeRelationshipRollback)
}
