package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"enterprise-system/internal/auth"
	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/usecase"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

type fakePartyUseCase struct {
	detail       *domain.PartyDetail
	list         []*domain.Party
	createErr    error
	getErr       error
	listErr      error
	updateErr    error
	createInput  usecase.CreatePartyInput
	updateInput  usecase.UpdatePartyInput
	gotTenant    uuid.UUID
	gotPartyID   uuid.UUID
	gotSession   enttenant.SessionContext
	gotSessionOK bool
}

func (f *fakePartyUseCase) Create(ctx context.Context, in usecase.CreatePartyInput) (*domain.PartyDetail, error) {
	f.createInput = in
	f.gotSession, f.gotSessionOK = enttenant.SessionContextFrom(ctx)
	if f.createErr != nil {
		return nil, f.createErr
	}
	return f.detail, nil
}

func (f *fakePartyUseCase) Get(ctx context.Context, tenantID, partyID uuid.UUID) (*domain.PartyDetail, error) {
	f.gotTenant = tenantID
	f.gotPartyID = partyID
	f.gotSession, f.gotSessionOK = enttenant.SessionContextFrom(ctx)
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.detail, nil
}

func (f *fakePartyUseCase) Update(ctx context.Context, in usecase.UpdatePartyInput) (*domain.PartyDetail, error) {
	f.updateInput = in
	f.gotTenant = in.TenantID
	f.gotPartyID = in.PartyID
	f.gotSession, f.gotSessionOK = enttenant.SessionContextFrom(ctx)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	if f.detail != nil && f.detail.Party != nil {
		f.detail.Party.DisplayName = in.DisplayName
	}
	return f.detail, nil
}

func (f *fakePartyUseCase) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Party, error) {
	f.gotTenant = tenantID
	f.gotSession, f.gotSessionOK = enttenant.SessionContextFrom(ctx)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.list, nil
}

func testAuthManager(t *testing.T) *auth.Manager {
	t.Helper()
	manager, err := auth.NewManager(auth.Config{
		Secret:     []byte("01234567890123456789012345678901"),
		Issuer:     "enterprise-system",
		AccessTTL:  15 * time.Minute,
		RefreshTTL: 24 * time.Hour,
		TempTTL:    5 * time.Minute,
		BcryptCost: 4,
		Now:        time.Now,
	})
	require.NoError(t, err)
	return manager
}

func accessToken(t *testing.T, manager *auth.Manager, tenantID, userID, sessionID uuid.UUID) string {
	t.Helper()
	token, err := manager.IssueAccessToken(tenantID, userID, sessionID)
	require.NoError(t, err)
	return token
}

func testPartyDetail(tenantID uuid.UUID) *domain.PartyDetail {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	party := &domain.Party{
		ID: uuid.New(), TenantID: tenantID, PartyType: domain.PartyTypeIndividual,
		DisplayName: "Jane Doe", RecordStatus: domain.PartyRecordStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	person := &domain.PersonProfile{
		ID: uuid.New(), TenantID: tenantID, PartyID: party.ID,
		FirstName: "Jane", LastName: "Doe", CreatedAt: now, UpdatedAt: now,
	}
	return &domain.PartyDetail{Party: party, PersonProfile: person}
}

func requestWithToken(router *gin.Engine, method, path string, body []byte, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	return body
}

func TestCreateParty(t *testing.T) {
	tenantID := uuid.New()
	userID := uuid.New()
	sessionID := uuid.New()
	manager := testAuthManager(t)
	uc := &fakePartyUseCase{detail: testPartyDetail(tenantID)}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, userID, sessionID)

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties",
		[]byte(`{"party_type":"INDIVIDUAL","display_name":"Jane Doe","person_profile":{"first_name":"Jane","last_name":"Doe"}}`),
		token)

	require.Equal(t, http.StatusCreated, recorder.Code)
	body := decodeBody(t, recorder)
	data := body["data"].(map[string]any)
	assert.Equal(t, "Jane Doe", data["display_name"])
	assert.Equal(t, "INDIVIDUAL", data["party_type"])
	person := data["person_profile"].(map[string]any)
	assert.Equal(t, "Jane", person["first_name"])

	assert.Equal(t, tenantID, uc.createInput.TenantID)
	assert.True(t, uc.gotSessionOK)
	assert.Equal(t, tenantID, uc.gotSession.TenantID)
	assert.Equal(t, userID, uc.gotSession.UserID)
	assert.Equal(t, sessionID, uc.gotSession.SessionID)
}

func TestCreatePartyRequiresBearerToken(t *testing.T) {
	manager := testAuthManager(t)
	router := NewRouter(Dependencies{PartyUseCase: &fakePartyUseCase{detail: testPartyDetail(uuid.New())}, TokenManager: manager})

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties", []byte(`{}`), "")

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	body := decodeBody(t, recorder)
	assert.Equal(t, "unauthorized", body["code"])
}

func TestCreatePartyRejectsInvalidToken(t *testing.T) {
	manager := testAuthManager(t)
	router := NewRouter(Dependencies{PartyUseCase: &fakePartyUseCase{detail: testPartyDetail(uuid.New())}, TokenManager: manager})

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties", []byte(`{}`), "invalid-token")

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func TestCreatePartyInvalidBody(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	router := NewRouter(Dependencies{PartyUseCase: &fakePartyUseCase{detail: testPartyDetail(tenantID)}, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties",
		[]byte(`{"party_type":"OTHER","display_name":"Jane"}`), token)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	body := decodeBody(t, recorder)
	assert.Equal(t, "validation_failed", body["code"])
	details := body["details"].(map[string]any)
	assert.Contains(t, details, "party_type")
}

func TestGetParty(t *testing.T) {
	tenantID := uuid.New()
	detail := testPartyDetail(tenantID)
	manager := testAuthManager(t)
	uc := &fakePartyUseCase{detail: detail}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodGet, "/api/v1/parties/"+detail.Party.ID.String(), nil, token)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, tenantID, uc.gotTenant)
	assert.Equal(t, detail.Party.ID, uc.gotPartyID)
	assert.True(t, uc.gotSessionOK)
	body := decodeBody(t, recorder)
	data := body["data"].(map[string]any)
	assert.Equal(t, detail.Party.ID.String(), data["id"])
}

func TestGetPartyInvalidID(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	router := NewRouter(Dependencies{PartyUseCase: &fakePartyUseCase{detail: testPartyDetail(tenantID)}, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodGet, "/api/v1/parties/not-a-uuid", nil, token)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestGetPartyNotFound(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	uc := &fakePartyUseCase{getErr: domain.ErrPartyNotFound}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodGet, "/api/v1/parties/"+uuid.New().String(), nil, token)

	assert.Equal(t, http.StatusNotFound, recorder.Code)
	body := decodeBody(t, recorder)
	assert.Equal(t, "not_found", body["code"])
}

func TestListParties(t *testing.T) {
	tenantID := uuid.New()
	party := testPartyDetail(tenantID).Party
	manager := testAuthManager(t)
	uc := &fakePartyUseCase{list: []*domain.Party{party}}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodGet, "/api/v1/parties", nil, token)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, tenantID, uc.gotTenant)
	body := decodeBody(t, recorder)
	data := body["data"].([]any)
	require.Len(t, data, 1)
	assert.Equal(t, party.ID.String(), data[0].(map[string]any)["id"])
}

func TestErrorMappingConflict(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	uc := &fakePartyUseCase{createErr: domain.ErrAlreadyDeleted}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties",
		[]byte(`{"party_type":"INDIVIDUAL","display_name":"Jane","person_profile":{"first_name":"Jane","last_name":"Doe"}}`),
		token)

	assert.Equal(t, http.StatusConflict, recorder.Code)
	body := decodeBody(t, recorder)
	assert.Equal(t, "conflict", body["code"])
}

func TestErrorMappingInternal(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	uc := &fakePartyUseCase{createErr: errors.New("database exploded")}
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodPost, "/api/v1/parties",
		[]byte(`{"party_type":"INDIVIDUAL","display_name":"Jane","person_profile":{"first_name":"Jane","last_name":"Doe"}}`),
		token)

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	body := decodeBody(t, recorder)
	assert.Equal(t, "internal_error", body["code"])
	assert.Equal(t, "internal server error", body["error"])
}

func TestMFARoutesUseJWTOWithoutRBACScope(t *testing.T) {
	manager := testAuthManager(t)
	tenantID, userID := uuid.New(), uuid.New()
	mfa := &fakeMFAUseCase{
		setupResult: &usecase.SetupTOTPResult{
			Secret: "JBSWY3DPEHPK3PXP", OTPAuthURL: "otpauth://totp/enterprise-system:user@example.com",
		},
		verifyResult: &usecase.VerifyTOTPResult{BackupCodes: []string{"A1B2-C3D4"}},
	}
	router := NewRouter(Dependencies{MFAUseCase: mfa, TokenManager: manager})
	token := accessToken(t, manager, tenantID, userID, uuid.New())

	recorder := requestWithToken(router, http.MethodPut, "/api/v1/auth/mfa-preferences",
		[]byte(`{"enabled":true,"method":"EMAIL_OTP"}`), token)
	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Equal(t, 1, mfa.updateCalls)
	assert.Equal(t, tenantID, mfa.updateInput.TenantID)
	assert.Equal(t, userID, mfa.updateInput.PartyID)

	recorder = requestWithToken(router, http.MethodPost, "/api/v1/auth/request-otp",
		[]byte(`{"action":"CHANGE_PASSWORD"}`), token)
	require.Equal(t, http.StatusAccepted, recorder.Code)
	require.Equal(t, 1, mfa.requestCalls)
	assert.Equal(t, "CHANGE_PASSWORD", mfa.requestInput.Action)

	recorder = requestWithToken(router, http.MethodPost, "/api/v1/auth/totp/setup", nil, token)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, mfa.setupCalls)

	recorder = requestWithToken(router, http.MethodPost, "/api/v1/auth/totp/verify",
		[]byte(`{"code":"123456"}`), token)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, mfa.verifyCalls)
	assert.Equal(t, "123456", mfa.verifyCode)
}

func TestPreferencesRoutesUseRBACAndAppClientContext(t *testing.T) {
	manager := testAuthManager(t)
	tenantID, userID, appID := uuid.New(), uuid.New(), uuid.New()
	prefs := &fakePreferencesUseCase{getResult: &domain.UserPreferences{
		TenantID: tenantID, ClientApplicationID: appID,
		Preferences: map[string]any{"theme": "dark"},
	}}
	rbac := &fakeRBACUseCase{universe: &domain.PermissionUniverse{
		Functions: []string{"preferences:read", "preferences:write"},
	}}
	router := NewRouter(Dependencies{
		PreferencesUseCase: prefs, RBACUseCase: rbac, TokenManager: manager,
	})
	token := accessToken(t, manager, tenantID, userID, uuid.New())

	recorder := requestWithTokenAndApp(router, http.MethodGet, "/api/v1/users/me/preferences",
		nil, token, appID.String())
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, appID, prefs.getInput[2])

	recorder = requestWithTokenAndApp(router, http.MethodPut, "/api/v1/users/me/preferences",
		[]byte(`{"preferences":{"theme":"light"}}`), token, appID.String())
	require.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Equal(t, appID, prefs.updateInput[2])
	assert.Equal(t, "light", prefs.updatePrefs["theme"])
}

func TestDashboardSummaryRouteUsesRBAC(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	dashboard := &fakeDashboardUseCase{summary: &domain.DashboardSummary{TotalParties: 3}}
	rbac := &fakeRBACUseCase{universe: &domain.PermissionUniverse{
		Functions: []string{"dashboard:read"},
	}}
	router := NewRouter(Dependencies{
		DashboardUseCase: dashboard, RBACUseCase: rbac, TokenManager: manager,
	})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithTokenAndApp(router, http.MethodGet, "/api/v1/dashboard/summary",
		nil, token, uuid.New().String())
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.True(t, dashboard.tenantSeen)
	assert.Equal(t, tenantID, dashboard.tenantID)
}

func TestClientApplicationsListRouteUsesRBAC(t *testing.T) {
	manager := testAuthManager(t)
	tenantID := uuid.New()
	apps := &fakeClientApplicationsUseCase{apps: []*domain.ClientApplication{{
		ID: uuid.New(), TenantID: &tenantID, Name: "Web", ClientID: "web", IsActive: true,
	}}}
	rbac := &fakeRBACUseCase{universe: &domain.PermissionUniverse{
		Functions: []string{"settings:read"},
	}}
	router := NewRouter(Dependencies{
		ClientApplicationsUseCase: apps, RBACUseCase: rbac, TokenManager: manager,
	})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithTokenAndApp(router, http.MethodGet, "/api/v1/client-applications",
		nil, token, uuid.New().String())
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, tenantID, apps.tenantID)
}

func TestUpdateParty(t *testing.T) {
	tenantID, partyID := uuid.New(), uuid.New()
	detail := testPartyDetail(tenantID)
	detail.Party.ID = partyID
	uc := &fakePartyUseCase{detail: detail}
	manager := testAuthManager(t)
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodPut, "/api/v1/parties/"+partyID.String(),
		[]byte(`{"display_name":"Jane Smith","person_profile":{"first_name":"Janet","last_name":"Smith"}}`), token)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, tenantID, uc.updateInput.TenantID)
	assert.Equal(t, partyID, uc.updateInput.PartyID)
	assert.Equal(t, "Jane Smith", uc.updateInput.DisplayName)
	require.NotNil(t, uc.updateInput.Person)
	assert.Equal(t, "Janet", uc.updateInput.Person.FirstName)
	data := decodeBody(t, recorder)["data"].(map[string]any)
	assert.Equal(t, "Jane Smith", data["display_name"])
}

func TestUpdatePartyRejectsMergedParty(t *testing.T) {
	tenantID, partyID := uuid.New(), uuid.New()
	uc := &fakePartyUseCase{updateErr: domain.ErrPartyMerged}
	manager := testAuthManager(t)
	router := NewRouter(Dependencies{PartyUseCase: uc, TokenManager: manager})
	token := accessToken(t, manager, tenantID, uuid.New(), uuid.New())

	recorder := requestWithToken(router, http.MethodPut, "/api/v1/parties/"+partyID.String(),
		[]byte(`{"display_name":"Nope"}`), token)

	require.Equal(t, http.StatusConflict, recorder.Code)
}
