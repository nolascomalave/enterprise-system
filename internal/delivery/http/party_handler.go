package http

import (
	"context"
	"net/http"

	"enterprise-system/internal/common/apperror"
	"enterprise-system/internal/delivery/http/dto"
	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/usecase"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type PartyUseCase interface {
	Create(ctx context.Context, in usecase.CreatePartyInput) (*domain.PartyDetail, error)
	Get(ctx context.Context, tenantID, partyID uuid.UUID) (*domain.PartyDetail, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Party, error)
	Update(ctx context.Context, in usecase.UpdatePartyInput) (*domain.PartyDetail, error)
}

type PartyHandler struct {
	uc PartyUseCase
}

func NewPartyHandler(uc PartyUseCase) *PartyHandler {
	return &PartyHandler{uc: uc}
}

// Create godoc
// @Summary      Create a party
// @Description  Creates an INDIVIDUAL or ORGANIZATION party with its required profile.
// @Tags         Parties
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dto.CreatePartyRequest true "Party and profile data"
// @Success      201 {object} dto.PartyEnvelope
// @Failure      400 {object} dto.ErrorResponse
// @Failure      401 {object} dto.ErrorResponse
// @Failure      409 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /parties [post]
func (h *PartyHandler) Create(c *gin.Context) {
	var request dto.CreatePartyRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.Error(badRequestError(err))
		return
	}

	sessionContext, ok := enttenant.SessionContextFrom(c.Request.Context())
	if !ok {
		c.Error(unauthorizedError(ErrUnauthorized))
		return
	}

	input := usecase.CreatePartyInput{
		TenantID:    sessionContext.TenantID,
		PartyType:   domain.PartyType(request.PartyType),
		DisplayName: request.DisplayName,
	}
	if request.PersonProfile != nil {
		input.Person = &usecase.CreatePersonProfileInput{
			FirstName:      request.PersonProfile.FirstName,
			MiddleName:     request.PersonProfile.MiddleName,
			LastName:       request.PersonProfile.LastName,
			SecondLastName: request.PersonProfile.SecondLastName,
			BirthDate:      request.PersonProfile.BirthDate,
		}
	}
	if request.OrganizationProfile != nil {
		input.Organization = &usecase.CreateOrganizationProfileInput{
			LegalName: request.OrganizationProfile.LegalName,
			TradeName: request.OrganizationProfile.TradeName,
			TaxID:     request.OrganizationProfile.TaxID,
		}
	}

	detail, err := h.uc.Create(c.Request.Context(), input)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": dto.NewPartyResponse(detail)})
}

// GetByID godoc
// @Summary      Get a party by ID
// @Description  Returns the party and its profile inside the authenticated tenant.
// @Tags         Parties
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Party UUID"
// @Success      200 {object} dto.PartyEnvelope
// @Failure      400 {object} dto.ErrorResponse
// @Failure      401 {object} dto.ErrorResponse
// @Failure      404 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /parties/{id} [get]
func (h *PartyHandler) GetByID(c *gin.Context) {
	partyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.Error(apperror.NewValidation("invalid_party_id", "invalid party id", err))
		return
	}

	sessionContext, ok := enttenant.SessionContextFrom(c.Request.Context())
	if !ok {
		c.Error(unauthorizedError(ErrUnauthorized))
		return
	}

	detail, err := h.uc.Get(c.Request.Context(), sessionContext.TenantID, partyID)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": dto.NewPartyResponse(detail)})
}

// Update godoc
// @Summary      Update a party
// @Description  Updates the party display name and its 1:1 profile. party_type is immutable and MERGED parties cannot be edited.
// @Tags         Parties
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Party UUID"
// @Param        request body dto.UpdatePartyRequest true "Party and profile data"
// @Success      200 {object} dto.PartyEnvelope
// @Failure      400 {object} dto.ErrorResponse
// @Failure      401 {object} dto.ErrorResponse
// @Failure      404 {object} dto.ErrorResponse
// @Failure      409 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /parties/{id} [put]
func (h *PartyHandler) Update(c *gin.Context) {
	partyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.Error(apperror.NewValidation("invalid_party_id", "invalid party id", err))
		return
	}

	sessionContext, ok := enttenant.SessionContextFrom(c.Request.Context())
	if !ok {
		c.Error(unauthorizedError(ErrUnauthorized))
		return
	}

	var request dto.UpdatePartyRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.Error(badRequestError(err))
		return
	}

	input := usecase.UpdatePartyInput{
		TenantID: sessionContext.TenantID, PartyID: partyID,
		DisplayName: request.DisplayName,
	}
	if request.PartyType != "" {
		partyType := domain.PartyType(request.PartyType)
		if !partyType.Valid() {
			c.Error(apperror.NewValidation("invalid_party_type", "invalid party_type", domain.ErrInvalidParty))
			return
		}
		input.PartyType = &partyType
	}
	if request.PersonProfile != nil {
		input.Person = &usecase.UpdatePersonProfileInput{
			FirstName:      request.PersonProfile.FirstName,
			MiddleName:     request.PersonProfile.MiddleName,
			LastName:       request.PersonProfile.LastName,
			SecondLastName: request.PersonProfile.SecondLastName,
			BirthDate:      request.PersonProfile.BirthDate,
		}
	}
	if request.OrganizationProfile != nil {
		input.Organization = &usecase.UpdateOrganizationProfileInput{
			LegalName: request.OrganizationProfile.LegalName,
			TradeName: request.OrganizationProfile.TradeName,
			TaxID:     request.OrganizationProfile.TaxID,
		}
	}

	detail, err := h.uc.Update(c.Request.Context(), input)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, dto.PartyEnvelope{Data: dto.NewPartyResponse(detail)})
}

// List godoc
// @Summary      List active parties
// @Description  Lists ACTIVE parties for the authenticated tenant.
// @Tags         Parties
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} dto.PartyListEnvelope
// @Failure      401 {object} dto.ErrorResponse
// @Failure      500 {object} dto.ErrorResponse
// @Router       /parties [get]
func (h *PartyHandler) List(c *gin.Context) {
	sessionContext, ok := enttenant.SessionContextFrom(c.Request.Context())
	if !ok {
		c.Error(unauthorizedError(ErrUnauthorized))
		return
	}

	parties, err := h.uc.List(c.Request.Context(), sessionContext.TenantID)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": dto.NewPartyListResponse(parties)})
}
