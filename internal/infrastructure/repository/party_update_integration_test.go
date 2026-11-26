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

var errPartyUpdateRollback = errors.New("rollback party update test transaction")

func TestPartyRepositoryUpdateAndMergedVisibility(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	tenantID := uuid.New()
	ctx := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantID})
	repo := repository.NewPartyRepository(client)
	now := time.Now().UTC().Truncate(time.Second)

	individualID, personID := uuid.New(), uuid.New()
	organizationID, orgProfileID := uuid.New(), uuid.New()
	mergedID := uuid.New()
	canonicalID := individualID
	mergedAt := now.Add(-time.Hour)

	err := manager.WithinTransaction(ctx, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Party Update Tenant', $2, 'ACTIVE')`,
			tenantID, "party-update-"+tenantID.String())
		require.NoError(t, err)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.parties
				(id, tenant_id, party_type, display_name, record_status, canonical_party_id, created_at, updated_at, deleted_at)
			VALUES
				($1, $2, 'INDIVIDUAL', 'Jane Doe', 'ACTIVE', NULL, $3, $3, NULL),
				($4, $2, 'ORGANIZATION', 'Acme', 'ACTIVE', NULL, $3, $3, NULL),
				($5, $2, 'INDIVIDUAL', 'Merged', 'MERGED', $6, $3, $3, $7)`,
			individualID, tenantID, now, organizationID, mergedID, canonicalID, mergedAt)
		require.NoError(t, err)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.person_profiles
				(id, tenant_id, party_id, first_name, middle_name, last_name, second_last_name, birth_date, created_at, updated_at)
			VALUES ($1, $2, $3, 'Jane', 'Q', 'Doe', 'Smith', $4, $5, $5)`,
			personID, tenantID, individualID, now.AddDate(-30, 0, 0), now)
		require.NoError(t, err)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.organization_profiles
				(id, tenant_id, party_id, legal_name, trade_name, tax_id, created_at, updated_at)
			VALUES ($1, $2, $3, 'Acme LLC', 'Acme', 'J-1', $4, $4)`,
			orgProfileID, tenantID, organizationID, now)
		require.NoError(t, err)

		// GetPartyDetail hides MERGED rows; GetPartyForUpdate must expose them.
		_, err = repo.GetPartyDetail(ctx, tenantID, mergedID)
		require.ErrorIs(t, err, domain.ErrPartyNotFound)
		mergedDetail, err := repo.GetPartyForUpdate(ctx, tenantID, mergedID)
		require.NoError(t, err)
		require.NotNil(t, mergedDetail.Party)
		assert.Equal(t, domain.PartyRecordStatusMerged, mergedDetail.Party.RecordStatus)

		individual, err := repo.GetPartyForUpdate(ctx, tenantID, individualID)
		require.NoError(t, err)
		require.NotNil(t, individual.PersonProfile)
		individual.Party.DisplayName = "Jane Smith"
		individual.Party.UpdatedAt = now.Add(time.Minute)
		require.NoError(t, individual.PersonProfile.Update("Janet", "", "Smith", "", nil, now.Add(time.Minute)))
		require.NoError(t, repo.UpdateParty(ctx, individual.Party, individual.PersonProfile, nil))

		updatedIndividual, err := repo.GetPartyDetail(ctx, tenantID, individualID)
		require.NoError(t, err)
		assert.Equal(t, "Jane Smith", updatedIndividual.Party.DisplayName)
		assert.Equal(t, "Janet", updatedIndividual.PersonProfile.FirstName)
		assert.Empty(t, updatedIndividual.PersonProfile.MiddleName)
		assert.Empty(t, updatedIndividual.PersonProfile.SecondLastName)
		assert.Nil(t, updatedIndividual.PersonProfile.BirthDate)

		organization, err := repo.GetPartyForUpdate(ctx, tenantID, organizationID)
		require.NoError(t, err)
		require.NotNil(t, organization.OrganizationProfile)
		organization.Party.DisplayName = "Acme Corp"
		organization.Party.UpdatedAt = now.Add(time.Minute)
		require.NoError(t, organization.OrganizationProfile.Update("Acme Corp LLC", "", "J-2", now.Add(time.Minute)))
		require.NoError(t, repo.UpdateParty(ctx, organization.Party, nil, organization.OrganizationProfile))

		updatedOrganization, err := repo.GetPartyDetail(ctx, tenantID, organizationID)
		require.NoError(t, err)
		assert.Equal(t, "Acme Corp", updatedOrganization.Party.DisplayName)
		assert.Equal(t, "Acme Corp LLC", updatedOrganization.OrganizationProfile.LegalName)
		assert.Empty(t, updatedOrganization.OrganizationProfile.TradeName)
		assert.Equal(t, "J-2", updatedOrganization.OrganizationProfile.TaxID)

		return errPartyUpdateRollback
	})
	require.ErrorIs(t, err, errPartyUpdateRollback)
}
