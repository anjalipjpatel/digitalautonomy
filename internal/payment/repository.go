package payment

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

//go:embed queries/get_account_owner.sql
var queryGetAccountOwner string

//go:embed queries/get_active_delegations_for_owner.sql
var queryGetActiveDelegationsForOwner string

//go:embed queries/get_active_delegation.sql
var queryGetActiveDelegation string

//go:embed queries/get_delegation_for_payment_review.sql
var queryGetDelegationForPaymentReview string

//go:embed queries/get_daily_spend.sql
var queryGetDailySpend string

//go:embed queries/create_payment.sql
var queryCreatePayment string

//go:embed queries/get_payment_for_update.sql
var queryGetPaymentForUpdate string

//go:embed queries/update_payment_status.sql
var queryUpdatePaymentStatus string

//go:embed queries/record_payment_submission.sql
var queryRecordPaymentSubmission string

type Store interface {
	Begin(context.Context) (Transaction, error)
}

type Transaction interface {
	AccountOwner(context.Context, string) (string, error)
	ActiveDelegationsForOwner(context.Context, string, time.Time) ([]Delegation, error)
	ActiveDelegation(context.Context, string, string) (Delegation, error)
	DelegationForPaymentReview(context.Context, string, string) (Delegation, error)
	DailySpend(context.Context, string, string, time.Time, time.Time) (int64, error)
	CreatePayment(context.Context, Payment) (Payment, error)
	PaymentForUpdate(context.Context, string) (Payment, error)
	SetPaymentStatus(context.Context, string, string) (bool, error)
	RecordSubmission(context.Context, string, Status, SubmissionResult) (bool, error)
	Commit(context.Context) error
	Rollback(context.Context) error
}

type pool interface {
	Begin(context.Context) (pgx.Tx, error)
}

type Repository struct {
	pool pool
}

func NewRepository(pool pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Begin(ctx context.Context) (Transaction, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning payment transaction: %w", err)
	}
	return &dbTransaction{tx: tx}, nil
}

type dbTransaction struct {
	tx pgx.Tx
}

func (tx *dbTransaction) AccountOwner(ctx context.Context, accountID string) (string, error) {
	var ownerID string
	err := tx.tx.QueryRow(ctx, queryGetAccountOwner, pgx.NamedArgs{
		"account_id": accountID,
	}).Scan(&ownerID)
	if err != nil {
		return "", fmt.Errorf("loading account owner: %w", err)
	}
	return ownerID, nil
}

func (tx *dbTransaction) ActiveDelegationsForOwner(
	ctx context.Context,
	ownerID string,
	now time.Time,
) ([]Delegation, error) {
	rows, err := tx.tx.Query(ctx, queryGetActiveDelegationsForOwner, pgx.NamedArgs{
		"owner_id": ownerID,
		"now":      now,
	})
	if err != nil {
		return nil, fmt.Errorf("loading active delegations for owner: %w", err)
	}
	defer rows.Close()

	links := make([]Delegation, 0)
	for rows.Next() {
		link, err := scanDelegation(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning active delegation: %w", err)
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating active delegations: %w", err)
	}
	return links, nil
}

func (tx *dbTransaction) ActiveDelegation(
	ctx context.Context,
	ownerID string,
	delegateID string,
) (Delegation, error) {
	link, err := scanDelegation(tx.tx.QueryRow(ctx, queryGetActiveDelegation, pgx.NamedArgs{
		"owner_id":    ownerID,
		"delegate_id": delegateID,
	}))
	if err != nil {
		return Delegation{}, fmt.Errorf("loading active delegation: %w", err)
	}
	return link, nil
}

func (tx *dbTransaction) DelegationForPaymentReview(
	ctx context.Context,
	ownerID string,
	delegateID string,
) (Delegation, error) {
	link, err := scanDelegation(tx.tx.QueryRow(ctx, queryGetDelegationForPaymentReview, pgx.NamedArgs{
		"owner_id":    ownerID,
		"delegate_id": delegateID,
	}))
	if err != nil {
		return Delegation{}, fmt.Errorf("loading delegation for payment review: %w", err)
	}
	return link, nil
}

func (tx *dbTransaction) DailySpend(
	ctx context.Context,
	ownerID string,
	delegateID string,
	dayStart time.Time,
	dayEnd time.Time,
) (int64, error) {
	var spent int64
	err := tx.tx.QueryRow(ctx, queryGetDailySpend, pgx.NamedArgs{
		"owner_id":    ownerID,
		"delegate_id": delegateID,
		"day_start":   dayStart,
		"day_end":     dayEnd,
	}).Scan(&spent)
	if err != nil {
		return 0, fmt.Errorf("loading delegate daily spend: %w", err)
	}
	return spent, nil
}

func (tx *dbTransaction) CreatePayment(ctx context.Context, payment Payment) (Payment, error) {
	created, err := scanPayment(tx.tx.QueryRow(ctx, queryCreatePayment, pgx.NamedArgs{
		"owner_id":             payment.OwnerID,
		"delegate_id":          payment.DelegateID,
		"account_id":           payment.AccountID,
		"amount_pence":         payment.AmountPence,
		"initiated_by_user_id": payment.InitiatedByUserID,
		"recipient_name":       payment.RecipientName,
		"recipient_account":    payment.RecipientAccount,
		"reference":            payment.Reference,
		"status":               payment.Status,
	}))
	if err != nil {
		return Payment{}, fmt.Errorf("creating payment: %w", err)
	}
	return created, nil
}

func (tx *dbTransaction) PaymentForUpdate(ctx context.Context, paymentID string) (Payment, error) {
	payment, err := scanPayment(tx.tx.QueryRow(ctx, queryGetPaymentForUpdate, pgx.NamedArgs{
		"payment_id": paymentID,
	}))
	if err != nil {
		return Payment{}, fmt.Errorf("loading payment for update: %w", err)
	}
	return payment, nil
}

func (tx *dbTransaction) SetPaymentStatus(ctx context.Context, paymentID, status string) (bool, error) {
	result, err := tx.tx.Exec(ctx, queryUpdatePaymentStatus, pgx.NamedArgs{
		"payment_id": paymentID,
		"status":     status,
	})
	if err != nil {
		return false, fmt.Errorf("updating payment status: %w", err)
	}
	return result.RowsAffected() == 1, nil
}

func (tx *dbTransaction) RecordSubmission(ctx context.Context, paymentID string, status Status, submission SubmissionResult) (bool, error) {
	result, err := tx.tx.Exec(ctx, queryRecordPaymentSubmission, pgx.NamedArgs{
		"payment_id":             paymentID,
		"status":                 string(status),
		"provider_payment_id":    submission.DomesticPaymentID,
		"provider_consent_id":    submission.ConsentID,
		"provider_status":        submission.Status,
		"provider_status_reason": submission.StatusReason,
	})
	if err != nil {
		return false, fmt.Errorf("recording payment submission: %w", err)
	}
	return result.RowsAffected() == 1, nil
}

func (tx *dbTransaction) Commit(ctx context.Context) error {
	if err := tx.tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing payment transaction: %w", err)
	}
	return nil
}

func (tx *dbTransaction) Rollback(ctx context.Context) error {
	if err := tx.tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		return fmt.Errorf("rolling back payment transaction: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanDelegation(row rowScanner) (Delegation, error) {
	var link Delegation
	var validUntil pgtype.Timestamptz
	var maxTxThreshold pgtype.Int8
	var dailyCap pgtype.Int8
	var limitsCurrencyCode pgtype.Text
	var approvalThreshold pgtype.Int8
	var approvalCurrencyCode pgtype.Text

	err := row.Scan(
		&link.ID,
		&link.PrimaryUserID,
		&link.DelegateUserID,
		&link.Status,
		&link.Permissions,
		&link.ValidFrom,
		&validUntil,
		&maxTxThreshold,
		&dailyCap,
		&limitsCurrencyCode,
		&link.PrimaryPaymentApprovalMode,
		&approvalThreshold,
		&approvalCurrencyCode,
	)
	if err != nil {
		return Delegation{}, err
	}

	if validUntil.Valid {
		link.ValidUntil = &validUntil.Time
	}
	if maxTxThreshold.Valid {
		link.MaxTxThresholdMinor = &maxTxThreshold.Int64
	}
	if dailyCap.Valid {
		link.DailyCapMinor = &dailyCap.Int64
	}
	if limitsCurrencyCode.Valid {
		link.LimitsCurrencyCode = &limitsCurrencyCode.String
	}
	if approvalThreshold.Valid {
		link.PrimaryPaymentApprovalThresholdMinor = &approvalThreshold.Int64
	}
	if approvalCurrencyCode.Valid {
		link.PrimaryPaymentApprovalCurrencyCode = &approvalCurrencyCode.String
	}
	return link, nil
}

func scanPayment(row rowScanner) (Payment, error) {
	var payment Payment
	var delegateID pgtype.Text
	var accountID pgtype.Text
	var providerPaymentID pgtype.Text
	var providerConsentID pgtype.Text
	var providerStatus pgtype.Text
	var providerStatusReason pgtype.Text
	err := row.Scan(
		&payment.ID,
		&payment.OwnerID,
		&delegateID,
		&accountID,
		&payment.AmountPence,
		&payment.CurrencyCode,
		&payment.InitiatedByUserID,
		&payment.RecipientName,
		&payment.RecipientAccount,
		&payment.Reference,
		&payment.Status,
		&providerPaymentID,
		&providerConsentID,
		&providerStatus,
		&providerStatusReason,
		&payment.CreatedAt,
	)
	if err != nil {
		return Payment{}, err
	}
	if delegateID.Valid {
		payment.DelegateID = &delegateID.String
	}
	if accountID.Valid {
		payment.AccountID = accountID.String
	}
	if providerPaymentID.Valid {
		payment.ProviderPaymentID = providerPaymentID.String
	}
	if providerConsentID.Valid {
		payment.ProviderConsentID = providerConsentID.String
	}
	if providerStatus.Valid {
		payment.ProviderStatus = providerStatus.String
	}
	if providerStatusReason.Valid {
		payment.ProviderStatusReason = providerStatusReason.String
	}
	return payment, nil
}
