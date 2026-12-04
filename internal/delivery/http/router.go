package http

import (
	"net/http"
	"time"

	_ "enterprise-system/docs"
	"enterprise-system/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type Dependencies struct {
	PartyUseCase              PartyUseCase
	AuthUseCase               AuthUseCase
	AccountUseCase            AccountUseCase
	MFAUseCase                MFAUseCase
	OnboardingUseCase         OnboardingUseCase
	OrgStructureUseCase       OrgStructureUseCase
	MergePartiesUseCase       MergePartiesUseCase
	DocumentUseCase           DocumentUseCase
	PartyNameUseCase          PartyNameUseCase
	LocationUseCase           LocationUseCase
	IdentityUseCase           IdentityUseCase
	DepartmentMDMUseCase      DepartmentMDMUseCase
	OAuthUseCase              OAuthUseCase
	CatalogUseCase            CatalogUseCase
	RBACUseCase               RBACUseCase
	TenantRelationshipUseCase TenantRelationshipUseCase
	PreferencesUseCase        PreferencesUseCase
	DashboardUseCase          DashboardUseCase
	ClientApplicationsUseCase ClientApplicationsUseCase
	NotificationUseCase       NotificationUseCase
	NotificationStream        NotificationStream
	PlatformAdminKey          string
	TokenManager              *auth.Manager
	SessionBlocklist          auth.SessionBlocklist
	RedisClient               *redis.Client

	CookieSecure   bool
	RefreshTTL     time.Duration
	AuthRateLimit  int
	AuthRateWindow time.Duration
	TrustedProxies []string
	AllowedOrigins []string
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	if err := router.SetTrustedProxies(deps.TrustedProxies); err != nil {
		// A bad proxy configuration must not silently trust arbitrary clients.
		_ = router.SetTrustedProxies(nil)
	}
	router.Use(
		CORS(deps.AllowedOrigins),
		gin.Logger(),
		gin.CustomRecovery(func(c *gin.Context, _ any) {
			c.AbortWithStatusJSON(http.StatusInternalServerError, APIError{
				Error: "internal server error",
				Code:  "internal_error",
			})
		}),
		SecurityHeaders(),
		LocaleMiddleware(),
		ErrorMiddleware(),
	)

	if deps.AuthRateLimit <= 0 {
		deps.AuthRateLimit = 5
	}
	if deps.AuthRateWindow <= 0 {
		deps.AuthRateWindow = time.Minute
	}
	newLimiter := func(prefix string, limit int, window time.Duration) *RateLimiter {
		if deps.RedisClient != nil {
			return NewRedisRateLimiter(deps.RedisClient, prefix, limit, window)
		}
		return NewRateLimiter(limit, window)
	}
	loginLimiter := newLimiter("login", deps.AuthRateLimit, deps.AuthRateWindow)
	refreshLimiter := newLimiter("refresh", deps.AuthRateLimit, deps.AuthRateWindow)
	twoFALimiter := newLimiter("2fa", deps.AuthRateLimit, deps.AuthRateWindow)
	forgotLimiter := newLimiter("forgot-password", deps.AuthRateLimit, deps.AuthRateWindow)
	resetLimiter := newLimiter("reset-password", deps.AuthRateLimit, deps.AuthRateWindow)
	otpLimiter := newLimiter("request-otp", deps.AuthRateLimit, deps.AuthRateWindow)
	totpLimiter := newLimiter("totp", deps.AuthRateLimit, deps.AuthRateWindow)
	onboardingLimiter := newLimiter("onboarding", 3, time.Hour)
	platformAdminLimiter := newLimiter("platform-admin", deps.AuthRateLimit, deps.AuthRateWindow)
	oauthTokenLimiter := newLimiter("oauth-token", deps.AuthRateLimit, deps.AuthRateWindow)

	authHandler := NewAuthHandler(deps.AuthUseCase, deps.CookieSecure, deps.RefreshTTL)
	accountHandler := NewAccountHandler(deps.AccountUseCase)
	onboardingHandler := NewOnboardingHandler(deps.OnboardingUseCase)
	orgHandler := NewOrgHandler(deps.OrgStructureUseCase, deps.CatalogUseCase)
	mergeHandler := NewMergeHandler(deps.MergePartiesUseCase)
	documentHandler := NewDocumentHandler(deps.DocumentUseCase)
	partyNameHandler := NewPartyNameHandler(deps.PartyNameUseCase)
	locationHandler := NewLocationHandler(deps.LocationUseCase)
	identityHandler := NewIdentityHandler(deps.IdentityUseCase)
	departmentMDMHandler := NewDepartmentMDMHandler(deps.DepartmentMDMUseCase)
	oauthHandler := NewOAuthHandler(deps.OAuthUseCase)
	catalogHandler := NewCatalogHandler(deps.CatalogUseCase)
	rbacHandler := NewRBACHandler(deps.RBACUseCase)
	tenantRelationshipHandler := NewTenantRelationshipHandler(deps.TenantRelationshipUseCase)
	preferencesHandler := NewPreferencesHandler(deps.PreferencesUseCase)
	dashboardHandler := NewDashboardHandler(deps.DashboardUseCase)
	clientApplicationsHandler := NewClientApplicationsHandler(deps.ClientApplicationsUseCase)

	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	api := router.Group("/api/v1")
	api.GET("/health", Health)
	api.GET("/locations", locationHandler.List)
	api.POST("/oauth/token", RateLimit(oauthTokenLimiter), oauthHandler.Token)
	api.POST("/client-applications/first-party",
		RateLimit(platformAdminLimiter), PlatformAdminMiddleware(deps.PlatformAdminKey), oauthHandler.CreateFirstPartyApplication)
	api.GET("/identity-document-types", catalogHandler.ListIdentityDocumentTypes)
	api.GET("/role-types", catalogHandler.ListRoleTypes)

	authRoutes := api.Group("/auth")
	{
		authRoutes.POST("/login", RateLimit(loginLimiter), authHandler.Login)
		authRoutes.POST("/refresh", RateLimit(refreshLimiter), authHandler.Refresh)
		authRoutes.POST("/2fa/verify", RateLimit(twoFALimiter), authHandler.Verify2FA)
		authRoutes.POST("/logout", authHandler.Logout)
		authRoutes.POST("/forgot-password", RateLimit(forgotLimiter), accountHandler.ForgotPassword)
		authRoutes.POST("/reset-password", RateLimit(resetLimiter), accountHandler.ResetPassword)
	}

	api.POST("/onboarding/register", RateLimit(onboardingLimiter), onboardingHandler.Register)

	// MFA endpoints are authenticated but intentionally exempt from RBAC: they
	// operate on the caller's own credentials and must not require an app scope.
	if deps.MFAUseCase != nil {
		mfaHandler := NewMFAHandler(deps.MFAUseCase)
		mfaRoutes := api.Group("")
		mfaRoutes.Use(TenantMiddleware(deps.TokenManager, deps.SessionBlocklist))
		{
			mfaRoutes.PUT("/auth/mfa-preferences", mfaHandler.UpdatePreferences)
			mfaRoutes.POST("/auth/request-otp", RateLimit(otpLimiter), mfaHandler.RequestSecurityCode)
			mfaRoutes.POST("/auth/totp/setup", RateLimit(totpLimiter), mfaHandler.SetupTOTP)
			mfaRoutes.POST("/auth/totp/verify", RateLimit(totpLimiter), mfaHandler.VerifyTOTP)
		}
	}

	// Notifications are user-scoped and authenticated, but not RBAC-gated:
	// the JWT already identifies the tenant, user and stream ownership.
	if deps.NotificationUseCase != nil {
		notificationHandler := NewNotificationHandler(deps.NotificationUseCase, deps.NotificationStream)
		notificationRoutes := api.Group("")
		notificationRoutes.Use(TenantMiddleware(deps.TokenManager, deps.SessionBlocklist))
		{
			notificationRoutes.GET("/notifications/stream", notificationHandler.Stream)
			notificationRoutes.GET("/notifications", notificationHandler.List)
			notificationRoutes.PUT("/notifications/:id/read", notificationHandler.MarkRead)
		}
	}

	partyHandler := NewPartyHandler(deps.PartyUseCase)
	protected := api.Group("")
	protected.Use(TenantMiddleware(deps.TokenManager, deps.SessionBlocklist))
	if deps.RBACUseCase != nil {
		protected.Use(RBACMiddleware(deps.RBACUseCase))
	}
	{
		protected.POST("/parties", partyHandler.Create)
		protected.GET("/parties", partyHandler.List)
		protected.GET("/parties/:id", partyHandler.GetByID)
		protected.PUT("/parties/:id", partyHandler.Update)
		protected.POST("/parties/merge", mergeHandler.Merge)
		protected.POST("/jobs", orgHandler.CreateJob)
		protected.GET("/jobs", orgHandler.ListJobs)
		protected.GET("/job-families", orgHandler.ListJobFamilies)
		protected.PUT("/jobs/:id", orgHandler.UpdateJob)
		protected.POST("/departments", orgHandler.CreateDepartment)
		protected.GET("/departments", orgHandler.ListDepartments)
		protected.GET("/departments/:id", orgHandler.GetDepartmentByID)
		protected.GET("/departments/:id/groups", orgHandler.GetDepartmentGroups)
		protected.POST("/departments/:id/groups", orgHandler.AssignDepartmentToGroup)
		protected.POST("/departments/:id/contacts", departmentMDMHandler.AddContact)
		protected.POST("/departments/:id/addresses", departmentMDMHandler.AddAddress)
		protected.GET("/corporate-groups", orgHandler.ListCorporateGroups)
		protected.POST("/corporate-groups", orgHandler.CreateCorporateGroup)
		protected.POST("/employees", orgHandler.CreateEmployee)
		protected.GET("/employees", orgHandler.ListEmployees)
		protected.GET("/employees/:id", orgHandler.GetEmployeeByID)
		protected.POST("/documents", documentHandler.Create)
		protected.POST("/parties/:id/names", partyNameHandler.Create)
		protected.PUT("/parties/:id/names/:name_id/validity", partyNameHandler.UpdateValidity)
		protected.POST("/parties/:id/nationalities", identityHandler.AddNationality)
		protected.POST("/parties/:id/identity-documents", identityHandler.AddIdentityDocument)
		protected.GET("/client-applications", clientApplicationsHandler.List)
		protected.POST("/client-applications", oauthHandler.CreateClientApplication)
		protected.GET("/platform/status", oauthHandler.PlatformStatus)
		protected.GET("/rbac/my-permissions", rbacHandler.MyPermissions)
		protected.GET("/rbac/my-menu", rbacHandler.MyMenu)
		protected.GET("/tenant-relationships", tenantRelationshipHandler.ListRelationships)
		protected.GET("/tenant-relationships/:id", tenantRelationshipHandler.GetRelationshipByID)
		protected.POST("/tenant-relationships/initiate", tenantRelationshipHandler.Initiate)
		protected.POST("/tenant-relationships/consume-token", tenantRelationshipHandler.ConsumeToken)
		protected.POST("/tenant-relationships/:id/emit-token", tenantRelationshipHandler.EmitToken)
		protected.POST("/tenant-relationships/:id/reject", tenantRelationshipHandler.Reject)
		protected.POST("/tenant-relationships/:id/cancel", tenantRelationshipHandler.Cancel)
		protected.POST("/tenant-relationships/:id/revoke", tenantRelationshipHandler.Revoke)
		protected.POST("/auth/change-password", accountHandler.ChangePassword)
		protected.GET("/dashboard/summary", dashboardHandler.GetSummary)
		protected.GET("/users/me/preferences", preferencesHandler.Get)
		protected.PUT("/users/me/preferences", preferencesHandler.Update)
	}

	return router
}
