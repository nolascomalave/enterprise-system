package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/usecase"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeNotificationUseCase struct {
	listResult *usecase.NotificationListResult
	listErr    error
	markErr    error
	listLimit  int
	listOffset int
	markID     uuid.UUID
	listCalls  int
	markCalls  int
}

func (f *fakeNotificationUseCase) ListNotifications(ctx context.Context, tenantID, userID uuid.UUID, limit, offset int) (*usecase.NotificationListResult, error) {
	f.listCalls++
	f.listLimit, f.listOffset = limit, offset
	return f.listResult, f.listErr
}
func (f *fakeNotificationUseCase) MarkNotificationRead(ctx context.Context, tenantID, userID, notificationID uuid.UUID) error {
	f.markCalls++
	f.markID = notificationID
	return f.markErr
}

type fakeNotificationStream struct {
	messages <-chan []byte
	err      error
	channel  string
}

func (s *fakeNotificationStream) Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error) {
	s.channel = channel
	return s.messages, func() {}, s.err
}

func notificationTestRouter(uc NotificationUseCase, stream NotificationStream, sc enttenant.SessionContext) *gin.Engine {
	router := gin.New()
	router.Use(ErrorMiddleware())
	handler := NewNotificationHandler(uc, stream)
	group := router.Group("")
	group.Use(sessionContextMiddleware(sc))
	group.GET("/api/v1/notifications/stream", handler.Stream)
	group.GET("/api/v1/notifications", handler.List)
	group.PUT("/api/v1/notifications/:id/read", handler.MarkRead)
	return router
}

func TestListNotificationsEndpoint(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	uc := &fakeNotificationUseCase{listResult: &usecase.NotificationListResult{
		Notifications: []*domain.Notification{{
			ID: uuid.New(), Type: "RELATIONSHIP_INVITE", Title: "New invite",
			Body: "body", ResourceType: "tenant_relationship_invite", CreatedAt: now,
		}},
		Total: 1, Limit: 20, Offset: 0,
	}}
	router := notificationTestRouter(uc, &fakeNotificationStream{}, enttenant.SessionContext{TenantID: uuid.New(), UserID: uuid.New()})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications?limit=10&offset=2", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	body := decodeBody(t, recorder)
	data := body["data"].([]any)
	require.Len(t, data, 1)
	assert.Equal(t, "RELATIONSHIP_INVITE", data[0].(map[string]any)["type"])
	meta := body["meta"].(map[string]any)
	assert.Equal(t, float64(1), meta["total"])
	assert.Equal(t, 10, uc.listLimit)
	assert.Equal(t, 2, uc.listOffset)
}

func TestMarkNotificationReadEndpoint(t *testing.T) {
	uc := &fakeNotificationUseCase{}
	notificationID := uuid.New()
	router := notificationTestRouter(uc, &fakeNotificationStream{}, enttenant.SessionContext{TenantID: uuid.New(), UserID: uuid.New()})

	req := httptest.NewRequest(http.MethodPut, "/api/v1/notifications/"+notificationID.String()+"/read", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Equal(t, 1, uc.markCalls)
	assert.Equal(t, notificationID, uc.markID)
}

func TestNotificationEndpointsRequireSession(t *testing.T) {
	uc := &fakeNotificationUseCase{}
	router := notificationTestRouter(uc, &fakeNotificationStream{}, enttenant.SessionContext{})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.Equal(t, 0, uc.listCalls)
}

func TestNotificationStreamFiltersTargetedEvents(t *testing.T) {
	tenantID, userID, otherUser := uuid.New(), uuid.New(), uuid.New()
	targeted := []byte(`{"user_id":"` + userID.String() + `","title":"mine"}`)
	foreign := []byte(`{"user_id":"` + otherUser.String() + `","title":"theirs"}`)
	broadcast := []byte(`{"user_id":null,"title":"all"}`)

	uc := &fakeNotificationUseCase{}
	router := notificationTestRouter(uc, &fakeNotificationStream{}, enttenant.SessionContext{TenantID: tenantID, UserID: userID})

	assert.True(t, notificationVisibleTo(targeted, userID))
	assert.False(t, notificationVisibleTo(foreign, userID))
	assert.True(t, notificationVisibleTo(broadcast, userID))

	// The stream requires a session and uses the JWT tenant for the channel.
	messages := make(chan []byte, 1)
	stream := &fakeNotificationStream{messages: messages}
	router = notificationTestRouter(uc, stream, enttenant.SessionContext{TenantID: tenantID, UserID: userID})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/stream", nil).WithContext(ctx)
	recorder := httptest.NewRecorder()
	messages <- targeted
	router.ServeHTTP(recorder, req)

	assert.Equal(t, "tenant:"+tenantID.String()+":notifications", stream.channel)
	assert.Contains(t, recorder.Body.String(), "data:")
	assert.Contains(t, recorder.Body.String(), `"mine"`)
	assert.NotContains(t, recorder.Body.String(), `"theirs"`)
}

func TestNotificationStreamReturnsCORSHeaders(t *testing.T) {
	tenantID, userID := uuid.New(), uuid.New()
	messages := make(chan []byte, 1)
	stream := &fakeNotificationStream{messages: messages}
	manager := testAuthManager(t)
	router := NewRouter(Dependencies{
		NotificationUseCase: &fakeNotificationUseCase{},
		NotificationStream:  stream,
		TokenManager:        manager,
		AllowedOrigins:      []string{"https://flutter.example"},
	})
	token := accessToken(t, manager, tenantID, userID, uuid.New())

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/stream", nil).WithContext(ctx)
	req.Header.Set("Origin", "https://flutter.example")
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	messages <- []byte(`{"user_id":null,"title":"hello"}`)

	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "https://flutter.example", recorder.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "true", recorder.Header().Get("Access-Control-Allow-Credentials"))
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Headers"), "Authorization")
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Headers"), "X-App-Client-ID")
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Headers"), "Last-Event-ID")
	assert.Contains(t, recorder.Header().Get("Access-Control-Allow-Headers"), "Cache-Control")
	assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-transform")
	assert.Equal(t, "text/event-stream", recorder.Header().Get("Content-Type"))
	assert.Empty(t, recorder.Header().Get("Content-Encoding"), "SSE must not be gzip-compressed")
	assert.Contains(t, recorder.Body.String(), "data:")
}
