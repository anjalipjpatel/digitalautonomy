package delegation

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"digitalautonomy/internal/authz"
	"digitalautonomy/internal/payment"
	"digitalautonomy/internal/user"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidInput       = errors.New("invalid delegation link input")
	ErrInvalidPermissions = errors.New("user does not have permission to approve payments")
	ErrUnauthorized       = errors.New("user is not allowed to create delegation links")
	ErrDelegateNotFound   = errors.New("delegate user not found")
	ErrLinkNotPending     = errors.New("delegation link is not pending or has expired")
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

	params.Permissions = permissions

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

	return s.links.Create(ctx, params)
}

func validateAuthorizationSettings(params *CreateParams) error {
	if params.PrimaryPaymentApprovalMode == "" {
		// Default to safe case - all payments must be approved
		params.PrimaryPaymentApprovalMode = authz.PrimaryPaymentApprovalModeAll
	}

	hasApprovePaymentPermission := slices.Contains(params.Permissions, authz.PermissionApprovePayment)
	switch params.PrimaryPaymentApprovalMode {
	case authz.PrimaryPaymentApprovalModeNone:
		if params.PrimaryPaymentApprovalThresholdMinor != nil {
			return fmt.Errorf("%w: threshold should not be defined", ErrInvalidInput)
		}
	case authz.PrimaryPaymentApprovalModeAboveThreshold:
		// Require approve_payment permission and a non-negative threshold
		if !(hasApprovePaymentPermission) {
			return ErrInvalidPermissions
		}
		if params.PrimaryPaymentApprovalThresholdMinor == nil || *params.PrimaryPaymentApprovalThresholdMinor < 0 {
			return fmt.Errorf("threshold should be non-negative: %w", ErrInvalidInput)
		}
		// Default to GBP at this stage of project.
		params.PrimaryPaymentApprovalCurrencyCode = stringPointer(payment.CurrencyGBP)
	case authz.PrimaryPaymentApprovalModeAll:
		// Require approve_payment, reject threshold definition
		if !(hasApprovePaymentPermission) {
			return ErrInvalidPermissions
		}
		if params.PrimaryPaymentApprovalThresholdMinor != nil {
			return fmt.Errorf("%w: threshold should not be defined", ErrInvalidInput)
		}
	default:
		return ErrInvalidInput
	}

	hasInitiatePaymentPermission := slices.Contains(params.Permissions, authz.PermissionInitiatePayment)
	hasLimits := params.MaxTxThresholdMinor != nil || params.DailyCapMinor != nil
	if hasInitiatePaymentPermission && !hasLimits {
		// A payment must have limits defined
		return fmt.Errorf("%w: transaction threshold and daily cap are required", ErrInvalidInput)
	}

	// If no limits are defined, we can finish validation.
	if !hasLimits {
		params.LimitsCurrencyCode = nil
		return nil
	}

	if params.MaxTxThresholdMinor == nil || params.DailyCapMinor == nil || *params.MaxTxThresholdMinor < 0 || *params.DailyCapMinor < 0 {
		return ErrInvalidInput
	}

	params.LimitsCurrencyCode = stringPointer(payment.CurrencyGBP)
	return nil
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
