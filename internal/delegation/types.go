package delegation

import "time"

type ApprovalMode string

const (
	ApprovalModeNone           ApprovalMode = "none"
	ApprovalModeAboveThreshold ApprovalMode = "above_threshold"
	ApprovalModeAll            ApprovalMode = "all"
)

type Link struct {
	ID                                   string     `json:"id"`
	PrimaryUserID                        string     `json:"primary_user_id"`
	DelegateUserID                       string     `json:"delegate_user_id"`
	ValidFrom                            time.Time  `json:"valid_from"`
	ValidUntil                           *time.Time `json:"valid_until,omitempty"`
	Status                               string     `json:"status"`
	Permissions                          []string   `json:"permissions"`
	MaxTxThresholdMinor                  *int64     `json:"max_tx_threshold_minor,omitempty"`
	DailyCapMinor                        *int64     `json:"daily_cap_minor,omitempty"`
	LimitsCurrencyCode                   *string    `json:"limits_currency_code,omitempty"`
	PrimaryPaymentApprovalMode           string     `json:"primary_payment_approval_mode"`
	PrimaryPaymentApprovalThresholdMinor *int64     `json:"primary_payment_approval_threshold_minor,omitempty"`
	PrimaryPaymentApprovalCurrencyCode   *string    `json:"primary_payment_approval_currency_code,omitempty"`
}

type CreateParams struct {
	PrimaryUserID                        string
	DelegateUserID                       string
	DelegateEmail                        string
	Permissions                          []string
	ValidUntil                           *time.Time
	MaxTxThresholdMinor                  *int64
	DailyCapMinor                        *int64
	LimitsCurrencyCode                   *string
	PrimaryPaymentApprovalMode           ApprovalMode
	PrimaryPaymentApprovalThresholdMinor *int64
	PrimaryPaymentApprovalCurrencyCode   *string
}
