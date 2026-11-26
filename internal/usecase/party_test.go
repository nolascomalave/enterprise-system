package usecase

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

type fakePartyRepo struct {
	detail    *domain.PartyDetail
	forUpdate *domain.PartyDetail
	parties   []*domain.Party
	create    *domain.PartyDetail
	updated   *domain.PartyDetail
	err       error
}

func (r *fakePartyRepo) CreateParty(ctx context.Context, party *domain.Party, person *domain.PersonProfile, org *domain.OrganizationProfile) error {
	if r.err != nil {
		return r.err
	}
	r.create = &domain.PartyDetail{Party: party, PersonProfile: person, OrganizationProfile: org}
	return nil
}

func (r *fakePartyRepo) GetPartyDetail(ctx context.Context, tenantID, partyID uuid.UUID) (*domain.PartyDetail, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.detail == nil {
		return nil, domain.ErrPartyNotFound
	}
	return r.detail, nil
}

func (r *fakePartyRepo) GetPartyForUpdate(ctx context.Context, tenantID, partyID uuid.UUID) (*domain.PartyDetail, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.forUpdate == nil {
		return nil, domain.ErrPartyNotFound
	}
	return r.forUpdate, nil
}

func (r *fakePartyRepo) UpdateParty(ctx context.Context, party *domain.Party, person *domain.PersonProfile, org *domain.OrganizationProfile) error {
	if r.err != nil {
		return r.err
	}
	r.updated = &domain.PartyDetail{Party: party, PersonProfile: person, OrganizationProfile: org}
	return nil
}

func (r *fakePartyRepo) ListParties(ctx context.Context, tenantID uuid.UUID) ([]*domain.Party, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.parties, nil
}

func partyTestNow() time.Time {
	return time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
}

func TestPartyServiceCreateIndividual(t *testing.T) {
	repo := &fakePartyRepo{}
	txManager := newFakeTxManager()
	uc := NewPartyService(repo, txManager, partyTestNow)

	detail, err := uc.Create(context.Background(), CreatePartyInput{
		TenantID:    testTenantID(),
		PartyType:   domain.PartyTypeIndividual,
		DisplayName: "Jane Doe",
		Person: &CreatePersonProfileInput{
			FirstName: "Jane", LastName: "Doe",
		},
	})

	require.NoError(t, err)
	require.NotNil(t, detail)
	assert.Equal(t, domain.PartyTypeIndividual, detail.Party.PartyType)
	require.NotNil(t, detail.PersonProfile)
	assert.Equal(t, "Doe", detail.PersonProfile.LastName)
	assert.Nil(t, detail.OrganizationProfile)
	require.NotNil(t, repo.create)
	assert.Equal(t, 1, txManager.calls, "the write use case must open a transaction")
}

func TestPartyServiceRequiresProfile(t *testing.T) {
	uc := NewPartyService(&fakePartyRepo{}, newFakeTxManager(), partyTestNow)

	_, err := uc.Create(context.Background(), CreatePartyInput{
		TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual, DisplayName: "Jane",
	})
	require.ErrorIs(t, err, domain.ErrInvalidParty)

	_, err = uc.Create(context.Background(), CreatePartyInput{
		TenantID: testTenantID(), PartyType: domain.PartyTypeOrganization, DisplayName: "Acme",
	})
	require.ErrorIs(t, err, domain.ErrInvalidParty)
}

func TestPartyServiceCreateOrganization(t *testing.T) {
	uc := NewPartyService(&fakePartyRepo{}, newFakeTxManager(), partyTestNow)

	detail, err := uc.Create(context.Background(), CreatePartyInput{
		TenantID: testTenantID(), PartyType: domain.PartyTypeOrganization, DisplayName: "Acme",
		Organization: &CreateOrganizationProfileInput{
			LegalName: "Acme LLC", TaxID: "J-123",
		},
	})

	require.NoError(t, err)
	require.NotNil(t, detail.OrganizationProfile)
	assert.Equal(t, "Acme LLC", detail.OrganizationProfile.LegalName)
	assert.Nil(t, detail.PersonProfile)
}

func TestPartyServiceRejectsWrongProfile(t *testing.T) {
	uc := NewPartyService(&fakePartyRepo{}, newFakeTxManager(), partyTestNow)

	_, err := uc.Create(context.Background(), CreatePartyInput{
		TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual, DisplayName: "Jane",
		Person:       &CreatePersonProfileInput{FirstName: "Jane", LastName: "Doe"},
		Organization: &CreateOrganizationProfileInput{LegalName: "Acme", TaxID: "J-1"},
	})
	require.ErrorIs(t, err, domain.ErrInvalidParty)
}

func TestPartyServiceGetAndList(t *testing.T) {
	party := &domain.Party{ID: uuid.New(), TenantID: testTenantID(), DisplayName: "Jane"}
	repo := &fakePartyRepo{detail: &domain.PartyDetail{Party: party}, parties: []*domain.Party{party}}
	txManager := newFakeTxManager()
	uc := NewPartyService(repo, txManager, partyTestNow)

	detail, err := uc.Get(context.Background(), testTenantID(), party.ID)
	require.NoError(t, err)
	assert.Equal(t, party.ID, detail.Party.ID)

	list, err := uc.List(context.Background(), testTenantID())
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, 2, txManager.calls, "RLS-protected reads must also run inside a transaction")
}

func TestPartyServicePropagatesRepositoryError(t *testing.T) {
	repo := &fakePartyRepo{err: errors.New("db down")}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	_, err := uc.Create(context.Background(), CreatePartyInput{
		TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual, DisplayName: "Jane",
		Person: &CreatePersonProfileInput{FirstName: "Jane", LastName: "Doe"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create party")
}

func TestPartyServiceUpdateIndividual(t *testing.T) {
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual,
		DisplayName: "Jane Doe", RecordStatus: domain.PartyRecordStatusActive,
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	person := &domain.PersonProfile{
		ID: uuid.New(), TenantID: party.TenantID, PartyID: party.ID,
		FirstName: "Jane", LastName: "Doe",
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party, PersonProfile: person}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	detail, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Jane Smith",
		Person: &UpdatePersonProfileInput{FirstName: "Janet", LastName: "Smith"},
	})

	require.NoError(t, err)
	require.NotNil(t, detail)
	assert.Equal(t, "Jane Smith", detail.Party.DisplayName)
	assert.Equal(t, "Janet", detail.PersonProfile.FirstName)
	assert.Equal(t, "Smith", detail.PersonProfile.LastName)
	assert.Equal(t, partyTestNow(), detail.Party.UpdatedAt)
	require.NotNil(t, repo.updated)
	assert.Equal(t, "Jane Smith", repo.updated.Party.DisplayName)
}

func TestPartyServiceUpdateOrganization(t *testing.T) {
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeOrganization,
		DisplayName: "Acme", RecordStatus: domain.PartyRecordStatusActive,
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	org := &domain.OrganizationProfile{
		ID: uuid.New(), TenantID: party.TenantID, PartyID: party.ID,
		LegalName: "Acme LLC", TaxID: "J-1",
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party, OrganizationProfile: org}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	detail, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Acme Corp",
		Organization: &UpdateOrganizationProfileInput{LegalName: "Acme Corp LLC", TaxID: "J-2"},
	})

	require.NoError(t, err)
	assert.Equal(t, "Acme Corp", detail.Party.DisplayName)
	assert.Equal(t, "Acme Corp LLC", detail.OrganizationProfile.LegalName)
	assert.Equal(t, "J-2", detail.OrganizationProfile.TaxID)
}

func TestPartyServiceUpdateRejectsMergedParty(t *testing.T) {
	target := uuid.New()
	mergedAt := partyTestNow()
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual,
		DisplayName: "Merged", RecordStatus: domain.PartyRecordStatusMerged,
		CanonicalPartyID: &target, DeletedAt: &mergedAt,
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	_, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Nope",
	})

	require.ErrorIs(t, err, domain.ErrPartyMerged)
	assert.Nil(t, repo.updated)
}

func TestPartyServiceUpdateRejectsPartyTypeChange(t *testing.T) {
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual,
		DisplayName: "Jane", RecordStatus: domain.PartyRecordStatusActive,
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)
	organization := domain.PartyTypeOrganization

	_, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Jane",
		PartyType: &organization,
	})

	require.ErrorIs(t, err, domain.ErrPartyTypeImmutable)
	assert.Nil(t, repo.updated)
}

func TestPartyServiceUpdateRejectsMismatchedProfile(t *testing.T) {
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual,
		DisplayName: "Jane", RecordStatus: domain.PartyRecordStatusActive,
		CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	_, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Jane",
		Organization: &UpdateOrganizationProfileInput{LegalName: "Acme", TaxID: "J-1"},
	})

	require.ErrorIs(t, err, domain.ErrPartyTypeImmutable)
	assert.Nil(t, repo.updated)
}

func TestPartyServiceUpdateReturnsNotFound(t *testing.T) {
	repo := &fakePartyRepo{}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	_, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: testTenantID(), PartyID: uuid.New(), DisplayName: "Nope",
	})

	require.ErrorIs(t, err, domain.ErrPartyNotFound)
}

func TestPartyServiceUpdateRejectsDeletedParty(t *testing.T) {
	deletedAt := partyTestNow()
	party := &domain.Party{
		ID: uuid.New(), TenantID: testTenantID(), PartyType: domain.PartyTypeIndividual,
		DisplayName: "Deleted", RecordStatus: domain.PartyRecordStatusActive,
		DeletedAt: &deletedAt, CreatedAt: partyTestNow(), UpdatedAt: partyTestNow(),
	}
	repo := &fakePartyRepo{forUpdate: &domain.PartyDetail{Party: party}}
	uc := NewPartyService(repo, newFakeTxManager(), partyTestNow)

	_, err := uc.Update(context.Background(), UpdatePartyInput{
		TenantID: party.TenantID, PartyID: party.ID, DisplayName: "Nope",
	})

	require.ErrorIs(t, err, domain.ErrPartyNotFound)
	assert.Nil(t, repo.updated)
}
