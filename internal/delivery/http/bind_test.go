package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"enterprise-system/internal/common/apperror"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type bindTestProfile struct {
	FirstName string `json:"first_name" binding:"required"`
}

type bindTestRequest struct {
	Email    string           `json:"email" binding:"required,email"`
	Password string           `json:"password" binding:"required,min=8"`
	Profile  *bindTestProfile `json:"profile" binding:"required"`
}

func bindTestContext(body string) *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

func TestBindAndValidateReturnsFieldDetails(t *testing.T) {
	var request bindTestRequest
	err := BindAndValidate(bindTestContext(`{"email":"not-an-email","password":"short","profile":{}}`), &request)

	require.Error(t, err)
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, apperror.TypeValidation, appErr.Type)
	assert.Equal(t, "validation_failed", appErr.Code)
	assert.Equal(t, "Datos inválidos", appErr.Message)
	assert.Equal(t, "formato inválido", appErr.Details["email"])
	assert.Equal(t, "mínimo 8 caracteres", appErr.Details["password"])
	assert.Equal(t, "es requerido", appErr.Details["profile.first_name"])
}

func TestBindAndValidateRequiredFields(t *testing.T) {
	var request bindTestRequest
	err := BindAndValidate(bindTestContext(`{}`), &request)

	require.Error(t, err)
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, "es requerido", appErr.Details["email"])
	assert.Equal(t, "es requerido", appErr.Details["password"])
	assert.Equal(t, "es requerido", appErr.Details["profile"])
}

func TestBindAndValidateMalformedJSON(t *testing.T) {
	var request bindTestRequest
	err := BindAndValidate(bindTestContext(`{"email":`), &request)

	require.Error(t, err)
	var appErr *apperror.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, "validation_failed", appErr.Code)
	assert.Equal(t, "formato inválido", appErr.Details["body"])
}

func TestBindOptionalAndValidateAllowsEmptyBody(t *testing.T) {
	var request bindTestRequest
	err := BindOptionalAndValidate(bindTestContext(``), &request)
	require.NoError(t, err)
}

func TestBindAndValidateErrorIsSerializableWithDetails(t *testing.T) {
	var request bindTestRequest
	err := BindAndValidate(bindTestContext(`{}`), &request)
	require.Error(t, err)

	var appErr *apperror.AppError
	require.True(t, errors.As(err, &appErr))
	payload, marshalErr := json.Marshal(APIError{
		Error: appErr.Message, Code: appErr.Code, Details: appErr.Details,
	})
	require.NoError(t, marshalErr)
	assert.Contains(t, string(payload), `"details"`)
	assert.Contains(t, string(payload), `"email":"es requerido"`)
}
