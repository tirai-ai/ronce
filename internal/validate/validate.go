// Package validate is Ronce's runtime validator. It wraps
// go-playground/validator so request inputs declare constraints in
// struct tags (or per-value rules via Var) and failures come back as
// *domain.Err — the same 422 "validation" envelope every transport
// reports today.
package validate

import (
	"errors"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/tirai/ronce/internal/domain"
)

// v is the shared validator. WithRequiredStructEnabled makes `required`
// mean "non-nil pointer" on pointer fields, which is what PATCH inputs
// need.
var v = newValidator()

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	// Report json names in errors ("name", not "Name").
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name := strings.SplitN(f.Tag.Get("json"), ",", 2)[0]
		if name != "" && name != "-" {
			return name
		}
		return f.Name
	})
	if err := v.RegisterValidation("username", func(fl validator.FieldLevel) bool {
		return domain.ValidUsername(fl.Field().String())
	}); err != nil {
		panic(err)
	}
	if err := v.RegisterValidation("kind_name", func(fl validator.FieldLevel) bool {
		return domain.ValidKindName(fl.Field().String())
	}); err != nil {
		panic(err)
	}
	return v
}

// FieldError is one failed rule, serialized into Err.Details.
type FieldError struct {
	Field   string `json:"field"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

// Struct validates s by its `validate` tags. Returns *domain.Err
// (422, code "validation") on failure, nil when valid.
func Struct(s any) error {
	return translate(v.Struct(s), "")
}

// Var validates one value against rules, naming the field in the error
// (validator.Var reports no field name on its own).
func Var(name string, value any, rules string) error {
	return translate(v.Var(value, rules), name)
}

func translate(err error, fallbackField string) error {
	if err == nil {
		return nil
	}
	var ves validator.ValidationErrors
	if !errors.As(err, &ves) || len(ves) == 0 {
		return domain.Errf(500, "internal_error", "validator error: %v", err)
	}
	details := make([]FieldError, 0, len(ves))
	for _, fe := range ves {
		name := fe.Field()
		if name == "" {
			name = fallbackField
		}
		details = append(details, FieldError{
			Field:   name,
			Rule:    fe.Tag(),
			Message: name + " " + describe(fe),
		})
	}
	de := domain.NewErr(422, "validation", details[0].Message)
	de.Details = details
	return de
}

// describe renders a failed rule as a phrase following the field name,
// e.g. "name must be at least 1 characters".
func describe(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		return "must be at least " + fe.Param() + unit(fe)
	case "max":
		return "must be at most " + fe.Param() + unit(fe)
	case "oneof":
		return "must be one of: " + fe.Param()
	case "username":
		return "must match ^[a-zA-Z0-9_.-]{1,64}$"
	case "kind_name":
		return "must match ^[a-z][a-z0-9_]{0,63}$"
	default:
		return "failed " + fe.Tag()
	}
}

func unit(fe validator.FieldError) string {
	switch fe.Kind() {
	case reflect.String:
		return " characters"
	case reflect.Slice, reflect.Array, reflect.Map:
		return " items"
	default:
		return ""
	}
}
