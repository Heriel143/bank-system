package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Errors clients see.
var (
	ErrCustomerNotFound = fmt.Errorf("customer %w", apperr.ErrNotFound)
	ErrNoProfile        = fmt.Errorf("%w: create your customer profile first", apperr.ErrNotFound)
	ErrProfileExists    = fmt.Errorf("%w: you already have a customer profile", apperr.ErrConflict)
	// Someone else's phone or NIDA number is a mistake in a field, like any
	// other: the customer fixes it in the form.
	ErrPhoneTaken = apperr.FieldError("phone", "phone_taken", "another customer has this phone number")
	ErrNIDATaken  = apperr.FieldError("nida_number", "nida_taken", "another customer has this NIDA number")
)

// MinAge is how old a customer must be to open their own accounts.
const MinAge = 18

// Customer is a customer, as the API shows them.
type Customer struct {
	ID             uuid.UUID  `json:"id"`
	CustomerNumber string     `json:"customer_number"`
	UserID         uuid.UUID  `json:"user_id"`
	FirstName      string     `json:"first_name"`
	MiddleName     string     `json:"middle_name"`
	LastName       string     `json:"last_name"`
	DateOfBirth    string     `json:"date_of_birth"` // YYYY-MM-DD
	Gender         string     `json:"gender"`
	Phone          string     `json:"phone"`
	Nationality    string     `json:"nationality"`
	NIDANumber     string     `json:"nida_number,omitempty"`
	Region         string     `json:"region"`
	District       string     `json:"district"`
	Street         string     `json:"street"`
	Occupation     string     `json:"occupation"`
	HomeBranchID   uuid.UUID  `json:"home_branch_id"`
	Status         string     `json:"status"`
	RiskRating     string     `json:"risk_rating,omitempty"`
	KYCSubmittedAt *time.Time `json:"kyc_submitted_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	seq int64 // for paging
}

func toCustomer(c coredb.Customer) Customer {
	return Customer{
		ID:             c.ID,
		CustomerNumber: c.CustomerNumber,
		UserID:         c.UserID,
		FirstName:      c.FirstName,
		MiddleName:     c.MiddleName,
		LastName:       c.LastName,
		DateOfBirth:    c.DateOfBirth.Format(time.DateOnly),
		Gender:         c.Gender,
		Phone:          c.Phone,
		Nationality:    c.Nationality,
		NIDANumber:     deref(c.NIDANumber),
		Region:         c.Region,
		District:       c.District,
		Street:         c.Street,
		Occupation:     c.Occupation,
		HomeBranchID:   c.HomeBranchID,
		Status:         c.Status,
		RiskRating:     deref(c.RiskRating),
		KYCSubmittedAt: c.KycSubmittedAt,
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
		seq:            c.Seq,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// CustomerDetails is what a customer tells us about themselves.
type CustomerDetails struct {
	FirstName    string    `json:"first_name"`
	MiddleName   string    `json:"middle_name"`
	LastName     string    `json:"last_name"`
	DateOfBirth  string    `json:"date_of_birth"` // YYYY-MM-DD
	Gender       string    `json:"gender"`        // female or male, as on the NIDA card
	Phone        string    `json:"phone"`         // 0712345678, or +255712345678
	Nationality  string    `json:"nationality"`   // two letters; TZ when empty
	NIDANumber   string    `json:"nida_number"`   // 20 digits; required for Tanzanians
	Region       string    `json:"region"`
	District     string    `json:"district"`
	Street       string    `json:"street"`
	Occupation   string    `json:"occupation"`
	HomeBranchID uuid.UUID `json:"home_branch_id"`
}

var (
	// Tanzanian mobile numbers start with 6 or 7, after the country code.
	tzMobile = regexp.MustCompile(`^\+255[67][0-9]{8}$`)
	nida     = regexp.MustCompile(`^[0-9]{20}$`)
	country  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// normalize tidies what people type: spaces around names, a phone number in
// local format, a NIDA number with dashes, a country in lower case.
func (d *CustomerDetails) normalize() {
	for _, f := range []*string{&d.FirstName, &d.MiddleName, &d.LastName, &d.Region, &d.District, &d.Street, &d.Occupation} {
		*f = strings.Join(strings.Fields(*f), " ")
	}
	d.Phone = NormalizePhone(d.Phone)
	d.NIDANumber = strings.NewReplacer("-", "", " ", "").Replace(d.NIDANumber)
	d.Nationality = strings.ToUpper(strings.TrimSpace(d.Nationality))
	if d.Nationality == "" {
		d.Nationality = "TZ"
	}
	d.Gender = strings.ToLower(strings.TrimSpace(d.Gender))
}

// NormalizePhone writes a Tanzanian number the one way we store it:
// 0712 345 678, 255712345678 and +255 712 345 678 all become +255712345678.
func NormalizePhone(phone string) string {
	p := strings.NewReplacer(" ", "", "-", "").Replace(phone)
	switch {
	case strings.HasPrefix(p, "+"):
		return p
	case strings.HasPrefix(p, "255"):
		return "+" + p
	case strings.HasPrefix(p, "0"):
		return "+255" + p[1:]
	}
	return p
}

// validate checks details, as of now, and returns the date of birth.
func (d *CustomerDetails) validate(now time.Time) (time.Time, error) {
	var v apperr.ValidationError
	name := func(field, value string, required bool, max int) {
		n := utf8.RuneCountInString(value)
		problem := fmt.Sprintf("must be %d to %d characters long", map[bool]int{true: 1}[required], max)
		switch {
		case required && n == 0:
			v.AddCode(field, "required", problem)
		case n > max:
			v.AddCode(field, "too_long", problem)
		}
	}
	name("first_name", d.FirstName, true, 100)
	name("middle_name", d.MiddleName, false, 100)
	name("last_name", d.LastName, true, 100)
	name("region", d.Region, true, 100)
	name("district", d.District, true, 100)
	name("street", d.Street, true, 200)
	name("occupation", d.Occupation, false, 100)

	dob, err := time.Parse(time.DateOnly, d.DateOfBirth)
	switch {
	case err != nil:
		v.AddCode("date_of_birth", "invalid_date", "must be a date, like 1990-04-26")
	case dob.Year() < 1900 || dob.After(now):
		v.AddCode("date_of_birth", "not_a_birth_date", "must be a real date of birth")
	case dob.AddDate(MinAge, 0, 0).After(now):
		v.AddCode("date_of_birth", "too_young", fmt.Sprintf("customers must be at least %d years old", MinAge))
	}
	if d.Gender != "female" && d.Gender != "male" {
		v.AddCode("gender", "invalid_gender", "must be female or male")
	}
	if !tzMobile.MatchString(d.Phone) {
		v.AddCode("phone", "invalid_phone", "must be a Tanzanian mobile number, like 0712 345 678")
	}
	if !country.MatchString(d.Nationality) {
		v.AddCode("nationality", "invalid_country", "must be a two-letter country code, like TZ")
	}
	switch {
	case d.NIDANumber == "" && d.Nationality == "TZ":
		v.AddCode("nida_number", "nida_required", "is required for Tanzanian citizens")
	case d.NIDANumber != "" && !nida.MatchString(d.NIDANumber):
		v.AddCode("nida_number", "invalid_nida", "must be the 20 digits on your NIDA card")
	}
	if d.HomeBranchID == uuid.Nil {
		v.AddCode("home_branch_id", "required", "is required: choose a branch")
	}
	return dob, v.Err()
}

func (d *CustomerDetails) nidaNumber() *string {
	if d.NIDANumber == "" {
		return nil
	}
	return &d.NIDANumber
}

// CreateProfile makes the customer profile for the auth service's user, who
// starts out pending KYC.
func (s *Service) CreateProfile(ctx context.Context, userID uuid.UUID, d CustomerDetails) (Customer, error) {
	d.normalize()
	dob, err := d.validate(s.Now())
	if err != nil {
		return Customer{}, err
	}
	var created coredb.Customer
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		if err := s.checkBranchOpen(ctx, q, d.HomeBranchID); err != nil {
			return err
		}
		created, err = q.CreateCustomer(ctx, coredb.CreateCustomerParams{
			UserID:       userID,
			FirstName:    d.FirstName,
			MiddleName:   d.MiddleName,
			LastName:     d.LastName,
			DateOfBirth:  dob,
			Gender:       d.Gender,
			Phone:        d.Phone,
			Nationality:  d.Nationality,
			NIDANumber:   d.nidaNumber(),
			Region:       d.Region,
			District:     d.District,
			Street:       d.Street,
			Occupation:   d.Occupation,
			HomeBranchID: d.HomeBranchID,
		})
		if err != nil {
			return customerWriteError("create customer", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "customer.create", Target: created.ID.String(),
			Details: map[string]any{"customer_number": created.CustomerNumber, "home_branch_id": created.HomeBranchID},
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return toCustomer(created), nil
}

// customerWriteError turns a broken unique constraint into the error a
// customer can act on.
func customerWriteError(what string, err error) error {
	switch uniqueViolation(err) {
	case "customers_user_id_key":
		return ErrProfileExists
	case "customers_phone_key":
		return ErrPhoneTaken
	case "customers_nida_number_key":
		return ErrNIDATaken
	}
	return fmt.Errorf("%s: %w", what, err)
}

// MyProfile returns the customer profile of the auth service's user.
func (s *Service) MyProfile(ctx context.Context, userID uuid.UUID) (Customer, error) {
	c, err := s.q.GetCustomerByUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, ErrNoProfile
	}
	if err != nil {
		return Customer{}, fmt.Errorf("get customer: %w", err)
	}
	return toCustomer(c), nil
}

// lockMine locks the user's customer row in q's transaction, and returns it.
func (s *Service) lockMine(ctx context.Context, q *coredb.Queries, userID uuid.UUID) (coredb.Customer, error) {
	mine, err := q.GetCustomerByUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return coredb.Customer{}, ErrNoProfile
	}
	if err != nil {
		return coredb.Customer{}, fmt.Errorf("get customer: %w", err)
	}
	c, err := q.GetCustomerForUpdate(ctx, mine.ID)
	if err != nil {
		return coredb.Customer{}, fmt.Errorf("lock customer: %w", err)
	}
	return c, nil
}

// UpdateMyProfile replaces the user's details, while they can still change
// them: before they submit, or after a rejection or a request for more.
func (s *Service) UpdateMyProfile(ctx context.Context, userID uuid.UUID, d CustomerDetails) (Customer, error) {
	d.normalize()
	dob, err := d.validate(s.Now())
	if err != nil {
		return Customer{}, err
	}
	var updated coredb.Customer
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockMine(ctx, q, userID)
		if err != nil {
			return err
		}
		if _, err := next(c.Status, actionEdit); err != nil {
			return err
		}
		if d.HomeBranchID != c.HomeBranchID {
			if err := s.checkBranchOpen(ctx, q, d.HomeBranchID); err != nil {
				return err
			}
		}
		updated, err = q.UpdateCustomerDetails(ctx, coredb.UpdateCustomerDetailsParams{
			ID:           c.ID,
			FirstName:    d.FirstName,
			MiddleName:   d.MiddleName,
			LastName:     d.LastName,
			DateOfBirth:  dob,
			Gender:       d.Gender,
			Phone:        d.Phone,
			Nationality:  d.Nationality,
			NIDANumber:   d.nidaNumber(),
			Region:       d.Region,
			District:     d.District,
			Street:       d.Street,
			Occupation:   d.Occupation,
			HomeBranchID: d.HomeBranchID,
		})
		if err != nil {
			return customerWriteError("update customer", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "customer.update", Target: c.ID.String(),
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return toCustomer(updated), nil
}

// SubmitKYC sends the user's profile and documents to the KYC officers. It
// needs a selfie, and at least one identity document.
func (s *Service) SubmitKYC(ctx context.Context, userID uuid.UUID) (Customer, error) {
	var updated coredb.Customer
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockMine(ctx, q, userID)
		if err != nil {
			return err
		}
		to, err := next(c.Status, actionSubmit)
		if err != nil {
			return err
		}
		types, err := q.DocumentTypes(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("document types: %w", err)
		}
		if err := checkDocuments(types); err != nil {
			return err
		}
		updated, err = q.SetCustomerStatus(ctx, coredb.SetCustomerStatusParams{ID: c.ID, Status: to})
		if err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		if err := enqueue(ctx, q, kycEvent(actionSubmit), c.ID, eventCustomer(updated, "")); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "customer.kyc_submit", Target: c.ID.String(),
			Details: map[string]any{"documents": types},
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return toCustomer(updated), nil
}

// ErrMissingDocuments is a submission without the documents a review needs.
var ErrMissingDocuments = apperr.NewRule("kyc_documents_missing",
	"upload a selfie and at least one identity document: a national ID, passport or driving licence")

// checkDocuments says whether types, the kinds of document a customer
// uploaded, are enough to submit.
func checkDocuments(types []string) error {
	hasID := slices.ContainsFunc(types, func(t string) bool { return slices.Contains(identityDocuments, t) })
	if !hasID || !slices.Contains(types, DocSelfie) {
		return ErrMissingDocuments
	}
	return nil
}
