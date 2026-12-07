package authz

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEvaluatePayment(t *testing.T) {
	engine := newTestEngine(t)

	tests := []struct {
		name    string
		change  func(*InitiatePaymentAuthorization)
		want    DecisionOutcome
		wantErr error
	}{
		{
			name: "within limits is allowed",
			want: OutcomeAllow,
		},
		{
			name: "validity boundaries are inclusive",
			change: func(input *InitiatePaymentAuthorization) {
				input.Now = input.ValidUntil
			},
			want: OutcomeAllow,
		},
		{
			name: "approval permission alone cannot initiate",
			change: func(input *InitiatePaymentAuthorization) {
				input.Permissions = []string{PermissionViewTransactions, PermissionApprovePayment}
			},
			want: OutcomeBlock,
		},
		{
			name: "read permission alone cannot initiate",
			change: func(input *InitiatePaymentAuthorization) {
				input.Permissions = []string{PermissionViewTransactions}
			},
			want: OutcomeBlock,
		},
		{
			name: "missing initiation permission is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.Permissions = []string{PermissionApprovePayment}
			},
			want: OutcomeBlock,
		},
		{
			name: "pending link is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.LinkStatus = LinkStatusPending
			},
			want: OutcomeBlock,
		},
		{
			name: "revoked link is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.LinkStatus = LinkStatusRevoked
			},
			want: OutcomeBlock,
		},
		{
			name: "expired status is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.LinkStatus = LinkStatusExpired
			},
			want: OutcomeBlock,
		},
		{
			name: "InitiatePaymentAuthorization before validity window is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.Now = input.ValidFrom - 1
			},
			want: OutcomeBlock,
		},
		{
			name: "InitiatePaymentAuthorization after validity window is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.Now = input.ValidUntil + 1
			},
			want: OutcomeBlock,
		},
		{
			name: "different account owner is denied",
			change: func(input *InitiatePaymentAuthorization) {
				input.AccountOwnerID = "another-owner"
			},
			want: OutcomeBlock,
		},
		{
			name: "daily cap boundary is allowed",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 100
				input.DailySpent = 900
			},
			want: OutcomeAllow,
		},
		{
			name: "daily cap exceeded is blocked",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 101
				input.DailySpent = 900
			},
			want: OutcomeBlock,
		},
		{
			name: "untrusted recipient requires primary approval below transaction threshold",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 50
				input.RecipientTrusted = false
			},
			want: OutcomeRequirePrimaryApproval,
		},
		{
			name: "trusted recipient above transaction threshold requires primary approval",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 101
				input.RecipientTrusted = true
			},
			want: OutcomeRequirePrimaryApproval,
		},
		{
			name: "trusted recipient at transaction threshold is allowed",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 100
				input.RecipientTrusted = true
			},
			want: OutcomeAllow,
		},
		{
			name: "daily cap takes precedence over primary approval escalation",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 101
				input.DailySpent = 900
				input.RecipientTrusted = false
			},
			want: OutcomeBlock,
		},
		{
			name: "unknown permission is rejected",
			change: func(input *InitiatePaymentAuthorization) {
				input.Permissions = []string{"unexpected"}
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "negative amount is rejected",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = -1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "negative daily spending is rejected",
			change: func(input *InitiatePaymentAuthorization) {
				input.DailySpent = -1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "validity end before start is rejected",
			change: func(input *InitiatePaymentAuthorization) {
				input.ValidUntil = input.ValidFrom - 1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "daily spending overflow is rejected",
			change: func(input *InitiatePaymentAuthorization) {
				input.Amount = 1
				input.DailySpent = int64(^uint64(0) >> 1)
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := InitiatePaymentAuthorization{
				DelegateID:       "delegate-1",
				OwnerID:          "owner-1",
				AccountOwnerID:   "owner-1",
				AccountID:        "account-1",
				LinkID:           "link-1",
				LinkStatus:       LinkStatusActive,
				Permissions:      []string{PermissionViewTransactions, PermissionInitiatePayment},
				ValidFrom:        100,
				ValidUntil:       200,
				MaxTxThreshold:   100,
				DailyCap:         1000,
				Now:              150,
				Amount:           50,
				DailySpent:       200,
				RecipientTrusted: true,
			}
			if tt.change != nil {
				tt.change(&input)
			}

			got, err := engine.EvaluatePayment(input)
			if got != tt.want {
				t.Errorf("EvaluatePayment() outcome = %q, want %q", got, tt.want)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("EvaluatePayment() error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvaluatePrimaryPayment(t *testing.T) {
	engine := newTestEngine(t)

	tests := []struct {
		name    string
		change  func(*PrimaryPaymentAuthorization)
		want    DecisionOutcome
		wantErr error
	}{
		{
			name: "all mode requires delegate approval",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalMode = PrimaryPaymentApprovalModeAll
				input.Amount = 10
			},
			want: OutcomeRequireDelegateApproval,
		},
		{
			name: "above-threshold mode requires approval above threshold",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalMode = PrimaryPaymentApprovalModeAboveThreshold
				input.ApprovalThreshold = 100
				input.Amount = 101
			},
			want: OutcomeRequireDelegateApproval,
		},
		{
			name: "amount equal to threshold does not require approval",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalMode = PrimaryPaymentApprovalModeAboveThreshold
				input.ApprovalThreshold = 100
				input.Amount = 100
			},
			want: OutcomeAllow,
		},
		{
			name: "amount below threshold does not require approval",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalMode = PrimaryPaymentApprovalModeAboveThreshold
				input.ApprovalThreshold = 100
				input.Amount = 99
			},
			want: OutcomeAllow,
		},
		{
			name: "different account owner is denied",
			change: func(input *PrimaryPaymentAuthorization) {
				input.AccountOwnerID = "another-owner"
			},
			want: OutcomeBlock,
		},
		{
			name: "inactive delegation is denied",
			change: func(input *PrimaryPaymentAuthorization) {
				input.LinkStatus = LinkStatusRevoked
			},
			want: OutcomeBlock,
		},
		{
			name: "outside delegation validity window is denied",
			change: func(input *PrimaryPaymentAuthorization) {
				input.Now = input.ValidUntil + 1
			},
			want: OutcomeBlock,
		},
		{
			name: "unknown approval mode is rejected",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalMode = "unexpected"
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPrimaryPaymentInput,
		},
		{
			name: "negative threshold is rejected",
			change: func(input *PrimaryPaymentAuthorization) {
				input.ApprovalThreshold = -1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPrimaryPaymentInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := PrimaryPaymentAuthorization{
				PrimaryUserID:     "owner-1",
				AccountOwnerID:    "owner-1",
				AccountID:         "account-1",
				LinkID:            "link-1",
				LinkStatus:        LinkStatusActive,
				LinkOwnerID:       "owner-1",
				LinkDelegateID:    "delegate-1",
				ValidFrom:         100,
				ValidUntil:        200,
				Now:               150,
				Amount:            50,
				ApprovalMode:      PrimaryPaymentApprovalModeAll,
				ApprovalThreshold: 0,
			}
			if tt.change != nil {
				tt.change(&input)
			}

			got, err := engine.EvaluatePrimaryPayment(input)
			if got != tt.want {
				t.Errorf("EvaluatePrimaryPayment() outcome = %q, want %q", got, tt.want)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("EvaluatePrimaryPayment() error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvaluateViewTransactions(t *testing.T) {
	engine := newTestEngine(t)

	tests := []struct {
		name    string
		change  func(*ViewTransactionsAuthorization)
		want    DecisionOutcome
		wantErr error
	}{
		{
			name: "matching active link allows viewing",
			want: OutcomeAllow,
		},
		{
			name: "validity boundaries are inclusive",
			change: func(input *ViewTransactionsAuthorization) {
				input.Now = input.ValidFrom
			},
			want: OutcomeAllow,
		},
		{
			name: "missing view permission is denied",
			change: func(input *ViewTransactionsAuthorization) {
				input.Permissions = []string{PermissionApprovePayment}
			},
			want: OutcomeBlock,
		},
		{
			name: "different account owner is denied",
			change: func(input *ViewTransactionsAuthorization) {
				input.AccountOwnerID = "another-owner"
			},
			want: OutcomeBlock,
		},
		{
			name: "inactive link is denied",
			change: func(input *ViewTransactionsAuthorization) {
				input.LinkStatus = LinkStatusRevoked
			},
			want: OutcomeBlock,
		},
		{
			name: "request outside link validity window is denied",
			change: func(input *ViewTransactionsAuthorization) {
				input.Now = input.ValidUntil + 1
			},
			want: OutcomeBlock,
		},
		{
			name: "unknown permission is rejected",
			change: func(input *ViewTransactionsAuthorization) {
				input.Permissions = []string{"unexpected"}
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidViewTransactionsInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := ViewTransactionsAuthorization{
				DelegateID:     "delegate-1",
				OwnerID:        "owner-1",
				AccountOwnerID: "owner-1",
				AccountID:      "account-1",
				LinkID:         "link-1",
				LinkStatus:     LinkStatusActive,
				Permissions:    []string{PermissionViewTransactions},
				ValidFrom:      100,
				ValidUntil:     200,
				Now:            150,
			}
			if tt.change != nil {
				tt.change(&input)
			}

			got, err := engine.EvaluateViewTransactions(input)
			if got != tt.want {
				t.Errorf("EvaluateViewTransactions() outcome = %q, want %q", got, tt.want)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("EvaluateViewTransactions() error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvaluatePaymentApproval(t *testing.T) {
	engine := newTestEngine(t)

	tests := []struct {
		name    string
		change  func(*PaymentApprovalAuthorization)
		want    DecisionOutcome
		wantErr error
	}{
		{
			name: "assigned pending InitiatePaymentAuthorization is allowed",
			want: OutcomeAllow,
		},
		{
			name: "validity boundaries are inclusive",
			change: func(input *PaymentApprovalAuthorization) {
				input.Now = input.ValidUntil
			},
			want: OutcomeAllow,
		},
		{
			name: "missing approval permission is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.Permissions = []string{PermissionViewTransactions}
			},
			want: OutcomeBlock,
		},
		{
			name: "InitiatePaymentAuthorization assigned to another delegate is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentDelegateID = "another-delegate"
			},
			want: OutcomeBlock,
		},
		{
			name: "delegate cannot approve a InitiatePaymentAuthorization they initiated",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentInitiatorID = input.DelegateID
			},
			want: OutcomeBlock,
		},
		{
			name: "InitiatePaymentAuthorization owned by another user is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentOwnerID = "another-owner"
			},
			want: OutcomeBlock,
		},
		{
			name: "non-pending InitiatePaymentAuthorization is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentStatus = "approved"
			},
			want: OutcomeBlock,
		},
		{
			name: "inactive link is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.LinkStatus = LinkStatusRevoked
			},
			want: OutcomeBlock,
		},
		{
			name: "InitiatePaymentAuthorization outside link validity window is denied",
			change: func(input *PaymentApprovalAuthorization) {
				input.Now = input.ValidUntil + 1
			},
			want: OutcomeBlock,
		},
		{
			name: "empty InitiatePaymentAuthorization ID is rejected",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentID = " "
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "unknown permission is rejected",
			change: func(input *PaymentApprovalAuthorization) {
				input.Permissions = []string{"unexpected"}
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "negative InitiatePaymentAuthorization amount is rejected",
			change: func(input *PaymentApprovalAuthorization) {
				input.PaymentAmount = -1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := PaymentApprovalAuthorization{
				DelegateID:         "delegate-1",
				LinkOwnerID:        "owner-1",
				PaymentOwnerID:     "owner-1",
				PaymentDelegateID:  "delegate-1",
				PaymentInitiatorID: "owner-1",
				LinkID:             "link-1",
				PaymentID:          "InitiatePaymentAuthorization-1",
				LinkStatus:         LinkStatusActive,
				PaymentStatus:      "pending_review",
				Permissions:        []string{PermissionViewTransactions, PermissionApprovePayment},
				ValidFrom:          100,
				ValidUntil:         200,
				Now:                150,
				PaymentAmount:      5000,
			}
			if tt.change != nil {
				tt.change(&input)
			}

			got, err := engine.EvaluatePaymentApproval(input)
			if got != tt.want {
				t.Errorf("EvaluatePaymentApproval() outcome = %q, want %q", got, tt.want)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("EvaluatePaymentApproval() error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvaluatePrimaryPaymentApproval(t *testing.T) {
	engine := newTestEngine(t)

	tests := []struct {
		name   string
		change func(*PrimaryPaymentApprovalAuthorization)
		want   DecisionOutcome
	}{
		{
			name: "owner can approve pending delegate-initiated InitiatePaymentAuthorization",
			want: OutcomeAllow,
		},
		{
			name: "different user cannot approve InitiatePaymentAuthorization",
			change: func(input *PrimaryPaymentApprovalAuthorization) {
				input.PrimaryUserID = "another-user"
			},
			want: OutcomeBlock,
		},
		{
			name: "owner cannot use this action for their own initiated InitiatePaymentAuthorization",
			change: func(input *PrimaryPaymentApprovalAuthorization) {
				input.PaymentInitiatorID = input.PrimaryUserID
			},
			want: OutcomeBlock,
		},
		{
			name: "non-pending InitiatePaymentAuthorization cannot be approved",
			change: func(input *PrimaryPaymentApprovalAuthorization) {
				input.PaymentStatus = "approved"
			},
			want: OutcomeBlock,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := PrimaryPaymentApprovalAuthorization{
				PrimaryUserID:      "owner-1",
				PaymentOwnerID:     "owner-1",
				PaymentDelegateID:  "delegate-1",
				PaymentInitiatorID: "delegate-1",
				PaymentID:          "InitiatePaymentAuthorization-1",
				PaymentStatus:      "pending_review",
				PaymentAmount:      5000,
			}
			if tt.change != nil {
				tt.change(&input)
			}

			got, err := engine.EvaluatePrimaryPaymentApproval(input)
			if got != tt.want {
				t.Errorf("EvaluatePrimaryPaymentApproval() outcome = %q, want %q", got, tt.want)
			}
			if err != nil {
				t.Errorf("EvaluatePrimaryPaymentApproval() error = %v, want nil", err)
			}
		})
	}
}

func TestRoleToPermissions(t *testing.T) {
	tests := []struct {
		role Role
		want []string
	}{
		{role: RoleReadOnly, want: []string{PermissionViewTransactions}},
		{role: RoleApproval, want: []string{PermissionViewTransactions, PermissionApprovePayment}},
		{role: RoleInitiation, want: []string{PermissionViewTransactions, PermissionApprovePayment, PermissionInitiatePayment}},
	}

	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			got, ok := PermissionsForRole(tt.role)
			if !ok {
				t.Fatalf("PermissionsForRole(%q) was not recognized", tt.role)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("PermissionsForRole(%q) = %v, want %v", tt.role, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("PermissionsForRole(%q) = %v, want %v", tt.role, got, tt.want)
					break
				}
			}
		})
	}
}

func TestRoleToPermissionsRejectsUnknownRole(t *testing.T) {
	if _, ok := PermissionsForRole(Role("unknown")); ok {
		t.Fatal("PermissionsForRole(unknown) succeeded, want false")
	}
}

func TestNewEngineRejectsUnreadablePolicyFile(t *testing.T) {
	_, err := NewEngine(filepath.Join(t.TempDir(), "missing.cedar"))
	if err == nil {
		t.Fatal("NewEngine() error = nil, want unreadable policy error")
	}
}

func TestNewEngineRejectsEmptyPolicyFile(t *testing.T) {
	policyFile := filepath.Join(t.TempDir(), "empty.cedar")
	if err := os.WriteFile(policyFile, nil, 0o600); err != nil {
		t.Fatalf("write empty policy file: %v", err)
	}
	if _, err := NewEngine(policyFile); err == nil {
		t.Fatal("NewEngine() error = nil, want empty policy error")
	}
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()

	engine, err := NewEngine(filepath.Join("..", "..", "policies", "delegation.cedar"))
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	return engine
}
