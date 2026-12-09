package payment

import (
	"context"
	"errors"
	"testing"
	"time"

	"digitalautonomy/internal/authz"

	"github.com/jackc/pgx/v5"
)

func newTestService(t *testing.T, tx *testTransaction) *Service {
	t.Helper()
	engine, err := authz.NewEngine("../../policies/delegation.cedar")
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	initiator := &fakePaymentInitiator{
		result: &SubmissionResult{
			DomesticPaymentID: "mock-payment-test-001",
			ConsentID:         "mock-consent-001",
			Status:            "ACSP",
		},
	}
	tx.initiator = initiator
	service := NewService(testStore{tx: tx}, engine, initiator)
	service.now = func() time.Time { return time.Unix(150, 0).UTC() }
	return service
}

type testStore struct {
	tx *testTransaction
}

func (s testStore) Begin(context.Context) (Transaction, error) {
	return s.tx, nil
}

type testTransaction struct {
	accountOwnerID     string
	accountOwnerErr    error
	links              []Delegation
	activeLink         Delegation
	activeLinkErr      error
	reviewLink         Delegation
	reviewLinkErr      error
	dailySpent         int64
	payment            Payment
	paymentErr         error
	created            Payment
	inserted           bool
	updated            bool
	committed          bool
	submissionRecorded bool
	initiator          *fakePaymentInitiator
}

func (tx *testTransaction) AccountOwner(context.Context, string) (string, error) {
	return tx.accountOwnerID, tx.accountOwnerErr
}

func (tx *testTransaction) ActiveDelegationsForOwner(context.Context, string, time.Time) ([]Delegation, error) {
	return tx.links, nil
}

func (tx *testTransaction) ActiveDelegation(context.Context, string, string) (Delegation, error) {
	return tx.activeLink, tx.activeLinkErr
}

func (tx *testTransaction) DelegationForPaymentReview(context.Context, string, string) (Delegation, error) {
	return tx.reviewLink, tx.reviewLinkErr
}

func (tx *testTransaction) DailySpend(context.Context, string, string, time.Time, time.Time) (int64, error) {
	return tx.dailySpent, nil
}

func (tx *testTransaction) CreatePayment(_ context.Context, payment Payment) (Payment, error) {
	tx.inserted = true
	payment.ID = "payment-1"
	payment.CreatedAt = time.Unix(150, 0).UTC()
	tx.created = payment
	return payment, nil
}

func (tx *testTransaction) PaymentForUpdate(context.Context, string) (Payment, error) {
	return tx.payment, tx.paymentErr
}

func (tx *testTransaction) SetPaymentStatus(_ context.Context, _ string, status string) (bool, error) {
	if tx.payment.Status != StatusPendingReview {
		return false, nil
	}
	tx.updated = true
	tx.payment.Status = status
	return true, nil
}

func (tx *testTransaction) Commit(context.Context) error {
	tx.committed = true
	return nil
}

func (tx *testTransaction) Rollback(context.Context) error {
	return nil
}

func (tx *testTransaction) RecordSubmission(
	_ context.Context,
	paymentID string,
	status Status,
	submission SubmissionResult,
) (bool, error) {
	var payment *Payment
	switch {
	case tx.created.ID == paymentID:
		payment = &tx.created
	case tx.payment.ID == paymentID:
		payment = &tx.payment
	default:
		return false, nil
	}

	if payment.Status != StatusApproved {
		return false, nil
	}

	payment.Status = string(status)
	payment.ProviderPaymentID = submission.DomesticPaymentID
	payment.ProviderConsentID = submission.ConsentID
	payment.ProviderStatus = submission.Status
	payment.ProviderStatusReason = submission.StatusReason
	tx.submissionRecorded = true
	return true, nil
}

func activeLink() Delegation {
	return Delegation{
		ID:                                   "link-1",
		PrimaryUserID:                        "owner-1",
		DelegateUserID:                       "delegate-1",
		Status:                               authz.LinkStatusActive,
		Permissions:                          []string{authz.PermissionViewTransactions, authz.PermissionInitiatePayment, authz.PermissionApprovePayment},
		ValidFrom:                            time.Unix(100, 0).UTC(),
		ValidUntil:                           timePtr(time.Unix(200, 0).UTC()),
		MaxTxThresholdMinor:                  int64Ptr(5000),
		DailyCapMinor:                        int64Ptr(20000),
		LimitsCurrencyCode:                   stringPtr(CurrencyGBP),
		PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAll,
		PrimaryPaymentApprovalThresholdMinor: int64Ptr(0),
	}
}

type fakePaymentInitiator struct {
	result *SubmissionResult
	err    error
	calls  int
}

func (f *fakePaymentInitiator) Submit(
	_ context.Context,
	_ Payment,
) (*SubmissionResult, error) {
	f.calls++
	return f.result, f.err
}

func TestInitiateDelegatePaymentOutcomes(t *testing.T) {
	tests := []struct {
		name         string
		amount       int64
		dailySpent   int64
		wantStatus   string
		wantErr      error
		wantInserted bool
	}{
		{
			name:         "within transaction threshold is submitted after provider accepts",
			amount:       1000,
			wantStatus:   string(StatusSubmitted),
			wantInserted: true,
		},
		{
			name:         "above transaction threshold awaits primary approval",
			amount:       5001,
			wantStatus:   StatusPendingReview,
			wantInserted: true,
		},
		{
			name:       "daily cap exceeded is blocked",
			amount:     1000,
			dailySpent: 19500,
			wantErr:    ErrForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := &testTransaction{
				accountOwnerID: "owner-1",
				activeLink:     activeLink(),
				dailySpent:     tt.dailySpent,
			}
			service := newTestService(t, tx)

			created, err := service.Initiate(context.Background(), "delegate-1", InitiateParams{
				AccountID:        "account-1",
				AmountPence:      tt.amount,
				RecipientName:    "Recipient",
				RecipientAccount: "GB00TEST",
			})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Initiate() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if tx.inserted {
					t.Fatal("blocked payment was inserted")
				}
				return
			}
			if created.Status != tt.wantStatus {
				t.Errorf("Initiate() status = %q, want %q", created.Status, tt.wantStatus)
			}
			if tt.wantStatus == string(StatusSubmitted) {
				if created.ProviderPaymentID != "mock-payment-test-001" ||
					created.ProviderStatus != "ACSP" ||
					!tx.submissionRecorded {
					t.Errorf("provider result was not persisted on the payment: %#v", created)
				}
			}
			if created.InitiatedByUserID != "delegate-1" {
				t.Errorf("initiator = %q, want delegate-1", created.InitiatedByUserID)
			}
			if created.CurrencyCode != CurrencyGBP || created.AmountPence != tt.amount {
				t.Errorf("payment money = %s %d pence, want GBP %d pence",
					created.CurrencyCode, created.AmountPence, tt.amount)
			}
			if tx.inserted != tt.wantInserted || !tx.committed {
				t.Errorf("inserted=%v committed=%v, want inserted=%v committed=true",
					tx.inserted, tx.committed, tt.wantInserted)
			}
			if tt.amount <= 5000 && tx.initiator.calls != 1 {
				t.Errorf("provider Submit() calls = %d, want 1", tx.initiator.calls)
			}
			if tt.wantStatus == StatusPendingReview && tx.initiator.calls != 0 {
				t.Errorf("provider Submit() calls = %d for pending payment, want 0", tx.initiator.calls)
			}
		})
	}
}

func TestInitiatePrimaryPaymentSelectsDelegate(t *testing.T) {
	link := activeLink()
	tx := &testTransaction{
		accountOwnerID: "owner-1",
		links:          []Delegation{link},
	}
	service := newTestService(t, tx)

	created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if err != nil {
		t.Fatalf("Initiate() error = %v", err)
	}
	if created.Status != StatusPendingReview || created.DelegateID == nil || *created.DelegateID != "delegate-1" {
		t.Fatalf("created payment = %#v, want pending review assigned to delegate-1", created)
	}
	if created.InitiatedByUserID != "owner-1" {
		t.Errorf("initiator = %q, want owner-1", created.InitiatedByUserID)
	}
}

func TestInitiatePrimaryPaymentNoneModeNeedsNoDelegateApproval(t *testing.T) {
	link := activeLink()
	link.PrimaryPaymentApprovalMode = authz.PrimaryPaymentApprovalModeNone
	link.PrimaryPaymentApprovalThresholdMinor = nil
	link.PrimaryPaymentApprovalCurrencyCode = nil
	link.Permissions = []string{authz.PermissionViewTransactions}
	tx := &testTransaction{
		accountOwnerID: "owner-1",
		links:          []Delegation{link},
	}
	service := newTestService(t, tx)

	created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if err != nil {
		t.Fatalf("Initiate() error = %v", err)
	}
	if created.Status != string(StatusSubmitted) {
		t.Errorf("Initiate() status = %q, want %q", created.Status, StatusSubmitted)
	}
	if created.DelegateID != nil {
		t.Errorf("Initiate() delegate ID = %v, want nil", created.DelegateID)
	}
	if !tx.inserted || !tx.committed {
		t.Errorf("inserted=%v committed=%v, want both true", tx.inserted, tx.committed)
	}
}

func TestInitiatePrimaryPaymentNeedsDelegateSelectionWhenMultipleLinksExist(t *testing.T) {
	first := activeLink()
	second := activeLink()
	second.ID = "link-2"
	second.DelegateUserID = "delegate-2"
	tx := &testTransaction{
		accountOwnerID: "owner-1",
		links:          []Delegation{first, second},
	}
	service := newTestService(t, tx)

	_, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if !errors.Is(err, ErrDelegateSelectionRequired) {
		t.Fatalf("Initiate() error = %v, want %v", err, ErrDelegateSelectionRequired)
	}
	if tx.inserted {
		t.Fatal("payment was inserted without selecting an approver")
	}
}

func TestInitiatePrimaryPaymentUsesSelectedDelegate(t *testing.T) {
	first := activeLink()
	second := activeLink()
	second.ID = "link-2"
	second.DelegateUserID = "delegate-2"
	tx := &testTransaction{
		accountOwnerID: "owner-1",
		links:          []Delegation{first, second},
	}
	service := newTestService(t, tx)

	created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		DelegateUserID:   "delegate-2",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if err != nil {
		t.Fatalf("Initiate() error = %v", err)
	}
	if created.DelegateID == nil || *created.DelegateID != "delegate-2" {
		t.Fatalf("selected delegate = %v, want delegate-2", created.DelegateID)
	}
}

func TestInitiatePrimaryPaymentThresholdMode(t *testing.T) {
	tests := []struct {
		name       string
		amount     int64
		wantStatus string
	}{
		{name: "at threshold", amount: 1000, wantStatus: string(StatusSubmitted)},
		{name: "above threshold", amount: 1001, wantStatus: StatusPendingReview},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link := activeLink()
			link.PrimaryPaymentApprovalMode = authz.PrimaryPaymentApprovalModeAboveThreshold
			link.PrimaryPaymentApprovalThresholdMinor = int64Ptr(1000)
			link.PrimaryPaymentApprovalCurrencyCode = stringPtr(CurrencyGBP)
			tx := &testTransaction{accountOwnerID: "owner-1", links: []Delegation{link}}
			service := newTestService(t, tx)

			created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
				AccountID:        "account-1",
				AmountPence:      tt.amount,
				RecipientName:    "Recipient",
				RecipientAccount: "GB00TEST",
			})
			if err != nil {
				t.Fatalf("Initiate() error = %v", err)
			}
			if created.Status != tt.wantStatus {
				t.Errorf("Initiate() status = %q, want %q", created.Status, tt.wantStatus)
			}
		})
	}
}

func TestInitiatePrimaryPaymentWithoutDelegationIsSubmitted(t *testing.T) {
	tx := &testTransaction{accountOwnerID: "owner-1"}
	service := newTestService(t, tx)

	created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if err != nil {
		t.Fatalf("Initiate() error = %v", err)
	}
	if created.Status != string(StatusSubmitted) || created.DelegateID != nil {
		t.Fatalf("created payment = %#v, want submitted with no delegate", created)
	}
}

func TestInitiateRejectedProviderSubmissionIsRecorded(t *testing.T) {
	tx := &testTransaction{accountOwnerID: "owner-1"}
	service := newTestService(t, tx)
	tx.initiator.result = &SubmissionResult{
		DomesticPaymentID: "mock-payment-rejected-001",
		ConsentID:         "mock-consent-001",
		Status:            "RJCT",
		StatusReason:      "Rejected by mock",
	}

	created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if err != nil {
		t.Fatalf("Initiate() error = %v", err)
	}
	if created.Status != string(StatusFailed) {
		t.Errorf("Initiate() status = %q, want %q", created.Status, StatusFailed)
	}
	if created.ProviderPaymentID != "mock-payment-rejected-001" ||
		created.ProviderStatus != "RJCT" ||
		created.ProviderStatusReason != "Rejected by mock" {
		t.Errorf("provider response fields = %#v, want rejection details recorded", created)
	}
	if !tx.submissionRecorded {
		t.Fatal("provider rejection was not recorded")
	}
}

func TestInitiateProviderErrorLeavesApprovedPaymentRecorded(t *testing.T) {
	tx := &testTransaction{accountOwnerID: "owner-1"}
	service := newTestService(t, tx)
	providerErr := errors.New("mock provider unavailable")
	tx.initiator.err = providerErr

	_, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if !errors.Is(err, providerErr) {
		t.Fatalf("Initiate() error = %v, want wrapped provider error %v", err, providerErr)
	}
	if !tx.committed || tx.created.Status != StatusApproved {
		t.Errorf("payment after provider error = %#v, committed=%v; want persisted approved payment",
			tx.created, tx.committed)
	}
	if tx.submissionRecorded {
		t.Fatal("submission should not be recorded when provider call fails")
	}
}

func TestInitiateRejectsIncompleteDelegateLimitConfiguration(t *testing.T) {
	link := activeLink()
	link.DailyCapMinor = nil
	tx := &testTransaction{
		accountOwnerID: "owner-1",
		activeLink:     link,
	}
	service := newTestService(t, tx)

	_, err := service.Initiate(context.Background(), "delegate-1", InitiateParams{
		AccountID:        "account-1",
		AmountPence:      1000,
		RecipientName:    "Recipient",
		RecipientAccount: "GB00TEST",
	})
	if !errors.Is(err, ErrAuthorizationConfigNotReady) {
		t.Fatalf("Initiate() error = %v, want %v", err, ErrAuthorizationConfigNotReady)
	}
	if tx.inserted {
		t.Fatal("payment was inserted with incomplete authorization settings")
	}
}

func TestAuthorizeViewTransactions(t *testing.T) {
	tests := []struct {
		name          string
		actorID       string
		activeLink    Delegation
		activeLinkErr error
		wantErr       error
	}{
		{
			name:       "account owner can view own transactions",
			actorID:    "owner-1",
			activeLink: activeLink(),
		},
		{
			name:       "delegate with view permission is allowed",
			actorID:    "delegate-1",
			activeLink: activeLink(),
		},
		{
			name:    "delegate without view permission is denied",
			actorID: "delegate-1",
			activeLink: func() Delegation {
				link := activeLink()
				link.Permissions = []string{authz.PermissionInitiatePayment}
				return link
			}(),
			wantErr: ErrForbidden,
		},
		{
			name:    "delegate with expired link is denied",
			actorID: "delegate-1",
			activeLink: func() Delegation {
				link := activeLink()
				link.ValidUntil = timePtr(time.Unix(149, 0).UTC())
				return link
			}(),
			wantErr: ErrForbidden,
		},
		{
			name:          "user with no delegation is denied",
			actorID:       "delegate-1",
			activeLinkErr: pgx.ErrNoRows,
			wantErr:       ErrForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := &testTransaction{
				accountOwnerID: "owner-1",
				activeLink:     tt.activeLink,
				activeLinkErr:  tt.activeLinkErr,
			}
			service := newTestService(t, tx)

			err := service.AuthorizeViewTransactions(context.Background(), tt.actorID, "account-1")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("AuthorizeViewTransactions() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && !tx.committed {
				t.Error("authorization transaction was not committed")
			}
		})
	}
}

func TestApprovePendingPayment(t *testing.T) {
	tests := []struct {
		name       string
		actorID    string
		payment    Payment
		link       Delegation
		wantErr    error
		wantUpdate bool
	}{
		{
			name:    "delegate approves primary-originated payment",
			actorID: "delegate-1",
			payment: Payment{
				ID:                "payment-1",
				OwnerID:           "owner-1",
				DelegateID:        stringPtr("delegate-1"),
				AccountID:         "account-1",
				AmountPence:       1000,
				CurrencyCode:      CurrencyGBP,
				InitiatedByUserID: "owner-1",
				Status:            StatusPendingReview,
			},
			link:       activeLink(),
			wantUpdate: true,
		},
		{
			name:    "primary approves delegate-originated payment after link revocation",
			actorID: "owner-1",
			payment: Payment{
				ID:                "payment-2",
				OwnerID:           "owner-1",
				DelegateID:        stringPtr("delegate-1"),
				AccountID:         "account-1",
				AmountPence:       1000,
				CurrencyCode:      CurrencyGBP,
				InitiatedByUserID: "delegate-1",
				Status:            StatusPendingReview,
			},
			link:       Delegation{Status: authz.LinkStatusRevoked},
			wantUpdate: true,
		},
		{
			name:    "unassigned user cannot approve",
			actorID: "other-user",
			payment: Payment{
				ID:                "payment-3",
				OwnerID:           "owner-1",
				DelegateID:        stringPtr("delegate-1"),
				AccountID:         "account-1",
				AmountPence:       1000,
				CurrencyCode:      CurrencyGBP,
				InitiatedByUserID: "owner-1",
				Status:            StatusPendingReview,
			},
			link:    activeLink(),
			wantErr: ErrForbidden,
		},
		{
			name:    "delegate cannot approve after link revocation",
			actorID: "delegate-1",
			payment: Payment{
				ID:                "payment-revoked",
				OwnerID:           "owner-1",
				DelegateID:        stringPtr("delegate-1"),
				AccountID:         "account-1",
				AmountPence:       1000,
				CurrencyCode:      CurrencyGBP,
				InitiatedByUserID: "owner-1",
				Status:            StatusPendingReview,
			},
			link: Delegation{
				ID:             "link-1",
				PrimaryUserID:  "owner-1",
				DelegateUserID: "delegate-1",
				Status:         authz.LinkStatusRevoked,
				Permissions:    []string{authz.PermissionApprovePayment},
				ValidFrom:      time.Unix(100, 0).UTC(),
				ValidUntil:     timePtr(time.Unix(200, 0).UTC()),
			},
			wantErr: ErrForbidden,
		},
		{
			name:    "already approved payment cannot be approved again",
			actorID: "owner-1",
			payment: Payment{
				ID:                "payment-4",
				OwnerID:           "owner-1",
				DelegateID:        stringPtr("delegate-1"),
				AccountID:         "account-1",
				AmountPence:       1000,
				CurrencyCode:      CurrencyGBP,
				InitiatedByUserID: "delegate-1",
				Status:            StatusApproved,
			},
			wantErr: ErrPaymentNotPending,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := &testTransaction{
				payment:    tt.payment,
				reviewLink: tt.link,
			}
			service := newTestService(t, tx)

			approved, err := service.Approve(context.Background(), tt.actorID, tt.payment.ID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Approve() error = %v, want %v", err, tt.wantErr)
			}
			if tx.updated != tt.wantUpdate {
				t.Errorf("payment updated = %v, want %v", tx.updated, tt.wantUpdate)
			}
			if tt.wantUpdate {
				if approved.Status != string(StatusSubmitted) || !tx.committed {
					t.Errorf("approved payment = %#v, committed=%v", approved, tx.committed)
				}
				if !tx.submissionRecorded {
					t.Error("provider response was not recorded after approval")
				}
			}
		})
	}
}

func TestApproveMissingPayment(t *testing.T) {
	tx := &testTransaction{paymentErr: pgx.ErrNoRows}
	service := newTestService(t, tx)

	_, err := service.Approve(context.Background(), "owner-1", "missing")
	if !errors.Is(err, ErrPaymentNotFound) {
		t.Fatalf("Approve() error = %v, want %v", err, ErrPaymentNotFound)
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}

func stringPtr(value string) *string {
	return &value
}

func timePtr(value time.Time) *time.Time {
	return &value
}
