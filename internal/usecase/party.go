package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"enterprise-system/internal/domain"
	"github.com/google/uuid"
)

type CreatePersonProfileInput struct {
	FirstName      string
	MiddleName     string
	LastName       string
	SecondLastName string
	BirthDate      *time.Time
}

type CreateOrganizationProfileInput struct {
	LegalName string
	TradeName string
	TaxID     string
}

type UpdatePersonProfileInput struct {
	FirstName      string
	MiddleName     string
	LastName       string
	SecondLastName string
	BirthDate      *time.Time
}

type UpdateOrganizationProfileInput struct {
	LegalName string
	TradeName string
	TaxID     string
}

type UpdatePartyInput struct {
	TenantID     uuid.UUID
	PartyID      uuid.UUID
	PartyType    *domain.PartyType
	DisplayName  string
	Person       *UpdatePersonProfileInput
	Organization *UpdateOrganizationProfileInput
}

type CreatePartyInput struct {
	TenantID     uuid.UUID
	PartyType    domain.PartyType
	DisplayName  string
	Person       *CreatePersonProfileInput
	Organization *CreateOrganizationProfileInput
}

type PartyService struct {
	repo domain.PartyRepository
	tx   TransactionManager
	now  func() time.Time
}

func NewPartyService(repo domain.PartyRepository, tx TransactionManager, now func() time.Time) *PartyService {
	if now == nil {
		now = time.Now
	}
	return &PartyService{repo: repo, tx: tx, now: now}
}

func (s *PartyService) Create(ctx context.Context, in CreatePartyInput) (*domain.PartyDetail, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("party: nil dependencies"))
	}
	now := s.now()
	party, err := domain.NewParty(in.TenantID, in.PartyType, in.DisplayName, now)
	if err != nil {
		return nil, validationError("invalid_party", "invalid party", err)
	}

	detail := &domain.PartyDetail{Party: party}
	switch in.PartyType {
	case domain.PartyTypeIndividual:
		if in.Person == nil {
			return nil, validationError("invalid_party", "person_profile is required for INDIVIDUAL", domain.ErrInvalidParty)
		}
		if in.Organization != nil {
			return nil, validationError("invalid_party", "organization_profile is not valid for INDIVIDUAL", domain.ErrInvalidParty)
		}
		profile, err := domain.NewPersonProfile(
			in.TenantID, party.ID,
			in.Person.FirstName, in.Person.MiddleName,
			in.Person.LastName, in.Person.SecondLastName,
			in.Person.BirthDate, now,
		)
		if err != nil {
			return nil, validationError("invalid_person_profile", "invalid person profile", err)
		}
		detail.PersonProfile = profile

	case domain.PartyTypeOrganization:
		if in.Organization == nil {
			return nil, validationError("invalid_party", "organization_profile is required for ORGANIZATION", domain.ErrInvalidParty)
		}
		if in.Person != nil {
			return nil, validationError("invalid_party", "person_profile is not valid for ORGANIZATION", domain.ErrInvalidParty)
		}
		profile, err := domain.NewOrganizationProfile(
			in.TenantID, party.ID,
			in.Organization.LegalName, in.Organization.TradeName, in.Organization.TaxID, now,
		)
		if err != nil {
			return nil, validationError("invalid_organization_profile", "invalid organization profile", err)
		}
		detail.OrganizationProfile = profile
	}

	if err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.CreateParty(ctx, party, detail.PersonProfile, detail.OrganizationProfile); err != nil {
			return fmt.Errorf("create party: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return detail, nil
}

func (s *PartyService) Get(ctx context.Context, tenantID, partyID uuid.UUID) (*domain.PartyDetail, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("party: nil dependencies"))
	}
	var detail *domain.PartyDetail
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		detail, err = s.repo.GetPartyDetail(ctx, tenantID, partyID)
		return err
	})
	if err != nil {
		if errors.Is(err, domain.ErrPartyNotFound) {
			return nil, notFoundError("party_not_found", "party not found", err)
		}
		return nil, fmt.Errorf("get party: %w", err)
	}
	return detail, nil
}

func (s *PartyService) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Party, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("party: nil dependencies"))
	}
	var parties []*domain.Party
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		parties, err = s.repo.ListParties(ctx, tenantID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list parties: %w", err)
	}
	return parties, nil
}

// Update edits a party and its 1:1 profile in a single transaction. The party
// type is immutable and MERGED parties are read-only.
func (s *PartyService) Update(ctx context.Context, in UpdatePartyInput) (*domain.PartyDetail, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, internalError(errors.New("party: nil dependencies"))
	}
	if in.TenantID == uuid.Nil || in.PartyID == uuid.Nil {
		return nil, validationError("invalid_party", "tenant_id and party_id are required", domain.ErrInvalidParty)
	}

	var detail *domain.PartyDetail
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		existing, err := s.repo.GetPartyForUpdate(ctx, in.TenantID, in.PartyID)
		if err != nil {
			if errors.Is(err, domain.ErrPartyNotFound) {
				return notFoundError("party_not_found", "party not found", err)
			}
			return fmt.Errorf("get party for update: %w", err)
		}
		if existing == nil || existing.Party == nil {
			return notFoundError("party_not_found", "party not found", domain.ErrPartyNotFound)
		}
		if existing.Party.RecordStatus == domain.PartyRecordStatusMerged {
			return domain.ErrPartyMerged
		}
		if existing.Party.DeletedAt != nil {
			return notFoundError("party_not_found", "party not found", domain.ErrPartyNotFound)
		}
		if in.PartyType != nil && *in.PartyType != existing.Party.PartyType {
			return validationError("party_type_immutable", "party_type cannot be changed", domain.ErrPartyTypeImmutable)
		}

		now := s.now().UTC()
		if err := existing.Party.Rename(in.DisplayName, now); err != nil {
			return validationError("invalid_party", "invalid display_name", err)
		}

		switch existing.Party.PartyType {
		case domain.PartyTypeIndividual:
			if in.Organization != nil {
				return validationError("party_type_immutable", "organization_profile is not valid for INDIVIDUAL", domain.ErrPartyTypeImmutable)
			}
			if in.Person != nil {
				if existing.PersonProfile == nil {
					return validationError("invalid_person_profile", "person profile not found", domain.ErrInvalidPersonProfile)
				}
				if err := existing.PersonProfile.Update(
					in.Person.FirstName, in.Person.MiddleName,
					in.Person.LastName, in.Person.SecondLastName,
					in.Person.BirthDate, now,
				); err != nil {
					return validationError("invalid_person_profile", "invalid person profile", err)
				}
			}
		case domain.PartyTypeOrganization:
			if in.Person != nil {
				return validationError("party_type_immutable", "person_profile is not valid for ORGANIZATION", domain.ErrPartyTypeImmutable)
			}
			if in.Organization != nil {
				if existing.OrganizationProfile == nil {
					return validationError("invalid_organization_profile", "organization profile not found", domain.ErrInvalidOrganizationProfile)
				}
				if err := existing.OrganizationProfile.Update(
					in.Organization.LegalName, in.Organization.TradeName, in.Organization.TaxID, now,
				); err != nil {
					return validationError("invalid_organization_profile", "invalid organization profile", err)
				}
			}
		default:
			return validationError("invalid_party", "unsupported party_type", domain.ErrInvalidParty)
		}

		if err := s.repo.UpdateParty(ctx, existing.Party, existing.PersonProfile, existing.OrganizationProfile); err != nil {
			if errors.Is(err, domain.ErrPartyNotFound) {
				return notFoundError("party_not_found", "party not found", err)
			}
			return fmt.Errorf("update party: %w", err)
		}
		detail = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}
