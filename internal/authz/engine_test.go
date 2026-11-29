package authz

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEvaluatePayment(t *testing.T) {
	engine, err := NewEngine(filepath.Join("..", "..", "policies", "delegation.cedar"))
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	tests := []struct {
		name    string
		change  func(*PaymentAuthorization)
		want    DecisionOutcome
		wantErr error
	}{
		{
			name: "within limits is allowed",
			want: OutcomeAllow,
		},
		{
			name: "validity boundary is inclusive",
			change: func(input *PaymentAuthorization) {
				input.Now = input.ValidFrom
			},
			want: OutcomeAllow,
		},
		{
			name: "approval role cannot initiate",
			change: func(input *PaymentAuthorization) {
				input.Role = RoleApproval
			},
			want: OutcomeBlock,
		},
		{
			name: "read-only role cannot initiate",
			change: func(input *PaymentAuthorization) {
				input.Role = RoleReadOnly
			},
			want: OutcomeBlock,
		},
		{
			name: "revoked link is denied",
			change: func(input *PaymentAuthorization) {
				input.LinkStatus = LinkStatusRevoked
			},
			want: OutcomeBlock,
		},
		{
			name: "payment before validity window is denied",
			change: func(input *PaymentAuthorization) {
				input.Now = 99
			},
			want: OutcomeBlock,
		},
		{
			name: "different account owner is denied",
			change: func(input *PaymentAuthorization) {
				input.AccountOwnerID = "another-owner"
			},
			want: OutcomeBlock,
		},
		{
			name: "unknown role is rejected",
			change: func(input *PaymentAuthorization) {
				input.Role = "unexpected"
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "negative amount is rejected",
			change: func(input *PaymentAuthorization) {
				input.Amount = -1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
		{
			name: "validity end before start is rejected",
			change: func(input *PaymentAuthorization) {
				input.ValidUntil = input.ValidFrom - 1
			},
			want:    OutcomeBlock,
			wantErr: ErrInvalidPaymentInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := PaymentAuthorization{
				DelegateID:       "delegate-1",
				OwnerID:          "owner-1",
				AccountOwnerID:   "owner-1",
				AccountID:        "account-1",
				LinkID:           "link-1",
				LinkStatus:       LinkStatusActive,
				Role:             RoleInitiation,
				ValidFrom:        100,
				ValidUntil:       200,
				Now:              150,
				Amount:           50,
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
