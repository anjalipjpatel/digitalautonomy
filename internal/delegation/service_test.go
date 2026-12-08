package delegation

import (
	"context"
	"errors"
	"testing"
	"time"

	"digitalautonomy/internal/authz"
	"digitalautonomy/internal/user"

	"github.com/jackc/pgx/v5"
)

type serviceTestUsers struct {
	users map[string]*user.User
	err   error
}

func (s serviceTestUsers) GetByID(_ context.Context, id string) (*user.User, error) {
	if s.err != nil {
		return nil, s.err
	}
	found, ok := s.users[id]
	if !ok {
		return nil, pgx.ErrNoRows
	}
	return found, nil
}

func (s serviceTestUsers) GetByEmail(_ context.Context, email string) (*user.User, error) {
	if s.err != nil {
		return nil, s.err
	}
	for _, found := range s.users {
		if found.Email == email {
			return found, nil
		}
	}
	return nil, pgx.ErrNoRows
}

type serviceTestLinks struct {
	params             CreateParams
	link               *Link
	err                error
	calls              int
	pending            []Link
	userLinks          []Link
	listedUserID       string
	acceptedDelegateID string
	acceptedLinkID     string
}

func (s *serviceTestLinks) Create(_ context.Context, params CreateParams) (*Link, error) {
	s.calls++
	s.params = params
	return s.link, s.err
}

func (s *serviceTestLinks) GetPendingForDelegate(_ context.Context, delegateUserID string) ([]Link, error) {
	s.acceptedDelegateID = delegateUserID
	return s.pending, s.err
}

func (s *serviceTestLinks) GetForUser(_ context.Context, userID string) ([]Link, error) {
	s.listedUserID = userID
	return s.userLinks, s.err
}

func (s *serviceTestLinks) Accept(_ context.Context, delegateUserID, linkID string) (*Link, error) {
	s.acceptedDelegateID = delegateUserID
	s.acceptedLinkID = linkID
	return s.link, s.err
}

func TestServiceCreate(t *testing.T) {
	owner := &user.User{ID: "owner-id", Email: "owner@example.com", Role: user.RoleVulnerableOwner}
	delegate := &user.User{ID: "delegate-id", Email: "delegate@example.com", Role: user.RoleDelegate}
	otherOwner := &user.User{ID: "other-owner-id", Email: "other-owner@example.com", Role: user.RoleVulnerableOwner}
	until := time.Now().Add(time.Hour)
	expected := &Link{ID: "link-id", Status: "pending"}

	tests := []struct {
		name      string
		primaryID string
		params    CreateParams
		users     map[string]*user.User
		userErr   error
		repoErr   error
		wantErr   error
		wantCalls int
		wantPerms []string
		wantMode  authz.ApprovalMode
	}{
		{
			name:      "creates pending link with normalized permissions",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:       " DELEGATE@example.com ",
				Permissions:         []string{" view_transactions ", "initiate_payment", " approve_payment "},
				ValidUntil:          &until,
				MaxTxThresholdMinor: int64Ptr(5000),
				DailyCapMinor:       int64Ptr(20000),
			},
			users:     map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantCalls: 1,
			wantPerms: []string{"view_transactions", "initiate_payment", "approve_payment"},
			wantMode:  authz.PrimaryPaymentApprovalModeAll,
		},
		{
			name:      "creates link with threshold approval settings",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:                        delegate.Email,
				Permissions:                          []string{"approve_payment"},
				PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAboveThreshold,
				PrimaryPaymentApprovalThresholdMinor: int64Ptr(2500),
			},
			users:     map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantCalls: 1,
			wantPerms: []string{"approve_payment"},
			wantMode:  authz.PrimaryPaymentApprovalModeAboveThreshold,
		},
		{
			name:      "rejects empty permissions",
			primaryID: owner.ID,
			params:    CreateParams{DelegateEmail: delegate.Email},
			users:     map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantErr:   ErrInvalidInput,
		},
		{
			name:      "rejects duplicate permissions",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail: delegate.Email,
				Permissions:   []string{"view_transactions", " view_transactions "},
			},
			users:   map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantErr: ErrInvalidInput,
		},
		{
			name:      "rejects unsupported permission",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail: delegate.Email,
				Permissions:   []string{"view_balance"},
			},
			users:   map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantErr: ErrInvalidInput,
		},
		{
			name:      "rejects expired valid until",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail: delegate.Email,
				Permissions:   []string{"view_transactions"},
				ValidUntil:    timePtr(time.Now().Add(-time.Minute)),
			},
			users:   map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantErr: ErrInvalidInput,
		},
		{
			name:      "rejects self delegation",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:              owner.Email,
				Permissions:                []string{"view_transactions"},
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
			},
			users:   map[string]*user.User{owner.ID: owner},
			wantErr: ErrInvalidInput,
		},
		{
			name:      "only vulnerable owners can create links",
			primaryID: delegate.ID,
			params: CreateParams{
				DelegateEmail:              owner.Email,
				Permissions:                []string{"view_transactions"},
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
			},
			users:   map[string]*user.User{owner.ID: owner, delegate.ID: delegate},
			wantErr: ErrUnauthorized,
		},
		{
			name:      "target must be a delegate",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:              otherOwner.Email,
				Permissions:                []string{"view_transactions"},
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
			},
			users:   map[string]*user.User{owner.ID: owner, otherOwner.ID: otherOwner},
			wantErr: ErrDelegateNotFound,
		},
		{
			name:      "unknown delegate",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:              delegate.Email,
				Permissions:                []string{"view_transactions"},
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
			},
			users:   map[string]*user.User{owner.ID: owner},
			wantErr: ErrDelegateNotFound,
		},
		{
			name:      "user lookup failure",
			primaryID: owner.ID,
			params: CreateParams{
				DelegateEmail:              delegate.Email,
				Permissions:                []string{"view_transactions"},
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
			},
			userErr: errors.New("database unavailable"),
			wantErr: errors.New("database unavailable"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			links := &serviceTestLinks{link: expected, err: tt.repoErr}
			service := NewService(links, serviceTestUsers{users: tt.users, err: tt.userErr})

			got, err := service.Create(context.Background(), tt.primaryID, tt.params)
			if tt.wantErr != nil {
				if err == nil {
					t.Fatal("Create() error = nil, want an error")
				}
				if errors.Is(tt.wantErr, ErrInvalidInput) ||
					errors.Is(tt.wantErr, ErrUnauthorized) ||
					errors.Is(tt.wantErr, ErrDelegateNotFound) {
					if !errors.Is(err, tt.wantErr) {
						t.Fatalf("Create() error = %v, want %v", err, tt.wantErr)
					}
				}
			} else if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			if links.calls != tt.wantCalls {
				t.Errorf("repository Create() called %d times, want %d", links.calls, tt.wantCalls)
			}
			if tt.wantCalls > 0 {
				if got != expected {
					t.Errorf("Create() = %#v, want %#v", got, expected)
				}
				if links.params.PrimaryUserID != tt.primaryID {
					t.Errorf("primary user ID = %q, want %q", links.params.PrimaryUserID, tt.primaryID)
				}
				if links.params.DelegateUserID != delegate.ID {
					t.Errorf("delegate user ID = %q, want %q", links.params.DelegateUserID, delegate.ID)
				}
				if len(links.params.Permissions) != len(tt.wantPerms) {
					t.Fatalf("permissions = %#v, want %#v", links.params.Permissions, tt.wantPerms)
				}
				for i := range tt.wantPerms {
					if links.params.Permissions[i] != tt.wantPerms[i] {
						t.Errorf("permissions = %#v, want %#v", links.params.Permissions, tt.wantPerms)
						break
					}
				}
				if links.params.PrimaryPaymentApprovalMode != tt.wantMode {
					t.Errorf("approval mode = %q, want %q",
						links.params.PrimaryPaymentApprovalMode, tt.wantMode)
				}
				if tt.name == "creates link with threshold approval settings" {
					if links.params.PrimaryPaymentApprovalThresholdMinor == nil ||
						*links.params.PrimaryPaymentApprovalThresholdMinor != 2500 {
						t.Errorf("approval threshold = %v, want 2500",
							links.params.PrimaryPaymentApprovalThresholdMinor)
					}
					if links.params.PrimaryPaymentApprovalCurrencyCode == nil ||
						*links.params.PrimaryPaymentApprovalCurrencyCode != "GBP" {
						t.Errorf("approval currency = %v, want GBP",
							links.params.PrimaryPaymentApprovalCurrencyCode)
					}
				}
			}
		})
	}
}

func TestValidateAuthorizationSettings(t *testing.T) {
	tests := []struct {
		name                 string
		input                CreateParams
		want                 error
		wantApprovalCurrency string
		wantLimitsCurrency   string
	}{
		{
			name: "defaults primary approval mode to all",
			input: CreateParams{
				Permissions: []string{authz.PermissionApprovePayment},
			},
		},
		{
			name: "threshold mode requires threshold",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeAboveThreshold,
				Permissions:                []string{authz.PermissionApprovePayment},
			},
			want: ErrInvalidInput,
		},
		{
			name: "threshold mode assumes GBP",
			input: CreateParams{
				PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAboveThreshold,
				PrimaryPaymentApprovalThresholdMinor: int64Ptr(100),
				Permissions:                          []string{authz.PermissionApprovePayment},
			},
			wantApprovalCurrency: "GBP",
		},
		{
			name: "delegate limits assume GBP",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
				Permissions:                []string{authz.PermissionInitiatePayment},
				MaxTxThresholdMinor:        int64Ptr(100),
				DailyCapMinor:              int64Ptr(500),
			},
			wantLimitsCurrency: "GBP",
		},
		{
			name: "none mode does not require approval permission",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
				Permissions:                []string{authz.PermissionViewTransactions},
			},
		},
		{
			name: "all mode requires approval permission",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeAll,
				Permissions:                []string{authz.PermissionViewTransactions},
			},
			want: ErrInvalidPermissions,
		},
		{
			name: "above-threshold mode requires approval permission",
			input: CreateParams{
				PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAboveThreshold,
				PrimaryPaymentApprovalThresholdMinor: int64Ptr(100),
				Permissions:                          []string{authz.PermissionViewTransactions},
			},
			want: ErrInvalidPermissions,
		},
		{
			name: "initiate permission requires limits",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
				Permissions:                []string{authz.PermissionInitiatePayment},
			},
			want: ErrInvalidInput,
		},
		{
			name: "rejects negative primary approval threshold",
			input: CreateParams{
				PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAboveThreshold,
				PrimaryPaymentApprovalThresholdMinor: int64Ptr(-1),
				Permissions:                          []string{authz.PermissionApprovePayment},
			},
			want: ErrInvalidInput,
		},
		{
			name: "approval currency is always GBP",
			input: CreateParams{
				PrimaryPaymentApprovalMode:           authz.PrimaryPaymentApprovalModeAboveThreshold,
				PrimaryPaymentApprovalThresholdMinor: int64Ptr(100),
				Permissions:                          []string{authz.PermissionApprovePayment},
				PrimaryPaymentApprovalCurrencyCode:   stringPtr("usd"),
			},
			wantApprovalCurrency: "GBP",
		},
		{
			name: "rejects partial delegate limits",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
				Permissions:                []string{authz.PermissionInitiatePayment},
				MaxTxThresholdMinor:        int64Ptr(100),
			},
			want: ErrInvalidInput,
		},
		{
			name: "rejects negative delegate daily cap",
			input: CreateParams{
				PrimaryPaymentApprovalMode: authz.PrimaryPaymentApprovalModeNone,
				Permissions:                []string{authz.PermissionInitiatePayment},
				MaxTxThresholdMinor:        int64Ptr(100),
				DailyCapMinor:              int64Ptr(-1),
			},
			want: ErrInvalidInput,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAuthorizationSettings(&tt.input)
			if !errors.Is(err, tt.want) {
				t.Fatalf("validateAuthorizationSettings() error = %v, want %v", err, tt.want)
			}
			if tt.name == "defaults primary approval mode to all" &&
				tt.input.PrimaryPaymentApprovalMode != authz.PrimaryPaymentApprovalModeAll {
				t.Errorf("default approval mode = %q, want %q",
					tt.input.PrimaryPaymentApprovalMode, authz.PrimaryPaymentApprovalModeAll)
			}
			if tt.wantApprovalCurrency != "" &&
				(tt.input.PrimaryPaymentApprovalCurrencyCode == nil ||
					*tt.input.PrimaryPaymentApprovalCurrencyCode != tt.wantApprovalCurrency) {
				t.Errorf("approval currency = %v, want %s",
					tt.input.PrimaryPaymentApprovalCurrencyCode, tt.wantApprovalCurrency)
			}
			if tt.wantLimitsCurrency != "" &&
				(tt.input.LimitsCurrencyCode == nil || *tt.input.LimitsCurrencyCode != tt.wantLimitsCurrency) {
				t.Errorf("limits currency = %v, want %s",
					tt.input.LimitsCurrencyCode, tt.wantLimitsCurrency)
			}
		})
	}
}

func timePtr(value time.Time) *time.Time {
	return &value
}

func int64Ptr(value int64) *int64 {
	return &value
}

func stringPtr(value string) *string {
	return &value
}

func TestServiceGetPendingForDelegate(t *testing.T) {
	delegate := &user.User{ID: "delegate-id", Role: user.RoleDelegate}
	pending := []Link{{ID: "link-id", DelegateUserID: delegate.ID, Status: "pending"}}
	links := &serviceTestLinks{pending: pending}
	service := NewService(links, serviceTestUsers{users: map[string]*user.User{delegate.ID: delegate}})

	got, err := service.GetPendingForDelegate(context.Background(), delegate.ID)
	if err != nil {
		t.Fatalf("GetPendingForDelegate() error = %v", err)
	}
	if len(got) != 1 || got[0].ID != pending[0].ID {
		t.Fatalf("GetPendingForDelegate() = %#v, want %#v", got, pending)
	}
	if links.acceptedDelegateID != delegate.ID {
		t.Errorf("delegate ID = %q, want %q", links.acceptedDelegateID, delegate.ID)
	}
}

func TestServiceGetForUser(t *testing.T) {
	for _, role := range []user.Role{user.RoleVulnerableOwner, user.RoleDelegate} {
		t.Run(string(role), func(t *testing.T) {
			account := &user.User{ID: "user-id", Role: role}
			expected := []Link{{ID: "link-id"}}
			links := &serviceTestLinks{userLinks: expected}
			service := NewService(links, serviceTestUsers{users: map[string]*user.User{account.ID: account}})

			got, err := service.GetForUser(context.Background(), account.ID)
			if err != nil {
				t.Fatalf("GetForUser() error = %v", err)
			}
			if len(got) != 1 || got[0].ID != expected[0].ID {
				t.Fatalf("GetForUser() = %#v, want %#v", got, expected)
			}
			if links.listedUserID != account.ID {
				t.Errorf("repository user ID = %q, want %q", links.listedUserID, account.ID)
			}
		})
	}

	t.Run("forbids admin", func(t *testing.T) {
		admin := &user.User{ID: "admin-id", Role: user.RoleAdmin}
		links := &serviceTestLinks{}
		service := NewService(links, serviceTestUsers{users: map[string]*user.User{admin.ID: admin}})
		if _, err := service.GetForUser(context.Background(), admin.ID); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("GetForUser() error = %v, want %v", err, ErrUnauthorized)
		}
		if links.listedUserID != "" {
			t.Errorf("repository should not be called for admin")
		}
	})
}

func TestServiceAccept(t *testing.T) {
	delegate := &user.User{ID: "delegate-id", Role: user.RoleDelegate}
	expected := &Link{ID: "link-id", DelegateUserID: delegate.ID, Status: "active"}
	links := &serviceTestLinks{link: expected}
	service := NewService(links, serviceTestUsers{users: map[string]*user.User{delegate.ID: delegate}})

	got, err := service.Accept(context.Background(), delegate.ID, expected.ID)
	if err != nil {
		t.Fatalf("Accept() error = %v", err)
	}
	if got != expected {
		t.Errorf("Accept() = %#v, want %#v", got, expected)
	}
	if links.acceptedDelegateID != delegate.ID || links.acceptedLinkID != expected.ID {
		t.Errorf("repository accept args = (%q, %q), want (%q, %q)",
			links.acceptedDelegateID, links.acceptedLinkID, delegate.ID, expected.ID)
	}
}
