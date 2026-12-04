package usecase_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"enterprise-system/internal/auth"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/infrastructure/repository"
	"enterprise-system/internal/infrastructure/transaction"
	"enterprise-system/internal/usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errLoginIntegrationRollback = errors.New("rollback login integration test transaction")

// TestLoginIntegrationAgainstPostgres reproduces the credential lookup path
// that used to generate the ghost column
// party_contact_mechanism_validities.party_party_contact_mechanism_validities.
func TestLoginIntegrationAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	client, err := enttenant.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	txManager := transaction.NewManager(client)

	manager, err := auth.NewManager(auth.Config{
		Secret:     []byte("01234567890123456789012345678901"),
		Issuer:     "enterprise-system",
		AccessTTL:  15 * time.Minute,
		RefreshTTL: 24 * time.Hour,
		TempTTL:    5 * time.Minute,
		ResetTTL:   time.Hour,
		BcryptCost: 4,
		Now:        func() time.Time { return time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC) },
	})
	require.NoError(t, err)
	password := "correct horse battery staple"
	passwordHash, err := manager.HashPassword(password)
	require.NoError(t, err)

	tenantID, partyID := uuid.New(), uuid.New()
	contactID, relationID, validityID, credentialsID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	email := "login-" + partyID.String() + "@example.com"
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	ctx := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantID})

	service := usecase.NewAuthService(
		manager,
		repository.NewCredentialRepository(client),
		repository.NewPartyContactRepository(client),
		repository.NewSessionRepository(client),
		txManager,
		enttenant.ContextBinder{},
		func() time.Time { return now },
	)

	err = txManager.WithinTransaction(ctx, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Login Integration Tenant', $2, 'ACTIVE')`,
			tenantID, "login-integration-"+tenantID.String())
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.parties (id, tenant_id, party_type, display_name, record_status)
			VALUES ($1, $2, 'INDIVIDUAL', 'Login User', 'ACTIVE')`,
			partyID, tenantID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO global.contact_mechanisms (id, type, value, can_receive_security_code)
			VALUES ($1, 'EMAIL', $2, true)`,
			contactID, email)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.party_contact_mechanisms
				(id, tenant_id, party_id, contact_mechanism_id, is_primary, contact_mechanism_order)
			VALUES ($1, $2, $3, $4, true, 0)`,
			relationID, tenantID, partyID, contactID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.party_contact_mechanism_validities
				(id, tenant_id, party_contact_mechanism_id, party_id, contact_mechanism_id,
				 contact_type, is_primary, start_date, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'EMAIL', true, $6, $7, $7)`,
			validityID, tenantID, relationID, partyID, contactID,
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), now)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.user_credentials
				(id, tenant_id, party_id, party_contact_mechanism_id, password_hash, backup_codes_hash)
			VALUES ($1, $2, $3, $4, $5, '[]'::jsonb)`,
			credentialsID, tenantID, partyID, relationID, passwordHash)
		require.NoError(t, err)

		result, err := service.Login(ctx, usecase.LoginInput{
			TenantID: tenantID,
			Email:    email,
			Password: password,
		})
		require.NoError(t, err, "login must not generate the party_party_contact_mechanism_validities ghost column")
		require.NotNil(t, result)
		assert.NotEmpty(t, result.AccessToken)
		assert.NotEmpty(t, result.RefreshToken)
		assert.False(t, result.Requires2FA)

		var sessions int
		rows, err := tx.QueryContext(ctx, `SELECT count(*) FROM tenants.sessions WHERE tenant_id = $1`, tenantID)
		require.NoError(t, err)
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&sessions))
		rows.Close()
		assert.Equal(t, 1, sessions)

		return errLoginIntegrationRollback
	})
	require.ErrorIs(t, err, errLoginIntegrationRollback)
}
