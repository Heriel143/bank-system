package core_test

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/url"
	"strings"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/core/docstore"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/platform/redis"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Files that are what they say they are, by their first bytes.
var (
	pdf  = []byte("%PDF-1.7\n% a national ID, scanned\n")
	jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("a selfie")...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), []byte("a passport photo")...)
)

// env is a Service connected as core_app, the role the service runs as, so
// the tests prove its grants are enough; and the superuser, to look at what
// the service may not read itself, like the audit log.
type env struct {
	svc    *core.Service
	admin  *pgxpool.Pool // the superuser
	docs   *docstore.Disk
	ledger *flakyLedger
}

func newEnv(t *testing.T) env {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	u, err := url.Parse(postgresURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("core_app", "core_app")
	pool, err := postgres.NewPool(t.Context(), u.String(), 4)
	if err != nil {
		t.Fatalf("connect as core_app: %v", err)
	}
	t.Cleanup(pool.Close)
	admin, err := postgres.NewPool(t.Context(), postgresURL, 2)
	if err != nil {
		t.Fatalf("connect as superuser: %v", err)
	}
	t.Cleanup(admin.Close)
	docs, err := docstore.NewDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ledger := newLedger(t)
	rdb, err := redis.NewClient(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rdb.Close() })
	rates, _ := fx.DevRates("development")
	limits := core.DefaultRiskLimits
	svc := core.NewService(pool, docs, ledger).
		WithRisk(limits, risk.NewVelocity(rdb, limits.CountWindow, limits.AmountWindow), rates)
	svc.TimeTravel = true
	return env{svc: svc, admin: admin, docs: docs, ledger: ledger}
}

// Staff, as their tokens describe them.
func headOffice(roles ...string) authn.User { return authn.User{ID: uuid.New(), Roles: roles} }

func atBranch(branch uuid.UUID, roles ...string) authn.User {
	return authn.User{ID: uuid.New(), Roles: roles, BranchID: &branch}
}

// newBranch opens a branch of the test's own, so lists don't see other tests' customers.
func (e env) newBranch(t *testing.T) core.Branch {
	t.Helper()
	code := fmt.Sprintf("T%06d", rand.N(1_000_000))
	b, err := e.svc.CreateBranch(t.Context(), uuid.New(), code, core.BranchDetails{Name: "Test " + code})
	if err != nil {
		t.Fatalf("create branch: %v", err)
	}
	return b
}

// details returns a valid adult Tanzanian with a phone and NIDA number nobody
// else has.
func details(branch uuid.UUID) core.CustomerDetails {
	return core.CustomerDetails{
		FirstName:    "Neema",
		LastName:     "Mushi",
		DateOfBirth:  "1995-03-14",
		Gender:       "female",
		Phone:        fmt.Sprintf("+2557%08d", rand.N(100_000_000)),
		NIDANumber:   fmt.Sprintf("%020d", rand.Uint64()%1e19),
		Region:       "Dar es Salaam",
		District:     "Ilala",
		Street:       "Samora Avenue",
		HomeBranchID: branch,
	}
}

// newCustomer creates a customer at branch, and returns them with their user's ID.
func (e env) newCustomer(t *testing.T, branch uuid.UUID) core.Customer {
	t.Helper()
	c, err := e.svc.CreateProfile(t.Context(), uuid.New(), details(branch))
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return c
}

// submitted creates a customer at branch whose documents are in, waiting for review.
func (e env) submitted(t *testing.T, branch uuid.UUID) core.Customer {
	t.Helper()
	c := e.newCustomer(t, branch)
	for typ, data := range map[string][]byte{core.DocNationalID: pdf, core.DocSelfie: jpeg} {
		if _, err := e.svc.UploadDocument(t.Context(), c.UserID, typ, data); err != nil {
			t.Fatalf("upload %s: %v", typ, err)
		}
	}
	c, err := e.svc.SubmitKYC(t.Context(), c.UserID)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	return c
}

func isRule(err error, code string) bool {
	var rule *apperr.RuleError
	return errors.As(err, &rule) && rule.Code == code
}

func TestCreateProfile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	user := uuid.New()
	d := details(branch.ID)

	c, err := e.svc.CreateProfile(t.Context(), user, d)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if c.Status != core.StatusPendingKYC || !strings.HasPrefix(c.CustomerNumber, "CUS") || len(c.CustomerNumber) != 10 {
		t.Errorf("new customer: status %s, number %s", c.Status, c.CustomerNumber)
	}
	mine, err := e.svc.MyProfile(t.Context(), user)
	if err != nil || mine.ID != c.ID {
		t.Errorf("my profile: %+v, %v", mine, err)
	}

	closed := e.newBranch(t)
	if _, err := e.svc.UpdateBranch(t.Context(), uuid.New(), closed.ID,
		core.BranchDetails{Name: closed.Name}, core.BranchClosed); err != nil {
		t.Fatal(err)
	}
	other := details(branch.ID)
	tests := []struct {
		name   string
		user   uuid.UUID
		change func(*core.CustomerDetails)
		want   error
		rule   string
	}{
		{"a second profile", user, func(*core.CustomerDetails) {}, core.ErrProfileExists, ""},
		{"someone else's phone", uuid.New(), func(x *core.CustomerDetails) { x.Phone = d.Phone }, core.ErrPhoneTaken, ""},
		{"someone else's NIDA", uuid.New(), func(x *core.CustomerDetails) { x.NIDANumber = d.NIDANumber }, core.ErrNIDATaken, ""},
		{"no such branch", uuid.New(), func(x *core.CustomerDetails) { x.HomeBranchID = uuid.New() }, core.ErrBranchNotFound, ""},
		{"a closed branch", uuid.New(), func(x *core.CustomerDetails) { x.HomeBranchID = closed.ID }, nil, "branch_closed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := other
			x.Phone, x.NIDANumber = details(branch.ID).Phone, details(branch.ID).NIDANumber
			tt.change(&x)
			_, err := e.svc.CreateProfile(t.Context(), tt.user, x)
			if (tt.want != nil && !errors.Is(err, tt.want)) || (tt.rule != "" && !isRule(err, tt.rule)) {
				t.Errorf("err = %v, want %v%s", err, tt.want, tt.rule)
			}
		})
	}
	// Someone else's phone is a mistake in that field, with its reason.
	x := details(branch.ID)
	x.Phone = d.Phone
	_, err = e.svc.CreateProfile(t.Context(), uuid.New(), x)
	if v, _ := errors.AsType[*apperr.ValidationError](err); v == nil || v.Codes["phone"] != "phone_taken" {
		t.Errorf("someone else's phone: err = %v, want a phone_taken field error", err)
	}
	if _, err := e.svc.MyProfile(t.Context(), uuid.New()); !errors.Is(err, core.ErrNoProfile) {
		t.Errorf("no profile: err = %v, want ErrNoProfile", err)
	}
}

func TestKYCApproval(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	c := e.newCustomer(t, branch.ID)

	// Documents: what the bytes are decides, and only so much of them.
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocNationalID, []byte("just text")); !isRule(err, "document_unsupported") {
		t.Errorf("a text file: err = %v, want document_unsupported", err)
	}
	big := append(append([]byte{}, pdf...), make([]byte, core.MaxDocumentBytes)...)
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocNationalID, big); !isRule(err, "document_too_large") {
		t.Errorf("a big file: err = %v, want document_too_large", err)
	}
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, "birth_certificate", pdf); err == nil {
		t.Error("an unknown kind of document: no error")
	}
	// Not without a selfie.
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocPassport, png); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SubmitKYC(t.Context(), c.UserID); !errors.Is(err, core.ErrMissingDocuments) {
		t.Errorf("submit without a selfie: err = %v, want ErrMissingDocuments", err)
	}
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocSelfie, jpeg); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.SubmitKYC(t.Context(), c.UserID)
	if err != nil || c.Status != core.StatusKYCSubmitted || c.KYCSubmittedAt == nil {
		t.Fatalf("submit: %+v, %v", c, err)
	}
	// Once submitted, nothing changes until an officer decides.
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocSelfie, jpeg); !isRule(err, "invalid_status_change") {
		t.Errorf("upload after submitting: err = %v, want invalid_status_change", err)
	}
	if _, err := e.svc.UpdateMyProfile(t.Context(), c.UserID, details(branch.ID)); !isRule(err, "invalid_status_change") {
		t.Errorf("edit after submitting: err = %v, want invalid_status_change", err)
	}

	// An officer at another branch can't see them, let alone approve them.
	elsewhere := atBranch(e.newBranch(t).ID, authn.RoleKYCOfficer)
	approve := core.Decision{Action: "approve", RiskRating: "low"}
	if _, err := e.svc.DecideKYC(t.Context(), elsewhere, c.ID, approve); !errors.Is(err, core.ErrCustomerNotFound) {
		t.Errorf("another branch's officer: err = %v, want ErrCustomerNotFound", err)
	}
	officer := atBranch(branch.ID, authn.RoleKYCOfficer)
	if _, err := e.svc.DecideKYC(t.Context(), officer, c.ID, core.Decision{Action: "approve"}); err == nil {
		t.Error("approve without a risk rating: no error")
	}
	c, err = e.svc.DecideKYC(t.Context(), officer, c.ID, approve)
	if err != nil || c.Status != core.StatusActive || c.RiskRating != "low" {
		t.Fatalf("approve: %+v, %v", c, err)
	}

	view, err := e.svc.CustomerView(t.Context(), officer, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Documents) != 2 || len(view.Reviews) != 1 || view.Reviews[0].ReviewerStaffID != officer.ID {
		t.Errorf("view: %d documents, reviews %+v", len(view.Documents), view.Reviews)
	}

	// The customer hears about both steps: the events are in the outbox.
	var subjects []string
	rows, _ := e.admin.Query(t.Context(), `SELECT subject FROM outbox
		WHERE payload->>'aggregate_id' = $1 ORDER BY seq`, c.ID.String())
	for rows.Next() {
		var s string
		rows.Scan(&s)
		subjects = append(subjects, s)
	}
	want := []string{"core.events.customer.kyc_submitted.v1", "core.events.customer.kyc_approved.v1"}
	if fmt.Sprint(subjects) != fmt.Sprint(want) {
		t.Errorf("outbox: %v, want %v", subjects, want)
	}
	// And the record says who did what.
	var actions []string
	rows, _ = e.admin.Query(t.Context(), `SELECT action FROM audit_log WHERE target = $1 ORDER BY id`, c.ID.String())
	for rows.Next() {
		var a string
		rows.Scan(&a)
		actions = append(actions, a)
	}
	if got := strings.Join(actions, " "); !strings.HasPrefix(got, "customer.create customer.document_upload") ||
		!strings.HasSuffix(got, "customer.kyc_submit customer.kyc_approved") {
		t.Errorf("audit log: %s", got)
	}
	// Decisions are evidence: not even the superuser changes them.
	if _, err := e.admin.Exec(t.Context(), `UPDATE kyc_reviews SET reason = 'oops' WHERE customer_id = $1`, c.ID); err == nil {
		t.Error("changed a KYC review")
	}
}

func TestKYCMoreInfoAndRejection(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	officer := headOffice(authn.RoleKYCOfficer)
	c := e.submitted(t, branch.ID)

	if _, err := e.svc.DecideKYC(t.Context(), officer, c.ID, core.Decision{Action: "request-info"}); err == nil {
		t.Error("request info without a reason: no error")
	}
	c, err := e.svc.DecideKYC(t.Context(), officer, c.ID,
		core.Decision{Action: "request-info", Reason: "The ID photo is blurred."})
	if err != nil || c.Status != core.StatusPendingKYC {
		t.Fatalf("request info: %+v, %v", c, err)
	}
	// The customer sees what the officer asked for: not who, nor any rating.
	mine, err := e.svc.MyProfileWithReview(t.Context(), c.UserID)
	if err != nil || mine.LatestReview == nil || mine.LatestReview.Decision != "more_info" ||
		mine.LatestReview.Reason != "The ID photo is blurred." {
		t.Errorf("my profile after request-info: %+v, %v", mine.LatestReview, err)
	}
	// Back with the customer: they fix things, and submit again.
	if _, err := e.svc.UploadDocument(t.Context(), c.UserID, core.DocNationalID, png); err != nil {
		t.Fatalf("upload again: %v", err)
	}
	if _, err := e.svc.SubmitKYC(t.Context(), c.UserID); err != nil {
		t.Fatalf("submit again: %v", err)
	}
	c, err = e.svc.DecideKYC(t.Context(), officer, c.ID,
		core.Decision{Action: "reject", Reason: "The NIDA number doesn't match the card."})
	if err != nil || c.Status != core.StatusRejected {
		t.Fatalf("reject: %+v, %v", c, err)
	}
	// The latest decision is the one they see.
	if mine, err := e.svc.MyProfileWithReview(t.Context(), c.UserID); err != nil || mine.LatestReview == nil ||
		mine.LatestReview.Decision != "rejected" || mine.LatestReview.Reason != "The NIDA number doesn't match the card." {
		t.Errorf("my profile after rejection: %+v, %v", mine.LatestReview, err)
	}
	// A rejected customer may correct their details and try once more.
	d := details(branch.ID)
	if _, err := e.svc.UpdateMyProfile(t.Context(), c.UserID, d); err != nil {
		t.Errorf("edit after rejection: %v", err)
	}
	if c, err := e.svc.SubmitKYC(t.Context(), c.UserID); err != nil || c.Status != core.StatusKYCSubmitted {
		t.Errorf("submit after rejection: %+v, %v", c, err)
	}
}

func TestSuspend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	manager := atBranch(branch.ID, authn.RoleBranchManager)
	c := e.submitted(t, branch.ID)

	// Only an active customer can be suspended.
	if _, err := e.svc.Suspend(t.Context(), manager, c.ID, "court order"); !isRule(err, "invalid_status_change") {
		t.Errorf("suspend before approval: err = %v, want invalid_status_change", err)
	}
	if _, err := e.svc.DecideKYC(t.Context(), headOffice(authn.RoleKYCOfficer), c.ID,
		core.Decision{Action: "approve", RiskRating: "medium"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Suspend(t.Context(), manager, c.ID, " "); err == nil {
		t.Error("suspend without a reason: no error")
	}
	c, err := e.svc.Suspend(t.Context(), manager, c.ID, "Court order 123/2026")
	if err != nil || c.Status != core.StatusSuspended {
		t.Fatalf("suspend: %+v, %v", c, err)
	}
	c, err = e.svc.Reactivate(t.Context(), manager, c.ID, "Order lifted")
	if err != nil || c.Status != core.StatusActive || c.RiskRating != "medium" {
		t.Fatalf("reactivate: %+v, %v", c, err)
	}
}

func TestListCustomers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	mine, theirs := e.newBranch(t), e.newBranch(t)
	first := e.newCustomer(t, mine.ID)
	waiting := e.submitted(t, mine.ID)
	e.newCustomer(t, theirs.ID)

	teller := atBranch(mine.ID, authn.RoleTeller)
	p, err := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Customers) != 2 || p.Customers[0].ID != first.ID || p.Customers[1].ID != waiting.ID {
		t.Errorf("branch staff see %d customers: %+v", len(p.Customers), p.Customers)
	}
	if _, err := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{BranchID: &theirs.ID}); !errors.Is(err, core.ErrOtherBranch) {
		t.Errorf("another branch's list: err = %v, want ErrOtherBranch", err)
	}
	if _, err := e.svc.CustomerForStaff(t.Context(), atBranch(theirs.ID, authn.RoleTeller), first.ID); !errors.Is(err, core.ErrCustomerNotFound) {
		t.Errorf("another branch's customer: err = %v, want ErrCustomerNotFound", err)
	}

	hq := headOffice(authn.RoleKYCOfficer)
	queue, err := e.svc.ListCustomers(t.Context(), hq, core.CustomerFilter{Status: core.StatusKYCSubmitted, BranchID: &mine.ID})
	if err != nil || len(queue.Customers) != 1 || queue.Customers[0].ID != waiting.ID {
		t.Errorf("KYC queue: %+v, %v", queue, err)
	}

	// Search: by phone as people type it, by number, by part of a name.
	local := "0" + strings.TrimPrefix(first.Phone, "+255")
	for _, q := range []string{local, first.CustomerNumber, strings.ToLower(first.CustomerNumber), "neem", first.NIDANumber} {
		p, err := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{Query: q, Limit: 100})
		if err != nil || len(p.Customers) == 0 || p.Customers[0].ID != first.ID {
			t.Errorf("search %q: %+v, %v", q, p.Customers, err)
		}
	}
	if p, _ := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{Query: "%"}); len(p.Customers) != 0 {
		t.Errorf("search %%: %d customers, want none", len(p.Customers))
	}

	// Pages, one customer at a time.
	page1, err := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{Limit: 1})
	if err != nil || len(page1.Customers) != 1 || page1.NextCursor == "" {
		t.Fatalf("page 1: %+v, %v", page1, err)
	}
	page2, err := e.svc.ListCustomers(t.Context(), teller, core.CustomerFilter{Limit: 1, Cursor: page1.NextCursor})
	if err != nil || len(page2.Customers) != 1 || page2.Customers[0].ID != waiting.ID || page2.NextCursor != "" {
		t.Errorf("page 2: %+v, %v", page2, err)
	}
	for _, f := range []core.CustomerFilter{{Status: "happy"}, {Limit: 101}, {Cursor: "nope"}} {
		if _, err := e.svc.ListCustomers(t.Context(), hq, f); err == nil {
			t.Errorf("filter %+v: no error", f)
		}
	}
}

func TestOpenDocument(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	c := e.submitted(t, branch.ID)
	docs, err := e.svc.MyDocuments(t.Context(), c.UserID)
	if err != nil || len(docs) != 2 {
		t.Fatalf("my documents: %+v, %v", docs, err)
	}
	officer := atBranch(branch.ID, authn.RoleKYCOfficer)
	for _, want := range docs {
		doc, f, err := e.svc.OpenDocument(t.Context(), officer, c.ID, want.ID)
		if err != nil {
			t.Fatalf("open %s: %v", want.DocType, err)
		}
		data, _ := io.ReadAll(f)
		f.Close()
		if doc.SHA256 != want.SHA256 || len(data) != int(want.SizeBytes) {
			t.Errorf("%s: %d bytes, sha256 %s", want.DocType, len(data), doc.SHA256)
		}
	}
	if _, _, err := e.svc.OpenDocument(t.Context(), officer, c.ID, uuid.New()); !errors.Is(err, core.ErrDocumentNotFound) {
		t.Errorf("no such document: err = %v, want ErrDocumentNotFound", err)
	}
	// Someone else's document, by its ID, under another customer: not found.
	other := e.submitted(t, branch.ID)
	if _, _, err := e.svc.OpenDocument(t.Context(), officer, other.ID, docs[0].ID); !errors.Is(err, core.ErrDocumentNotFound) {
		t.Errorf("document of another customer: err = %v, want ErrDocumentNotFound", err)
	}
	var views int
	e.admin.QueryRow(t.Context(), `SELECT count(*) FROM audit_log
		WHERE action = 'customer.document_view' AND target = $1 AND actor = $2`, c.ID.String(), officer.ID.String()).Scan(&views)
	if views != 2 {
		t.Errorf("audit log has %d document views, want 2", views)
	}
}

func TestBranches(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	all, err := e.svc.Branches(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	var seeded int
	for _, b := range all {
		if b.ID == core.MainBranchID || b.ID == core.SecondBranchID {
			seeded++
		}
	}
	if seeded != 2 {
		t.Errorf("the two seeded branches: found %d", seeded)
	}
	b := e.newBranch(t)
	if _, err := e.svc.CreateBranch(t.Context(), uuid.New(), strings.ToLower(b.Code), core.BranchDetails{Name: "Copy"}); !errors.Is(err, core.ErrBranchCodeTaken) {
		t.Errorf("duplicate code: err = %v, want ErrBranchCodeTaken", err)
	}
	if _, err := e.svc.CreateBranch(t.Context(), uuid.New(), "no spaces", core.BranchDetails{Name: "Bad"}); err == nil {
		t.Error("a bad code: no error")
	}
	updated, err := e.svc.UpdateBranch(t.Context(), uuid.New(), b.ID, core.BranchDetails{
		Name: "Arusha Branch", Region: "Arusha", Phone: "0272 500 000",
	}, core.BranchOpen)
	if err != nil || updated.Phone != "+255272500000" || updated.Region != "Arusha" {
		t.Errorf("update: %+v, %v", updated, err)
	}
	if _, err := e.svc.UpdateBranch(t.Context(), uuid.New(), uuid.New(), core.BranchDetails{Name: "X"}, core.BranchOpen); !errors.Is(err, core.ErrBranchNotFound) {
		t.Errorf("no such branch: err = %v, want ErrBranchNotFound", err)
	}
}
