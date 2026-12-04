package core_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
)

// api serves the core API with real token checks, and signs tokens for it.
type api struct {
	env
	handler http.Handler
	signer  *auth.Signer
}

func newAPI(t *testing.T) api {
	t.Helper()
	e := newEnv(t)
	pub, key, _ := ed25519.GenerateKey(nil)
	mux := http.NewServeMux()
	core.NewHandler(e.svc, authn.NewVerifier(pub, authn.Audience), authn.NewVerifier(pub, authn.StaffAudience)).Register(mux)
	return api{env: e, handler: mux, signer: auth.NewSigner(key, time.Minute)}
}

func (a api) customerToken(t *testing.T, user uuid.UUID) string {
	t.Helper()
	token, err := a.signer.Issue(user, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (a api) staffToken(t *testing.T, staff authn.User) string {
	t.Helper()
	token, err := a.signer.IssueStaff(staff.ID, staff.BranchID, time.Now(), staff.Roles...)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (a api) do(t *testing.T, method, path, token, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w
}

// form builds a multipart upload of data, as a document of type typ.
func form(t *testing.T, typ string, data []byte) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("type", typ)
	fw, _ := mw.CreateFormFile("file", "upload.bin")
	fw.Write(data)
	mw.Close()
	return mw.FormDataContentType(), buf.Bytes()
}

func TestCustomerRoutes(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	branch := a.newBranch(t)
	user := uuid.New()
	token := a.customerToken(t, user)

	body, _ := json.Marshal(details(branch.ID))
	if w := a.do(t, "POST", "/v1/customers/me", token, "application/json", body); w.Code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", w.Code, w.Body)
	}
	// No decision yet: no latest_review.
	if w := a.do(t, "GET", "/v1/customers/me", token, "", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "latest_review") {
		t.Errorf("my profile: %d %s", w.Code, w.Body)
	}
	// Another user with the same phone: a 422 on the phone field, with its reason.
	twin := details(branch.ID)
	var created core.Customer
	json.Unmarshal(a.do(t, "GET", "/v1/customers/me", token, "", nil).Body.Bytes(), &created)
	twin.Phone = created.Phone
	twinBody, _ := json.Marshal(twin)
	w0 := a.do(t, "POST", "/v1/customers/me", a.customerToken(t, uuid.New()), "application/json", twinBody)
	if w0.Code != http.StatusUnprocessableEntity || !strings.Contains(w0.Body.String(), `"field_codes":{"phone":"phone_taken"}`) {
		t.Errorf("someone else's phone: %d %s", w0.Code, w0.Body)
	}
	for typ, data := range map[string][]byte{core.DocNationalID: pdf, core.DocSelfie: jpeg} {
		ct, body := form(t, typ, data)
		if w := a.do(t, "POST", "/v1/customers/me/documents", token, ct, body); w.Code != http.StatusCreated {
			t.Fatalf("upload %s: %d %s", typ, w.Code, w.Body)
		}
	}
	ct, body := form(t, core.DocPassport, append(append([]byte{}, png...), make([]byte, core.MaxDocumentBytes)...))
	if w := a.do(t, "POST", "/v1/customers/me/documents", token, ct, body); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("upload too large: %d %s", w.Code, w.Body)
	}
	if w := a.do(t, "POST", "/v1/customers/me/documents", token, "application/json", []byte(`{}`)); w.Code != http.StatusBadRequest {
		t.Errorf("upload as JSON: %d %s", w.Code, w.Body)
	}
	w := a.do(t, "POST", "/v1/customers/me/kyc/submit", token, "", nil)
	var c core.Customer
	json.Unmarshal(w.Body.Bytes(), &c)
	if w.Code != http.StatusOK || c.Status != core.StatusKYCSubmitted {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	if w := a.do(t, "GET", "/v1/branches", token, "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"HQ"`) {
		t.Errorf("branches: %d %s", w.Code, w.Body)
	}

	// A staff token opens no customer route.
	staff := a.staffToken(t, headOffice(authn.RoleAdmin))
	if w := a.do(t, "GET", "/v1/customers/me", staff, "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("staff token on a customer route: %d", w.Code)
	}
}

func TestStaffCustomerRoutes(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	branch := a.newBranch(t)
	c := a.submitted(t, branch.ID)
	docs, _ := a.svc.MyDocuments(t.Context(), c.UserID)
	customerPath := "/v1/staff/customers/" + c.ID.String()

	tokens := map[string]string{
		"customer": a.customerToken(t, c.UserID),
		"teller":   a.staffToken(t, atBranch(branch.ID, authn.RoleTeller)),
		"officer":  a.staffToken(t, atBranch(branch.ID, authn.RoleKYCOfficer)),
		"manager":  a.staffToken(t, atBranch(branch.ID, authn.RoleBranchManager)),
		"admin":    a.staffToken(t, headOffice(authn.RoleAdmin)),
	}
	approve := []byte(`{"risk_rating": "low"}`)
	tests := []struct {
		who, method, path string
		body              []byte
		want              int
	}{
		{"customer", "GET", "/v1/staff/customers", nil, http.StatusUnauthorized},
		{"teller", "GET", "/v1/staff/customers", nil, http.StatusOK},
		{"teller", "GET", customerPath, nil, http.StatusOK},
		{"teller", "GET", customerPath + "/documents/" + docs[0].ID.String(), nil, http.StatusForbidden},
		{"teller", "POST", customerPath + "/kyc/approve", approve, http.StatusForbidden},
		{"manager", "POST", customerPath + "/kyc/approve", approve, http.StatusForbidden},
		{"admin", "POST", "/v1/staff/branches", []byte(`{"code": "MWZ", "name": "Mwanza"}`), http.StatusCreated},
		{"manager", "POST", "/v1/staff/branches", []byte(`{"code": "DOD", "name": "Dodoma"}`), http.StatusForbidden},
		{"officer", "GET", customerPath + "/documents/" + docs[0].ID.String(), nil, http.StatusOK},
		{"officer", "POST", customerPath + "/kyc/approve", approve, http.StatusOK},
		{"officer", "POST", customerPath + "/suspend", []byte(`{"reason": "x"}`), http.StatusForbidden},
		{"manager", "POST", customerPath + "/suspend", []byte(`{"reason": "Fraud report"}`), http.StatusOK},
		{"officer", "GET", "/v1/staff/customers/not-an-id", nil, http.StatusNotFound},
	}
	for _, tt := range tests {
		// In order: the approval comes before the suspension.
		w := a.do(t, tt.method, tt.path, tokens[tt.who], "application/json", tt.body)
		if w.Code != tt.want {
			t.Errorf("%s %s %s: %d, want %d: %s", tt.who, tt.method, tt.path, w.Code, tt.want, w.Body)
		}
	}

	// A document comes back as itself, and nothing may cache it.
	w := a.do(t, "GET", customerPath+"/documents/"+docs[0].ID.String(), tokens["officer"], "", nil)
	if w.Header().Get("Content-Type") != docs[0].ContentType || w.Header().Get("Cache-Control") != "no-store" ||
		w.Body.Len() != int(docs[0].SizeBytes) {
		t.Errorf("document: %v, %d bytes", w.Header(), w.Body.Len())
	}
}

func TestMoneyRoutes(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	d := newBranchDay(t, a.env)
	payer, from := d.funded(t, "CUR-TZS", tzs(100_000))
	_, to := d.funded(t, "CUR-TZS", 0)
	token := a.customerToken(t, payer.UserID)

	body := []byte(`{"to_account_number":"` + to.AccountNumber + `","amount":100000}`)
	r := httptest.NewRequest("POST", "/v1/accounts/"+from.ID.String()+"/transfers", bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Idempotency-Key", uuid.NewString())
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"status":"posted"`) {
		t.Fatalf("transfer: %d %s", w.Code, w.Body)
	}
	if w := a.do(t, "POST", "/v1/accounts/"+from.ID.String()+"/transfers", token, "application/json", body); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "idempotency_key") {
		t.Errorf("no Idempotency-Key: %d %s", w.Code, w.Body)
	}

	month := core.BusinessDate(time.Now()).Format("2006-01")
	tokens := map[string]string{
		"customer": token,
		"teller":   a.staffToken(t, d.teller),
		"manager":  a.staffToken(t, d.manager),
		"reviewer": a.staffToken(t, headOffice(authn.RoleReviewer)),
		"admin":    a.staffToken(t, headOffice(authn.RoleAdmin)),
	}
	tests := []struct {
		who, method, path string
		want              int
	}{
		{"customer", "GET", "/v1/transfers", http.StatusOK},
		{"customer", "GET", "/v1/accounts/lookup?number=" + to.AccountNumber, http.StatusOK},
		{"customer", "GET", "/v1/beneficiaries", http.StatusOK},
		{"customer", "GET", "/v1/accounts/" + from.ID.String() + "/charges", http.StatusOK},
		{"customer", "GET", "/v1/accounts/" + from.ID.String() + "/statement?month=" + month, http.StatusOK},
		{"customer", "GET", "/v1/accounts/" + from.ID.String() + "/statement?month=2999-01", http.StatusUnprocessableEntity},
		{"customer", "GET", "/v1/accounts/" + from.ID.String() + "/statement?month=" + month + "&format=xls", http.StatusUnprocessableEntity},
		{"customer", "GET", "/v1/staff/transfers/reviews", http.StatusUnauthorized},
		{"teller", "GET", "/v1/staff/transfers/reviews", http.StatusForbidden},
		{"reviewer", "GET", "/v1/staff/transfers/reviews", http.StatusOK},
		{"teller", "GET", "/v1/staff/accounts/dormant", http.StatusOK},
		{"teller", "GET", "/v1/staff/accounts/" + from.ID.String() + "/statement?month=" + month + "&format=csv", http.StatusOK},
		{"teller", "POST", "/v1/staff/accounts/" + from.ID.String() + "/reactivate", http.StatusForbidden},
		{"manager", "GET", "/v1/staff/jobs", http.StatusForbidden},
		{"admin", "GET", "/v1/staff/jobs", http.StatusOK},
		{"admin", "POST", "/v1/staff/jobs/no-such-job/run", http.StatusNotFound},
	}
	for _, tt := range tests {
		w := a.do(t, tt.method, tt.path, tokens[tt.who], "application/json", nil)
		if w.Code != tt.want {
			t.Errorf("%s %s %s: %d, want %d: %.200s", tt.who, tt.method, tt.path, w.Code, tt.want, w.Body)
		}
	}
	// A statement is a PDF unless asked otherwise, and nothing caches it.
	w = a.do(t, "GET", "/v1/accounts/"+from.ID.String()+"/statement?month="+month, token, "", nil)
	if w.Header().Get("Content-Type") != "application/pdf" || w.Header().Get("Cache-Control") != "no-store" ||
		!bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF-")) {
		t.Errorf("statement: %v", w.Header())
	}
}
