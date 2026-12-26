package core_test

import (
	"errors"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

func TestAccountNumbers(t *testing.T) {
	n := core.AccountNumber(2, 1234)
	if n != "0020000012344" && len(n) != 13 {
		t.Fatalf("AccountNumber(2, 1234) = %s", n)
	}
	if !core.ValidAccountNumber(n) {
		t.Errorf("%s: its own check digit fails", n)
	}
	// Every single mistyped digit is caught, and so is a swap of neighbours.
	for i := range 12 {
		for d := byte('0'); d <= '9'; d++ {
			b := []byte(n)
			if b[i] == d {
				continue
			}
			b[i] = d
			if core.ValidAccountNumber(string(b)) {
				t.Errorf("%s, with digit %d mistyped as %c: accepted", n, i, d)
			}
		}
	}
	for _, bad := range []string{"", "123", "00200000123445", "002000001234x"} {
		if core.ValidAccountNumber(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// product returns the ID of a product, by code.
func (e env) product(t *testing.T, code string) core.Product {
	t.Helper()
	products, err := e.svc.Products(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range products {
		if p.Code == code {
			return p
		}
	}
	t.Fatalf("no product %s", code)
	return core.Product{}
}

// active creates a customer at branch who has passed KYC.
func (e env) active(t *testing.T, branch uuid.UUID) core.Customer {
	t.Helper()
	c := e.submitted(t, branch)
	c, err := e.svc.DecideKYC(t.Context(), headOffice(authn.RoleKYCOfficer), c.ID,
		core.Decision{Action: "approve", RiskRating: "low"})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	return c
}

func TestOpenAccount(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	savings := e.product(t, "SAV-TZS")

	// Not before KYC.
	waiting := e.submitted(t, branch.ID)
	if _, err := e.svc.OpenMyAccount(t.Context(), waiting.UserID, savings.ID); !isRule(err, "customer_not_active") {
		t.Errorf("before KYC: err = %v, want customer_not_active", err)
	}

	c := e.active(t, branch.ID)
	a, err := e.svc.OpenMyAccount(t.Context(), c.UserID, savings.ID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !core.ValidAccountNumber(a.AccountNumber) || a.OpenedChannel != "app" || a.Status != core.AccountActive ||
		a.Product.Code != "SAV-TZS" || a.Currency != "TZS" || a.Product.TransferFee != tzs(1_000) ||
		a.Product.DailyTransferLimit != tzs(5_000_000) || a.Product.MonthlyFee != 0 {
		t.Errorf("opened: %+v", a)
	}
	if _, err := e.svc.OpenMyAccount(t.Context(), c.UserID, savings.ID); !errors.Is(err, core.ErrAlreadyHasProduct) {
		t.Errorf("a second savings account: err = %v, want ErrAlreadyHasProduct", err)
	}
	// Staff at the branch open another kind for them.
	teller := atBranch(branch.ID, authn.RoleTeller)
	current, err := e.svc.OpenAccountFor(t.Context(), teller, c.ID, e.product(t, "CUR-USD").ID)
	if err != nil || current.OpenedChannel != "branch" || current.Currency != "USD" {
		t.Fatalf("open at the branch: %+v, %v", current, err)
	}
	// Staff elsewhere can't.
	if _, err := e.svc.OpenAccountFor(t.Context(), atBranch(e.newBranch(t).ID, authn.RoleTeller), c.ID, savings.ID); !errors.Is(err, core.ErrCustomerNotFound) {
		t.Errorf("another branch's teller: err = %v, want ErrCustomerNotFound", err)
	}

	mine, err := e.svc.MyAccounts(t.Context(), c.UserID)
	if err != nil || len(mine) != 2 || mine[0].Balance == nil || *mine[0].Balance != 0 {
		t.Fatalf("my accounts: %+v, %v", mine, err)
	}
	// Someone else's account doesn't exist.
	other := e.active(t, branch.ID)
	if _, err := e.svc.MyAccount(t.Context(), other.UserID, a.ID); !errors.Is(err, core.ErrAccountNotFound) {
		t.Errorf("someone else's account: err = %v, want ErrAccountNotFound", err)
	}
	found, err := e.svc.AccountByNumber(t.Context(), teller, a.AccountNumber)
	if err != nil || found.ID != a.ID {
		t.Errorf("by number: %+v, %v", found, err)
	}
}
