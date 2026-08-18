package validator

import (
	"errors"
	"strings"

	govalidator "github.com/go-playground/validator/v10"
)

var validate = govalidator.New(govalidator.WithRequiredStructEnabled())

// Struct validates s against its `validate` struct tags and returns a
// readable aggregated error, or nil when the value is valid.
func Struct(s any) error {
	err := validate.Struct(s)
	if err == nil {
		return nil
	}
	var fieldErrors govalidator.ValidationErrors
	if !errors.As(err, &fieldErrors) {
		return err
	}
	messages := make([]string, 0, len(fieldErrors))
	for _, fe := range fieldErrors {
		messages = append(messages, fe.Field()+" is invalid ("+fe.Tag()+")")
	}
	return errors.New("validation failed: " + strings.Join(messages, "; "))
}
