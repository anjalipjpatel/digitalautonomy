package delegation

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"digitalautonomy/internal/authz"
	"digitalautonomy/internal/payment"
	"digitalautonomy/internal/user"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidInput     = errors.New("invalid delegation link input")
	ErrUnauthorized     = errors.New("user is not allowed to create delegation links")
	ErrDelegateNotFound = errors.New("delegate user not found")
	ErrLinkNotPending   = errors.New("delegation link is not pending or has expired")
)

type linkRepository interface {
	Create(ctx context.Context, params CreateParams) (*Link, error)
	GetForUser(ctx context.Context, userID string) ([]Link, error)
	GetPendingForDelegate(ctx context.Context, delegateUserID string) ([]Link, error)
	Accept(ctx context.Context, delegateUserID, linkID string) (*Link, error)
}

type userLookup interface {
	GetByID(ctx context.Context, id string) (*user.User, error)
	GetByEmail(ctx context.Context, email string) (*user.User, error)
}

type Service struct {
	links linkRepository
	users userLookup
}

func NewService(links linkRepository, users userLookup) *Service {
	return &Service{links: links, users: users}
}

func (s *Service) Create(ctx context.Context, primaryUserID string, params CreateParams) (*Link, error) {
	email := strings.ToLower(strings.TrimSpace(params.DelegateEmail))
	parsedEmail, err := mail.ParseAddress(email)
	if email == "" || err != nil || parsedEmail.Address != email || len(params.Permissions) == 0 {
		return nil, ErrInvalidInput
	}
	params.DelegateEmail = email

	if params.ValidUntil != nil && !params.ValidUntil.After(time.Now()) {
		return nil, ErrInvalidInput
	}

	permissions := make([]string, 0, len(params.Permissions))
	seen := make(map[string]struct{}, len(params.Permissions))
	for _, permission := range params.Permissions {
		permission = strings.TrimSpace(permission)
		if !authz.IsKnownPermission(permission) {
			return nil, ErrInvalidInput
		}
		if _, exists := seen[permission]; exists {
			return nil, ErrInvalidInput
		}
		seen[permission] = struct{}{}
		permissions = append(permissions, permission)
	}

	if err := validateAuthorizationSettings(&params); err != nil {
		return nil, err
	}

	primary, err := s.users.GetByID(ctx, primaryUserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("looking up primary user: %w", err)
	}
	if primary.Role != user.RoleVulnerableOwner {
		return nil, ErrUnauthorized
	}

	delegate, err := s.users.GetByEmail(ctx, params.DelegateEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrDelegateNotFound
		}
		return nil, fmt.Errorf("looking up delegate by email: %w", err)
	}
	if delegate.ID == primaryUserID {
		return nil, ErrInvalidInput
	}
	if delegate.Role != user.RoleDelegate {
		return nil, ErrDelegateNotFound
	}

	params.PrimaryUserID = primaryUserID
	params.DelegateUserID = delegate.ID
	params.Permissions = permissions
	return s.links.Create(ctx, params)
}

func validateAuthorizationSettings(params *CreateParams) error {
	if params.PrimaryPaymentApprovalMode == "" {
		params.PrimaryPaymentApprovalMode = authz.PrimaryPaymentApprovalModeAll
	}
	switch params.PrimaryPaymentApprovalMode {
	case authz.PrimaryPaymentApprovalModeAll:
		if params.PrimaryPaymentApprovalThresholdMinor != nil ||
			params.PrimaryPaymentApprovalCurrencyCode != nil {
			return ErrInvalidInput
		}
	case authz.PrimaryPaymentApprovalModeAboveThreshold:
		if params.PrimaryPaymentApprovalThresholdMinor == nil ||
			*params.PrimaryPaymentApprovalThresholdMinor < 0 ||
			(params.PrimaryPaymentApprovalCurrencyCode != nil &&
				!isCurrencyCode(params.PrimaryPaymentApprovalCurrencyCode)) {
			return ErrInvalidInput
		}
		params.PrimaryPaymentApprovalCurrencyCode = stringPointer(payment.CurrencyGBP)
	default:
		return ErrInvalidInput
	}

	if params.MaxTxThresholdMinor == nil &&
		params.DailyCapMinor == nil &&
		params.LimitsCurrencyCode == nil {
		return nil
	}
	if params.MaxTxThresholdMinor == nil ||
		params.DailyCapMinor == nil ||
		*params.MaxTxThresholdMinor < 0 ||
		*params.DailyCapMinor < 0 ||
		(params.LimitsCurrencyCode != nil && !isCurrencyCode(params.LimitsCurrencyCode)) {
		return ErrInvalidInput
	}
	params.LimitsCurrencyCode = stringPointer(payment.CurrencyGBP)
	return nil
}

func isCurrencyCode(value *string) bool {
	return value != nil && *value == "GBP"
}

func stringPointer(value string) *string {
	return &value
}

func (s *Service) GetPendingForDelegate(ctx context.Context, delegateUserID string) ([]Link, error) {
	delegate, err := s.users.GetByID(ctx, delegateUserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("looking up delegate user: %w", err)
	}
	if delegate.Role != user.RoleDelegate {
		return nil, ErrUnauthorized
	}

	return s.links.GetPendingForDelegate(ctx, delegateUserID)
}

func (s *Service) GetForUser(ctx context.Context, userID string) ([]Link, error) {
	requestor, err := s.users.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("looking up delegation link requestor: %w", err)
	}
	if requestor.Role != user.RoleVulnerableOwner && requestor.Role != user.RoleDelegate {
		return nil, ErrUnauthorized
	}

	return s.links.GetForUser(ctx, userID)
}

func (s *Service) Accept(ctx context.Context, delegateUserID, linkID string) (*Link, error) {
	if strings.TrimSpace(linkID) == "" {
		return nil, ErrInvalidInput
	}

	delegate, err := s.users.GetByID(ctx, delegateUserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("looking up delegate user: %w", err)
	}
	if delegate.Role != user.RoleDelegate {
		return nil, ErrUnauthorized
	}

	link, err := s.links.Accept(ctx, delegateUserID, linkID)
	if errors.Is(err, ErrLinkNotFound) {
		return nil, ErrLinkNotPending
	}
	if err != nil {
		return nil, err
	}
	return link, nil
}
