package core

import (
	"fmt"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
)

// A customer's status. The customers table's check constraint holds the same list.
const (
	StatusPendingKYC   = "pending_kyc"   // filling in their details and documents
	StatusKYCSubmitted = "kyc_submitted" // waiting for a KYC officer
	StatusActive       = "active"        // approved: may open accounts
	StatusRejected     = "rejected"      // not approved; may fix things and submit again
	StatusSuspended    = "suspended"     // frozen by a branch manager
	StatusClosed       = "closed"        // no longer a customer
)

// Statuses lists every status, for filters.
var Statuses = []string{
	StatusPendingKYC, StatusKYCSubmitted, StatusActive, StatusRejected, StatusSuspended, StatusClosed,
}

// An action is something that may change a customer's status.
type action string

const (
	actionEdit       action = "edit"         // the customer changes details, or uploads a document
	actionSubmit     action = "submit"       // the customer asks for review
	actionApprove    action = "approve"      // a KYC officer approves
	actionReject     action = "reject"       // a KYC officer rejects
	actionMoreInfo   action = "request-info" // a KYC officer asks for more
	actionSuspend    action = "suspend"      // a branch manager freezes the customer
	actionReactivate action = "reactivate"   // and unfreezes them
)

// transitions is the whole lifecycle: from each status, the actions allowed,
// and the status each one leads to. Anything not here is refused.
var transitions = map[string]map[action]string{
	StatusPendingKYC: {
		actionEdit:   StatusPendingKYC,
		actionSubmit: StatusKYCSubmitted,
	},
	StatusRejected: {
		actionEdit:   StatusRejected,
		actionSubmit: StatusKYCSubmitted,
	},
	StatusKYCSubmitted: {
		actionApprove:  StatusActive,
		actionReject:   StatusRejected,
		actionMoreInfo: StatusPendingKYC, // back to them, to add what's missing
	},
	StatusActive: {
		actionSuspend: StatusSuspended,
	},
	StatusSuspended: {
		actionReactivate: StatusActive,
	},
}

// next returns the status a customer in status moves to after a, or an
// invalid_status_change error if a isn't allowed from there.
func next(status string, a action) (string, error) {
	if to, ok := transitions[status][a]; ok {
		return to, nil
	}
	return "", &apperr.RuleError{
		Code:    "invalid_status_change",
		Message: fmt.Sprintf("a customer who is %s can't %s", status, describe(a)),
	}
}

func describe(a action) string {
	switch a {
	case actionEdit:
		return "change their details or documents"
	case actionSubmit:
		return "be submitted for review"
	case actionApprove:
		return "be approved"
	case actionReject:
		return "be rejected"
	case actionMoreInfo:
		return "be asked for more information"
	case actionSuspend:
		return "be suspended"
	case actionReactivate:
		return "be reactivated"
	}
	return string(a)
}
