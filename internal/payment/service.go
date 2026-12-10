package payment

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"digitalautonomy/internal/authz"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidInput                = errors.New("invalid payment input")
	ErrForbidden                   = errors.New("payment action is not authorized")
	ErrPaymentNotFound             = errors.New("payment not found")
	ErrPaymentNotPending           = errors.New("payment is not pending review")
	ErrDelegateSelectionRequired   = errors.New("a delegate must be selected")
	ErrAuthorizationConfigNotReady = errors.New("payment authorization settings are incomplete")
	ErrApprovalUnavailable         = errors.New("configured delegate cannot approve payments")
)

type authorizer interface {
	EvaluatePayment(authz.InitiatePaymentAuthorization) (authz.DecisionOutcome, error)
	EvaluatePrimaryPayment(authz.PrimaryPaymentAuthorization) (authz.DecisionOutcome, error)
	EvaluatePaymentApproval(authz.PaymentApprovalAuthorization) (authz.DecisionOutcome, error)
	EvaluatePrimaryPaymentApproval(authz.PrimaryPaymentApprovalAuthorization) (authz.DecisionOutcome, error)
	EvaluateViewTransactions(authz.ViewTransactionsAuthorization) (authz.DecisionOutcome, error)
}

type Service struct {
	store     Store
	engine    authorizer
	initiator PaymentInitiator // OB integration
	now       func() time.Time
}

func NewService(store Store, engine authorizer, initiator PaymentInitiator) *Service {
	return &Service{
		store:     store,
		engine:    engine,
		initiator: initiator,
		now:       time.Now,
	}
}

func (s *Service) Initiate(ctx context.Context, actorID string, params InitiateParams) (Payment, error) {
	if strings.TrimSpace(actorID) == "" ||
		strings.TrimSpace(params.AccountID) == "" ||
		params.AmountPence <= 0 ||
		strings.TrimSpace(params.RecipientName) == "" ||
		strings.TrimSpace(params.RecipientAccount) == "" ||
		len(params.RecipientName) > 255 ||
		len(params.RecipientAccount) > 255 ||
		len(params.Reference) > 255 {
		return Payment{}, ErrInvalidInput
	}

	params.RecipientName = strings.TrimSpace(params.RecipientName)
	params.RecipientAccount = strings.TrimSpace(params.RecipientAccount)
	params.DelegateUserID = strings.TrimSpace(params.DelegateUserID)

	tx, err := s.store.Begin(ctx)
	if err != nil {
		return Payment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	accountOwnerID, err := tx.AccountOwner(ctx, params.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrForbidden
	}
	if err != nil {
		return Payment{}, err
	}

	now := s.now().UTC()
	payment := Payment{
		OwnerID:           accountOwnerID,
		AccountID:         params.AccountID,
		AmountPence:       params.AmountPence,
		CurrencyCode:      CurrencyGBP,
		InitiatedByUserID: actorID,
		RecipientName:     params.RecipientName,
		RecipientAccount:  params.RecipientAccount,
		Reference:         params.Reference,
	}

	switch {
	case actorID == accountOwnerID:
		delegations, err := tx.ActiveDelegationsForOwner(ctx, accountOwnerID, now)
		if err != nil {
			return Payment{}, err
		}
		link, err := selectDelegate(delegations, params.DelegateUserID)
		if err != nil {
			return Payment{}, err
		}
		if link == nil {
			payment.Status = StatusApproved
			break
		}
		if err := validatePrimaryApprovalSettings(*link); err != nil {
			return Payment{}, err
		}

		outcome, err := s.engine.EvaluatePrimaryPayment(authz.PrimaryPaymentAuthorization{
			PrimaryUserID:     actorID,
			AccountOwnerID:    accountOwnerID,
			AccountID:         params.AccountID,
			LinkID:            link.ID,
			LinkStatus:        link.Status,
			LinkOwnerID:       link.PrimaryUserID,
			LinkDelegateID:    link.DelegateUserID,
			ValidFrom:         link.ValidFrom.Unix(),
			ValidUntil:        validUntilUnix(link.ValidUntil),
			Now:               now.Unix(),
			Amount:            params.AmountPence,
			ApprovalMode:      link.PrimaryPaymentApprovalMode,
			ApprovalThreshold: valueOrZero(link.PrimaryPaymentApprovalThresholdMinor),
		})
		if err != nil {
			return Payment{}, fmt.Errorf("evaluating primary payment: %w", err)
		}
		switch outcome {
		case authz.OutcomeAllow:
			payment.Status = StatusApproved
		case authz.OutcomeRequireDelegateApproval:
			if !hasPermission(link.Permissions, authz.PermissionApprovePayment) {
				return Payment{}, ErrApprovalUnavailable
			}
			payment.Status = StatusPendingReview
			payment.DelegateID = stringPointer(link.DelegateUserID)
		default:
			return Payment{}, ErrForbidden
		}
	case params.DelegateUserID != "":
		return Payment{}, ErrInvalidInput
	default:
		link, err := tx.ActiveDelegation(ctx, accountOwnerID, actorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Payment{}, ErrForbidden
		}
		if err != nil {
			return Payment{}, err
		}
		if link.MaxTxThresholdMinor == nil ||
			link.DailyCapMinor == nil ||
			link.LimitsCurrencyCode == nil ||
			*link.LimitsCurrencyCode != CurrencyGBP ||
			*link.MaxTxThresholdMinor < 0 ||
			*link.DailyCapMinor < 0 {
			return Payment{}, ErrAuthorizationConfigNotReady
		}

		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		dailySpent, err := tx.DailySpend(ctx, accountOwnerID, actorID, dayStart, dayStart.Add(24*time.Hour))
		if err != nil {
			return Payment{}, err
		}
		payment.DelegateID = stringPointer(actorID)
		outcome, err := s.engine.EvaluatePayment(authz.InitiatePaymentAuthorization{
			DelegateID:     actorID,
			OwnerID:        accountOwnerID,
			AccountOwnerID: accountOwnerID,
			AccountID:      params.AccountID,
			LinkID:         link.ID,
			LinkStatus:     link.Status,
			Permissions:    link.Permissions,
			ValidFrom:      link.ValidFrom.Unix(),
			ValidUntil:     validUntilUnix(link.ValidUntil),
			Now:            now.Unix(),
			Amount:         params.AmountPence,
			DailySpent:     dailySpent,
			MaxTxThreshold: *link.MaxTxThresholdMinor,
			DailyCap:       *link.DailyCapMinor,
		})
		if err != nil {
			return Payment{}, fmt.Errorf("evaluating delegate payment: %w", err)
		}
		switch outcome {
		case authz.OutcomeAllow:
			payment.Status = StatusApproved
		case authz.OutcomeRequirePrimaryApproval:
			payment.Status = StatusPendingReview
		default:
			return Payment{}, ErrForbidden
		}
	}

	created, err := tx.CreatePayment(ctx, payment)
	if err != nil {
		return Payment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, err
	}
	if created.Status == StatusApproved {
		return s.submitApprovedPayment(ctx, created)
	}
	return created, nil
}

func (s *Service) Approve(ctx context.Context, actorID, paymentID string) (Payment, error) {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(paymentID) == "" {
		return Payment{}, ErrInvalidInput
	}

	tx, err := s.store.Begin(ctx)
	if err != nil {
		return Payment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	payment, err := tx.PaymentForUpdate(ctx, paymentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrPaymentNotFound
	}
	if err != nil {
		return Payment{}, err
	}
	if payment.Status != StatusPendingReview {
		return Payment{}, ErrPaymentNotPending
	}
	if payment.CurrencyCode != CurrencyGBP || payment.InitiatedByUserID == "" {
		return Payment{}, ErrAuthorizationConfigNotReady
	}
	if payment.DelegateID == nil {
		return Payment{}, ErrForbidden
	}

	var outcome authz.DecisionOutcome
	switch {
	case payment.InitiatedByUserID == payment.OwnerID && actorID == *payment.DelegateID:
		link, err := tx.DelegationForPaymentReview(ctx, payment.OwnerID, *payment.DelegateID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Payment{}, ErrForbidden
		}
		if err != nil {
			return Payment{}, err
		}
		outcome, err = s.engine.EvaluatePaymentApproval(authz.PaymentApprovalAuthorization{
			DelegateID:         actorID,
			LinkOwnerID:        link.PrimaryUserID,
			PaymentOwnerID:     payment.OwnerID,
			PaymentDelegateID:  *payment.DelegateID,
			PaymentInitiatorID: payment.InitiatedByUserID,
			LinkID:             link.ID,
			PaymentID:          payment.ID,
			LinkStatus:         link.Status,
			PaymentStatus:      payment.Status,
			Permissions:        link.Permissions,
			ValidFrom:          link.ValidFrom.Unix(),
			ValidUntil:         validUntilUnix(link.ValidUntil),
			Now:                s.now().UTC().Unix(),
			PaymentAmount:      payment.AmountPence,
		})
		if err != nil {
			return Payment{}, fmt.Errorf("evaluating delegate payment approval: %w", err)
		}
	case payment.InitiatedByUserID == *payment.DelegateID && actorID == payment.OwnerID:
		outcome, err = s.engine.EvaluatePrimaryPaymentApproval(authz.PrimaryPaymentApprovalAuthorization{
			PrimaryUserID:      actorID,
			PaymentOwnerID:     payment.OwnerID,
			PaymentDelegateID:  *payment.DelegateID,
			PaymentInitiatorID: payment.InitiatedByUserID,
			PaymentID:          payment.ID,
			PaymentStatus:      payment.Status,
			PaymentAmount:      payment.AmountPence,
		})
		if err != nil {
			return Payment{}, fmt.Errorf("evaluating primary payment approval: %w", err)
		}
	default:
		return Payment{}, ErrForbidden
	}

	if outcome != authz.OutcomeAllow {
		return Payment{}, ErrForbidden
	}
	updated, err := tx.SetPaymentStatus(ctx, payment.ID, StatusApproved)
	if err != nil {
		return Payment{}, err
	}
	if !updated {
		return Payment{}, ErrPaymentNotPending
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, err
	}
	payment.Status = StatusApproved
	return s.submitApprovedPayment(ctx, payment)
}

func selectDelegate(delegations []Delegation, requestedDelegateID string) (*Delegation, error) {
	if len(delegations) == 0 {
		if requestedDelegateID != "" {
			return nil, ErrForbidden
		}
		return nil, nil
	}
	if requestedDelegateID == "" {
		if len(delegations) != 1 {
			return nil, ErrDelegateSelectionRequired
		}
		return &delegations[0], nil
	}
	for i := range delegations {
		if delegations[i].DelegateUserID == requestedDelegateID {
			return &delegations[i], nil
		}
	}
	return nil, ErrForbidden
}

func validUntilUnix(value *time.Time) int64 {
	if value == nil {
		return math.MaxInt64
	}
	return value.Unix()
}

func validatePrimaryApprovalSettings(link Delegation) error {
	switch link.PrimaryPaymentApprovalMode {
	case authz.PrimaryPaymentApprovalModeAll:
		return nil
	case authz.PrimaryPaymentApprovalModeAboveThreshold:
		if link.PrimaryPaymentApprovalThresholdMinor != nil &&
			*link.PrimaryPaymentApprovalThresholdMinor >= 0 &&
			link.PrimaryPaymentApprovalCurrencyCode != nil &&
			*link.PrimaryPaymentApprovalCurrencyCode == CurrencyGBP {
			return nil
		}
	case authz.PrimaryPaymentApprovalModeNone:
		if link.PrimaryPaymentApprovalThresholdMinor == nil {
			return nil
		}
	}
	return ErrAuthorizationConfigNotReady
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func hasPermission(permissions []string, expected string) bool {
	for _, permission := range permissions {
		if permission == expected {
			return true
		}
	}
	return false
}

func stringPointer(value string) *string {
	return &value
}

func (s *Service) submitApprovedPayment(ctx context.Context, payment Payment) (Payment, error) {
	submission, err := s.initiator.Submit(ctx, payment)
	if err != nil {
		return Payment{}, fmt.Errorf("submitting payment to provider: %w", err)
	}

	var status Status
	switch submission.Status {
	case "ACSP":
		status = StatusSubmitted
	case "RJCT":
		status = StatusFailed
	case "ACSC":
		status = StatusExecuted
	default:
		return Payment{}, fmt.Errorf("unsupported provider payment status %q", submission.Status)
	}

	tx, err := s.store.Begin(ctx)
	if err != nil {
		return Payment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated, err := tx.RecordSubmission(ctx, payment.ID, status, *submission)
	if err != nil {
		return Payment{}, err
	}
	if !updated {
		return Payment{}, fmt.Errorf("payment %s was not approved for provider submission", payment.ID)
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, err
	}

	payment.Status = string(status)
	payment.ProviderPaymentID = submission.DomesticPaymentID
	payment.ProviderConsentID = submission.ConsentID
	payment.ProviderStatus = submission.Status
	payment.ProviderStatusReason = submission.StatusReason
	return payment, nil
}

func (s *Service) AuthorizeViewTransactions(ctx context.Context, actorID string, accountID string) error {
	if strings.TrimSpace(actorID) == "" || strings.TrimSpace(accountID) == "" {
		return ErrInvalidInput
	}

	tx, err := s.store.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ownerID, err := tx.AccountOwner(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}

	// The account owner can read their own account without a delegation.
	if actorID == ownerID {
		return tx.Commit(ctx)
	}

	link, err := tx.ActiveDelegation(ctx, ownerID, actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}

	outcome, err := s.engine.EvaluateViewTransactions(authz.ViewTransactionsAuthorization{
		DelegateID:     actorID,
		OwnerID:        link.PrimaryUserID,
		AccountOwnerID: ownerID,
		AccountID:      accountID,
		LinkID:         link.ID,
		LinkStatus:     link.Status,
		Permissions:    link.Permissions,
		ValidFrom:      link.ValidFrom.Unix(),
		ValidUntil:     validUntilUnix(link.ValidUntil),
		Now:            s.now().UTC().Unix(),
	})
	if err != nil {
		return fmt.Errorf("evaluating transaction-view authorization: %w", err)
	}
	if outcome != authz.OutcomeAllow {
		return ErrForbidden
	}

	return tx.Commit(ctx)
}
