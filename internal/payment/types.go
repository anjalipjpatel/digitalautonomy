package payment

import (
	"digitalautonomy/internal/authz"
	"time"
)

const (
	CurrencyGBP         = "GBP"
	StatusPendingReview = "pending_review"
	StatusApproved      = "approved"
	StatusDenied        = "denied"
	StatusExecuted      = "executed"
	StatusFailed        = "failed"
)

type Payment struct {
	ID                string    `json:"id"`
	OwnerID           string    `json:"owner_id"`
	DelegateID        *string   `json:"delegate_id,omitempty"`
	AccountID         string    `json:"account_id"`
	AmountPence       int64     `json:"amount_pence"`
	CurrencyCode      string    `json:"currency_code"`
	InitiatedByUserID string    `json:"initiated_by_user_id"`
	RecipientName     string    `json:"recipient_name"`
	RecipientAccount  string    `json:"recipient_account"`
	Reference         string    `json:"reference,omitempty"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
}

type InitiateParams struct {
	AccountID        string
	DelegateUserID   string
	AmountPence      int64
	RecipientName    string
	RecipientAccount string
	Reference        string
}

type Delegation struct {
	ID                                   string
	PrimaryUserID                        string
	DelegateUserID                       string
	Status                               string
	Permissions                          []string
	ValidFrom                            time.Time
	ValidUntil                           *time.Time
	MaxTxThresholdMinor                  *int64
	DailyCapMinor                        *int64
	LimitsCurrencyCode                   *string
	PrimaryPaymentApprovalMode           authz.ApprovalMode
	PrimaryPaymentApprovalThresholdMinor *int64
	PrimaryPaymentApprovalCurrencyCode   *string
}
