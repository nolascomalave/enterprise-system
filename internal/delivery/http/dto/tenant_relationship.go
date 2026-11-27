package dto

import "time"

type InitiateRelationshipRequest struct {
	HoldingTenantID  string `json:"holding_tenant_id" binding:"required"`
	RelationshipType string `json:"relationship_type" binding:"required"`
}

type ConsumeInviteTokenRequest struct {
	InviteCode string `json:"invite_code" binding:"required"`
}

type RelationshipReasonRequest struct {
	Reason string `json:"reason"`
}

type EmitInviteTokenResponse struct {
	InviteCode string    `json:"invite_code"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type TenantRelationshipResponse struct {
	ID                 string     `json:"id"`
	TenantIDHolding    string     `json:"tenant_id_holding"`
	TenantIDSubsidiary string     `json:"tenant_id_subsidiary"`
	RelationshipType   string     `json:"relationship_type"`
	Status             string     `json:"status"`
	RequestedAt        time.Time  `json:"requested_at"`
	ApprovedAt         *time.Time `json:"approved_at,omitempty"`
	RejectedAt         *time.Time `json:"rejected_at,omitempty"`
	CanceledAt         *time.Time `json:"canceled_at,omitempty"`
	RevokedAt          *time.Time `json:"revoked_at,omitempty"`
	EndsAt             *time.Time `json:"ends_at,omitempty"`
	RejectionReason    string     `json:"rejection_reason,omitempty"`
	RevocationReason   string     `json:"revocation_reason,omitempty"`
}

type TenantRelationshipEnvelope struct {
	Data TenantRelationshipResponse `json:"data"`
}

type RelationshipDetailResponse struct {
	ID                 string     `json:"id"`
	HoldingTenantID    string     `json:"holding_tenant_id"`
	HoldingName        string     `json:"holding_name"`
	SubsidiaryTenantID string     `json:"subsidiary_tenant_id"`
	SubsidiaryName     string     `json:"subsidiary_name"`
	Status             string     `json:"status"`
	RelationshipType   string     `json:"relationship_type"`
	RequestedAt        time.Time  `json:"requested_at"`
	ApprovedAt         *time.Time `json:"approved_at,omitempty"`
	RejectedAt         *time.Time `json:"rejected_at,omitempty"`
	RejectionReason    string     `json:"rejection_reason,omitempty"`
	CancellationReason string     `json:"cancellation_reason,omitempty"`
	RevokedAt          *time.Time `json:"revoked_at,omitempty"`
	RevocationReason   string     `json:"revocation_reason,omitempty"`
	TokenEmittedAt     *time.Time `json:"token_emitted_at,omitempty"`
	EndsAt             *time.Time `json:"ends_at,omitempty"`
}

type RelationshipDetailEnvelope struct {
	Data RelationshipDetailResponse `json:"data"`
}

type RelationshipDetailListEnvelope struct {
	Data []RelationshipDetailResponse `json:"data"`
}

type EmitInviteTokenEnvelope struct {
	Data EmitInviteTokenResponse `json:"data"`
}
