package api

import (
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/gregj77/GoWater/internal/models"
)

var requestValidator = newRequestValidator()

func newRequestValidator() *validator.Validate {
	v := validator.New()
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name := strings.SplitN(field.Tag.Get("json"), ",", 2)[0]
		if name == "" || name == "-" {
			return ""
		}
		return name
	})
	_ = v.RegisterValidation("notblank", validateNotBlank)
	_ = v.RegisterValidation("boilersetpoint", validateBoilerSetpoint)
	_ = v.RegisterValidation("configgroup", validateConfigGroup)
	return v
}

func validateNotBlank(field validator.FieldLevel) bool {
	value := field.Field()
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return true // required reports nil
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.String {
		return strings.TrimSpace(value.String()) != ""
	}
	return true
}

func validateBoilerSetpoint(field validator.FieldLevel) bool {
	if field.Field().String() == "" {
		return true // required reports empty
	}
	_, ok := models.LookupBoilerSetpoint(field.Field().String())
	return ok
}

func validateConfigGroup(field validator.FieldLevel) bool {
	value := field.Field()
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return true // required reports nil
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.String || strings.TrimSpace(value.String()) == "" {
		return true // notblank reports blank
	}
	return models.IsConfigGroup(value.String())
}

func validateRequest(w http.ResponseWriter, request any) bool {
	err := requestValidator.Struct(request)
	if err == nil {
		return true
	}

	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) {
		writeProblem(w, http.StatusInternalServerError, "Validation configuration error", "The request validator failed unexpectedly.")
		return false
	}

	fields := make([]FieldError, 0, len(validationErrors))
	for _, fieldError := range validationErrors {
		fields = append(fields, FieldError{
			Field:   fieldError.Field(),
			Message: validationMessage(fieldError),
		})
	}
	writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed", "One or more fields are invalid.", fields)
	return false
}

func validationMessage(fieldError validator.FieldError) string {
	switch fieldError.Tag() {
	case "required":
		return "is required"
	case "notblank":
		return "must not be blank"
	case "boilersetpoint":
		return "must be one of: " + strings.Join(models.BoilerSetpointNames(), ", ")
	case "configgroup":
		return "must be a known configuration group"
	case "min":
		return "must be at least " + fieldError.Param()
	case "max":
		return "must be at most " + fieldError.Param()
	case "oneof":
		return "must be one of: " + fieldError.Param()
	default:
		return "is invalid"
	}
}
