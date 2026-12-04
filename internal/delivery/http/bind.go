package http

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode"

	"enterprise-system/internal/common/apperror"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// BindAndValidate binds JSON and returns a validation AppError with a
// field->message details map. Handlers only need to call c.Error(err).
func BindAndValidate(c *gin.Context, dto any) error {
	if err := c.ShouldBindJSON(dto); err != nil {
		return validationErrorFromBind(dto, err)
	}
	return nil
}

// BindOptionalAndValidate ignores an empty body but validates any body present.
func BindOptionalAndValidate(c *gin.Context, dto any) error {
	if err := c.ShouldBindJSON(dto); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return validationErrorFromBind(dto, err)
	}
	return nil
}

func validationErrorFromBind(dto any, err error) error {
	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) {
		details := make(map[string]string, len(validationErrors))
		for _, fieldErr := range validationErrors {
			details[jsonFieldPath(dto, fieldErr.StructNamespace())] = validationMessage(fieldErr)
		}
		if len(details) == 0 {
			details["body"] = "formato inválido"
		}
		return apperror.NewValidation("validation_failed", "Datos inválidos", err).WithDetails(details)
	}

	details := map[string]string{"body": "formato inválido"}
	if errors.Is(err, io.EOF) {
		details["body"] = "es requerido"
	}
	return apperror.NewValidation("validation_failed", "Datos inválidos", err).WithDetails(details)
}

func validationMessage(fieldErr validator.FieldError) string {
	switch fieldErr.Tag() {
	case "required":
		return "es requerido"
	case "email", "uuid", "url", "uri":
		return "formato inválido"
	case "min":
		return fmt.Sprintf("mínimo %s caracteres", fieldErr.Param())
	case "max":
		return fmt.Sprintf("máximo %s caracteres", fieldErr.Param())
	case "oneof":
		return "debe ser uno de: " + strings.ReplaceAll(fieldErr.Param(), " ", ", ")
	case "gte", "lte":
		return "fuera de rango"
	case "len":
		return "longitud inválida"
	case "numeric":
		return "debe ser numérico"
	default:
		return "valor inválido"
	}
}

// jsonFieldPath converts validator's StructNamespace into the JSON field path
// the frontend uses, for example PersonProfile.FirstName -> person_profile.first_name.
func jsonFieldPath(dto any, namespace string) string {
	parts := strings.Split(namespace, ".")
	if len(parts) <= 1 {
		if len(parts) == 1 {
			return toSnakeCase(parts[0])
		}
		return "body"
	}

	typ := reflect.TypeOf(dto)
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	path := make([]string, 0, len(parts)-1)
	for _, fieldName := range parts[1:] {
		fieldName = strings.TrimSpace(fieldName)
		if fieldName == "" {
			continue
		}
		for typ != nil && (typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array) {
			typ = typ.Elem()
		}
		if typ == nil || typ.Kind() != reflect.Struct {
			path = append(path, toSnakeCase(fieldName))
			typ = nil
			continue
		}
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			path = append(path, toSnakeCase(fieldName))
			typ = nil
			continue
		}
		tag := field.Tag.Get("json")
		tagName := strings.Split(tag, ",")[0]
		if tagName == "" || tagName == "-" {
			tagName = toSnakeCase(field.Name)
		}
		path = append(path, tagName)
		typ = field.Type
	}
	if len(path) == 0 {
		return "body"
	}
	return strings.Join(path, ".")
}

func toSnakeCase(value string) string {
	if value == "" {
		return value
	}
	var b strings.Builder
	b.Grow(len(value) + 4)
	for i, r := range value {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
