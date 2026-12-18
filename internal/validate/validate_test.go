package validate_test

import (
	"errors"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/validate"
)

func strp(s string) *string { return &s }

type sampleIn struct {
	Name   *string   `json:"name"   validate:"omitempty,min=1,max=5"`
	Status *string   `json:"status" validate:"omitempty,oneof=a b"`
	Tags   *[]string `json:"tags"   validate:"omitempty,dive,min=2"`
}

func TestStructValid(t *testing.T) {
	in := sampleIn{Name: strp("ok"), Status: strp("a"), Tags: &[]string{"x1"}}
	if err := validate.Struct(in); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	// Nil fields are ignored under omitempty (PATCH semantics).
	if err := validate.Struct(sampleIn{}); err != nil {
		t.Fatalf("empty patch rejected: %v", err)
	}
}

func TestStructErrors(t *testing.T) {
	in := sampleIn{Status: strp("bogus"), Tags: &[]string{"x"}}
	err := validate.Struct(in)
	var de *domain.Err
	if !errors.As(err, &de) {
		t.Fatalf("want *domain.Err, got %T", err)
	}
	if de.StatusCode != 422 || de.Code != "validation" {
		t.Fatalf("want 422/validation, got %d/%s", de.StatusCode, de.Code)
	}
	fes, ok := de.Details.([]validate.FieldError)
	if !ok || len(fes) != 2 {
		t.Fatalf("want 2 field errors, got %v", de.Details)
	}
	if fes[0].Field != "status" || fes[0].Rule != "oneof" {
		t.Fatalf("unexpected first error: %+v", fes[0])
	}
}

func TestStructUsesJSONNames(t *testing.T) {
	err := validate.Struct(sampleIn{Name: strp("")})
	var de *domain.Err
	if !errors.As(err, &de) {
		t.Fatalf("want *domain.Err, got %T", err)
	}
	if de.Message != "name must be at least 1 characters" {
		t.Fatalf("unexpected message %q", de.Message)
	}
}

func TestVar(t *testing.T) {
	if err := validate.Var("username", "good_name-1", "username"); err != nil {
		t.Fatalf("valid username rejected: %v", err)
	}
	err := validate.Var("username", "bad name!", "username")
	var de *domain.Err
	if !errors.As(err, &de) {
		t.Fatalf("want *domain.Err, got %T", err)
	}
	fes := de.Details.([]validate.FieldError)
	if fes[0].Field != "username" {
		t.Fatalf("Var did not carry field name, got %+v", fes[0])
	}
}

func TestVarSliceRules(t *testing.T) {
	err := validate.Var("scopes", []string{"read", "bogus"}, "dive,oneof=read write")
	if err == nil {
		t.Fatal("bad scope accepted")
	}
}
