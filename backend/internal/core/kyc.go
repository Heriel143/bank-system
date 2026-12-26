package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Kinds of document. The kyc_documents table's check constraint holds the same list.
const (
	DocNationalID     = "national_id"
	DocPassport       = "passport"
	DocDrivingLicence = "driving_licence"
	DocSelfie         = "selfie"
	DocProofOfAddress = "proof_of_address"
	MaxDocumentBytes  = 5 << 20 // 5 MiB: a phone photo, or a scanned page
	maxReasonRunes    = 1000
)

// DocumentTypes lists every kind of document.
var DocumentTypes = []string{DocNationalID, DocPassport, DocDrivingLicence, DocSelfie, DocProofOfAddress}

// identityDocuments are the ones that prove who someone is.
var identityDocuments = []string{DocNationalID, DocPassport, DocDrivingLicence}

// What we accept, by what the bytes say they are: never by a file name, or
// by what the client claims.
var documentContentTypes = []string{"image/jpeg", "image/png", "application/pdf"}

// Errors clients see.
var (
	ErrDocumentNotFound = fmt.Errorf("document %w", apperr.ErrNotFound)
	ErrDocumentTooLarge = apperr.NewRule("document_too_large", "a document can be at most 5 MiB")
	ErrDocumentType     = apperr.NewRule("document_unsupported", "a document must be a JPEG or PNG photo, or a PDF")
)

// Document is an uploaded file, as the API shows it.
type Document struct {
	ID          uuid.UUID `json:"id"`
	DocType     string    `json:"doc_type"`
	ContentType string    `json:"content_type"`
	SizeBytes   int32     `json:"size_bytes"`
	SHA256      string    `json:"sha256"` // hex
	UploadedAt  time.Time `json:"uploaded_at"`

	storageKey string
}

func toDocument(d coredb.KycDocument) Document {
	return Document{
		ID:          d.ID,
		DocType:     d.DocType,
		ContentType: d.ContentType,
		SizeBytes:   d.SizeBytes,
		SHA256:      fmt.Sprintf("%x", d.Sha256),
		UploadedAt:  d.UploadedAt,
		storageKey:  d.StorageKey,
	}
}

// Review is a KYC officer's decision, as the API shows it.
type Review struct {
	ID              uuid.UUID `json:"id"`
	Decision        string    `json:"decision"`
	Reason          string    `json:"reason,omitempty"`
	RiskRating      string    `json:"risk_rating,omitempty"`
	ReviewerStaffID uuid.UUID `json:"reviewer_staff_id"`
	DecidedAt       time.Time `json:"decided_at"`
}

func toReview(r coredb.KycReview) Review {
	return Review{
		ID:              r.ID,
		Decision:        r.Decision,
		Reason:          r.Reason,
		RiskRating:      deref(r.RiskRating),
		ReviewerStaffID: r.ReviewerStaffID,
		DecidedAt:       r.DecidedAt,
	}
}

// CustomerReview is a KYC decision as the customer sees it: what was
// decided, and why, but not who decided, nor the risk rating.
type CustomerReview struct {
	Decision  string    `json:"decision"` // approved, rejected or more_info
	Reason    string    `json:"reason,omitempty"`
	DecidedAt time.Time `json:"decided_at"`
}

// MyProfileView is the customer's profile, with the bank's latest decision
// on it, if there is one: a rejected customer, or one asked for more, needs
// to know why.
type MyProfileView struct {
	Customer
	LatestReview *CustomerReview `json:"latest_review,omitempty"`
}

// MyProfileWithReview returns the user's profile and the latest decision on it.
func (s *Service) MyProfileWithReview(ctx context.Context, userID uuid.UUID) (MyProfileView, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return MyProfileView{}, err
	}
	rows, err := s.q.ListReviews(ctx, c.ID) // oldest first
	if err != nil {
		return MyProfileView{}, fmt.Errorf("list reviews: %w", err)
	}
	v := MyProfileView{Customer: c}
	if len(rows) > 0 {
		r := rows[len(rows)-1]
		v.LatestReview = &CustomerReview{Decision: r.Decision, Reason: r.Reason, DecidedAt: r.DecidedAt}
	}
	return v, nil
}

// UploadDocument keeps a document the user uploaded, while they can still
// change their profile. It never replaces an earlier one.
func (s *Service) UploadDocument(ctx context.Context, userID uuid.UUID, docType string, data []byte) (Document, error) {
	if !slices.Contains(DocumentTypes, docType) {
		var v apperr.ValidationError
		v.Add("type", "must be one of "+strings.Join(DocumentTypes, ", "))
		return Document{}, v.Err()
	}
	if len(data) > MaxDocumentBytes {
		return Document{}, ErrDocumentTooLarge
	}
	contentType := http.DetectContentType(data)
	if len(data) == 0 || !slices.Contains(documentContentTypes, contentType) {
		return Document{}, ErrDocumentType
	}

	// Check first, so nobody fills the store with files we'd refuse anyway.
	mine, err := s.MyProfile(ctx, userID)
	if err != nil {
		return Document{}, err
	}
	if _, err := next(mine.Status, actionEdit); err != nil {
		return Document{}, err
	}

	// The file goes in the store first. If the row doesn't follow, the file
	// goes too: a file with no row is one nobody will ever review.
	key := uuid.NewString()
	if err := s.docs.Put(ctx, key, data); err != nil {
		return Document{}, err
	}
	sum := sha256.Sum256(data)
	var doc coredb.KycDocument
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockMine(ctx, q, userID)
		if err != nil {
			return err
		}
		if _, err := next(c.Status, actionEdit); err != nil {
			return err // it changed since we looked
		}
		doc, err = q.InsertDocument(ctx, coredb.InsertDocumentParams{
			CustomerID:  c.ID,
			DocType:     docType,
			StorageKey:  key,
			ContentType: contentType,
			SizeBytes:   int32(len(data)),
			Sha256:      sum[:],
		})
		if err != nil {
			return fmt.Errorf("insert document: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: userID.String(), Action: "customer.document_upload", Target: c.ID.String(),
			Details: map[string]any{"document_id": doc.ID, "doc_type": docType, "sha256": fmt.Sprintf("%x", sum)},
		})
	})
	if err != nil {
		if delErr := s.docs.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			slog.WarnContext(ctx, "orphaned document", "key", key, "err", delErr)
		}
		return Document{}, err
	}
	return toDocument(doc), nil
}

// MyDocuments returns every document the user uploaded, oldest first.
func (s *Service) MyDocuments(ctx context.Context, userID uuid.UUID) ([]Document, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.documents(ctx, c.ID)
}

func (s *Service) documents(ctx context.Context, customerID uuid.UUID) ([]Document, error) {
	rows, err := s.q.ListDocuments(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	docs := make([]Document, len(rows))
	for i, r := range rows {
		docs[i] = toDocument(r)
	}
	return docs, nil
}

// Decision is what a KYC officer decides about a customer.
type Decision struct {
	Action     string // approve, reject or request-info
	Reason     string // required, except to approve
	RiskRating string // low, medium or high: required to approve
}

// DecideKYC records staff's decision about a submitted customer, and moves
// them on: to active, rejected, or back to pending for more. The customer
// hears about it by email, through the event.
func (s *Service) DecideKYC(ctx context.Context, staff authn.User, customerID uuid.UUID, d Decision) (Customer, error) {
	a := action(d.Action)
	d.Reason = strings.TrimSpace(d.Reason)
	var v apperr.ValidationError
	switch a {
	case actionApprove:
		if d.RiskRating != "low" && d.RiskRating != "medium" && d.RiskRating != "high" {
			v.Add("risk_rating", "must be low, medium or high")
		}
	case actionReject, actionMoreInfo:
		if d.Reason == "" {
			v.Add("reason", "is required: the customer reads it")
		}
		if d.RiskRating != "" {
			v.Add("risk_rating", "is only for an approval")
		}
	default:
		return Customer{}, ErrCustomerNotFound // not a route we serve
	}
	if len([]rune(d.Reason)) > maxReasonRunes {
		v.Add("reason", fmt.Sprintf("must be at most %d characters long", maxReasonRunes))
	}
	if err := v.Err(); err != nil {
		return Customer{}, err
	}

	decision := map[action]string{actionApprove: "approved", actionReject: "rejected", actionMoreInfo: "more_info"}[a]
	var risk *string
	if a == actionApprove {
		risk = &d.RiskRating
	}
	var updated coredb.Customer
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockForStaff(ctx, q, staff, customerID)
		if err != nil {
			return err
		}
		to, err := next(c.Status, a)
		if err != nil {
			return err
		}
		_, err = q.InsertReview(ctx, coredb.InsertReviewParams{
			CustomerID:      c.ID,
			Decision:        decision,
			Reason:          d.Reason,
			RiskRating:      risk,
			ReviewerStaffID: staff.ID,
		})
		if err != nil {
			return fmt.Errorf("insert review: %w", err)
		}
		updated, err = q.SetCustomerStatus(ctx, coredb.SetCustomerStatusParams{ID: c.ID, Status: to, RiskRating: risk})
		if err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		if err := enqueue(ctx, q, kycEvent(a), c.ID, eventCustomer(updated, d.Reason)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "customer.kyc_" + decision, Target: c.ID.String(),
			Details: map[string]any{"reason": d.Reason, "risk_rating": risk, "branch_id": staff.BranchID},
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return toCustomer(updated), nil
}

// OpenDocument returns one of a customer's documents for staff to look at,
// and keeps a record that they did. The caller closes the reader.
func (s *Service) OpenDocument(
	ctx context.Context, staff authn.User, customerID, documentID uuid.UUID,
) (Document, io.ReadCloser, error) {
	if _, err := s.CustomerForStaff(ctx, staff, customerID); err != nil {
		return Document{}, nil, err
	}
	row, err := s.q.GetDocument(ctx, coredb.GetDocumentParams{ID: documentID, CustomerID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Document{}, nil, ErrDocumentNotFound
	}
	if err != nil {
		return Document{}, nil, fmt.Errorf("get document: %w", err)
	}
	doc := toDocument(row)
	f, err := s.docs.Open(ctx, doc.storageKey)
	if err != nil {
		return Document{}, nil, err
	}
	err = audit.Record(ctx, s.pool, audit.Event{
		Actor: staff.ID.String(), Action: "customer.document_view", Target: customerID.String(),
		Details: map[string]any{"document_id": doc.ID, "doc_type": doc.DocType},
	})
	if err != nil {
		f.Close()
		return Document{}, nil, err
	}
	return doc, f, nil
}

// kycEvent is the event type an action publishes.
func kycEvent(a action) string {
	return map[action]string{
		actionSubmit:   coreevents.KYCSubmitted,
		actionApprove:  coreevents.KYCApproved,
		actionReject:   coreevents.KYCRejected,
		actionMoreInfo: coreevents.KYCMoreInfo,
	}[a]
}

func eventCustomer(c coredb.Customer, reason string) coreevents.Customer {
	return coreevents.Customer{
		ID:             c.ID,
		UserID:         c.UserID,
		CustomerNumber: c.CustomerNumber,
		FirstName:      c.FirstName,
		Status:         c.Status,
		Reason:         reason,
	}
}

// readAll reads at most MaxDocumentBytes, and one byte more to tell when
// there's too much.
func readAll(r io.Reader) ([]byte, error) {
	var buf bytes.Buffer
	n, err := buf.ReadFrom(io.LimitReader(r, MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if n > MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	return buf.Bytes(), nil
}
