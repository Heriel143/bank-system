package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/google/uuid"
)

// Every status against every action: exactly these moves are allowed, and
// everything else is refused with invalid_status_change.
func TestTransitions(t *testing.T) {
	allowed := map[string]map[action]string{
		StatusPendingKYC:   {actionEdit: StatusPendingKYC, actionSubmit: StatusKYCSubmitted},
		StatusRejected:     {actionEdit: StatusRejected, actionSubmit: StatusKYCSubmitted},
		StatusKYCSubmitted: {actionApprove: StatusActive, actionReject: StatusRejected, actionMoreInfo: StatusPendingKYC},
		StatusActive:       {actionSuspend: StatusSuspended},
		StatusSuspended:    {actionReactivate: StatusActive},
		StatusClosed:       {},
	}
	actions := []action{actionEdit, actionSubmit, actionApprove, actionReject, actionMoreInfo, actionSuspend, actionReactivate}
	for _, from := range Statuses {
		for _, a := range actions {
			to, err := next(from, a)
			want, ok := allowed[from][a]
			if ok && (err != nil || to != want) {
				t.Errorf("%s, %s: got %q, %v; want %q", from, a, to, err, want)
			}
			if !ok {
				var rule *apperr.RuleError
				if !errors.As(err, &rule) || rule.Code != "invalid_status_change" {
					t.Errorf("%s, %s: got %q, %v; want invalid_status_change", from, a, to, err)
				}
			}
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0712345678":       "+255712345678",
		"0712 345 678":     "+255712345678",
		"255712345678":     "+255712345678",
		"+255 712-345-678": "+255712345678",
		"712345678":        "712345678", // not ours to guess
	} {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateDetails(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	valid := func() CustomerDetails {
		return CustomerDetails{
			FirstName: "Neema", LastName: "Mushi", DateOfBirth: "1995-03-14", Gender: "Female",
			Phone: "0754 123 456", NIDANumber: "1995031412345-00001-23", Region: "Dar es Salaam",
			District: "Ilala", Street: "Samora Avenue", HomeBranchID: uuid.New(),
		}
	}
	tests := []struct {
		name   string
		change func(*CustomerDetails)
		field  string // "" for valid
	}{
		{"valid", func(*CustomerDetails) {}, ""},
		{"eighteen today", func(d *CustomerDetails) { d.DateOfBirth = "2008-12-02" }, ""},
		{"eighteen tomorrow", func(d *CustomerDetails) { d.DateOfBirth = "2008-12-03" }, "date_of_birth"},
		{"not a date", func(d *CustomerDetails) { d.DateOfBirth = "14/03/1995" }, "date_of_birth"},
		{"born in the future", func(d *CustomerDetails) { d.DateOfBirth = "2030-01-01" }, "date_of_birth"},
		{"landline", func(d *CustomerDetails) { d.Phone = "0222110000" }, "phone"},
		{"Kenyan mobile", func(d *CustomerDetails) { d.Phone = "+254712345678" }, "phone"},
		{"Tanzanian without NIDA", func(d *CustomerDetails) { d.NIDANumber = "" }, "nida_number"},
		{"foreigner without NIDA", func(d *CustomerDetails) { d.NIDANumber = ""; d.Nationality = "ke" }, ""},
		{"short NIDA", func(d *CustomerDetails) { d.NIDANumber = "12345" }, "nida_number"},
		{"no first name", func(d *CustomerDetails) { d.FirstName = "  " }, "first_name"},
		{"other gender", func(d *CustomerDetails) { d.Gender = "x" }, "gender"},
		{"no branch", func(d *CustomerDetails) { d.HomeBranchID = uuid.Nil }, "home_branch_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := valid()
			tt.change(&d)
			d.normalize()
			_, err := d.validate(now)
			v, isValidation := errors.AsType[*apperr.ValidationError](err)
			switch {
			case tt.field == "" && err != nil:
				t.Errorf("err = %v, want none", err)
			case tt.field != "" && (!isValidation || v.Fields[tt.field] == ""):
				t.Errorf("err = %v, want a problem with %s", err, tt.field)
			}
		})
	}
	// Each problem has a stable reason, for clients to put in their own words.
	for _, c := range []struct {
		change      func(*CustomerDetails)
		field, code string
	}{
		{func(d *CustomerDetails) { d.FirstName = "" }, "first_name", "required"},
		{func(d *CustomerDetails) { d.Street = strings.Repeat("x", 201) }, "street", "too_long"},
		{func(d *CustomerDetails) { d.DateOfBirth = "14/03/1995" }, "date_of_birth", "invalid_date"},
		{func(d *CustomerDetails) { d.DateOfBirth = "2030-01-01" }, "date_of_birth", "not_a_birth_date"},
		{func(d *CustomerDetails) { d.DateOfBirth = "2008-12-03" }, "date_of_birth", "too_young"},
		{func(d *CustomerDetails) { d.Gender = "x" }, "gender", "invalid_gender"},
		{func(d *CustomerDetails) { d.Phone = "0222110000" }, "phone", "invalid_phone"},
		{func(d *CustomerDetails) { d.Nationality = "Kenya" }, "nationality", "invalid_country"},
		{func(d *CustomerDetails) { d.NIDANumber = "" }, "nida_number", "nida_required"},
		{func(d *CustomerDetails) { d.NIDANumber = "12345" }, "nida_number", "invalid_nida"},
		{func(d *CustomerDetails) { d.HomeBranchID = uuid.Nil }, "home_branch_id", "required"},
	} {
		d := valid()
		c.change(&d)
		d.normalize()
		_, err := d.validate(now)
		if v, _ := errors.AsType[*apperr.ValidationError](err); v == nil || v.Codes[c.field] != c.code {
			t.Errorf("%s: err = %v, want code %s", c.field, err, c.code)
		}
	}

	// What people type comes out tidy.
	d := valid()
	d.normalize()
	if d.Phone != "+255754123456" || d.NIDANumber != "19950314123450000123" || d.Gender != "female" || d.Nationality != "TZ" {
		t.Errorf("normalized: %+v", d)
	}
}

func TestCheckDocuments(t *testing.T) {
	tests := []struct {
		types []string
		ok    bool
	}{
		{[]string{DocNationalID, DocSelfie}, true},
		{[]string{DocPassport, DocSelfie, DocProofOfAddress}, true},
		{[]string{DocNationalID}, false},
		{[]string{DocSelfie, DocProofOfAddress}, false},
		{nil, false},
	}
	for _, tt := range tests {
		if err := checkDocuments(tt.types); (err == nil) != tt.ok {
			t.Errorf("checkDocuments(%v) = %v, want ok = %v", tt.types, err, tt.ok)
		}
	}
}
