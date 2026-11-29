package authz

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/types"
)

var ErrInvalidPaymentInput = errors.New("invalid payment authorization input")

type DecisionOutcome string

const (
	OutcomeAllow                  DecisionOutcome = "ALLOW"
	OutcomeRequirePrimaryApproval DecisionOutcome = "REQUIRE_PRIMARY_APPROVAL"
	OutcomeBlock                  DecisionOutcome = "BLOCK"
)

const (
	// Status
	LinkStatusActive  = "active"
	LinkStatusRevoked = "revoked"
	LinkStatusExpired = "expired"

	// Permissions
	PermissionViewTransactions = types.String("view_transactions")
	PermissionInitiatePayment  = types.String("initiate_payment")
	PermissionApprovePayment   = types.String("approve_payment")
)

type PaymentAuthorization struct {
	DelegateID       string
	OwnerID          string
	AccountOwnerID   string
	AccountID        string
	LinkID           string
	LinkStatus       string
	Role             Role
	ValidFrom        int64
	ValidUntil       int64
	Now              int64
	Amount           int64
	RecipientTrusted bool
}

type Engine struct {
	policies *cedar.PolicySet
}

func NewEngine(policyPath string) (*Engine, error) {
	document, err := os.ReadFile(policyPath)
	if err != nil {
		return nil, fmt.Errorf("reading Cedar policies: %w", err)
	}

	policyList, err := cedar.NewPolicyListFromBytes(policyPath, document)
	if err != nil {
		return nil, fmt.Errorf("parsing Cedar policies: %w", err)
	}
	if len(policyList) == 0 {
		return nil, errors.New("Cedar policy file contains no policies")
	}

	policies := cedar.NewPolicySet()
	for i, policy := range policyList {
		id, ok := policy.Annotations()["id"]
		if !ok {
			return nil, fmt.Errorf("Cedar policy %d is missing its @id annotation", i)
		}
		if strings.TrimSpace(string(id)) == "" {
			return nil, fmt.Errorf("Cedar policy %d has an invalid @id annotation", i)
		}
		policyID := cedar.PolicyID(id)
		if !policies.Add(policyID, policy) {
			return nil, fmt.Errorf("duplicate Cedar policy ID %q", policyID)
		}
	}

	return &Engine{policies: policies}, nil
}

func (e *Engine) EvaluatePayment(input PaymentAuthorization) (DecisionOutcome, error) {
	if e == nil || e.policies == nil {
		return OutcomeBlock, errors.New("Cedar authorization engine is not initialized")
	}
	if err := validatePaymentAuthorization(input); err != nil {
		return OutcomeBlock, err
	}

	delegate := types.NewEntityUID("User", types.String(input.DelegateID))
	owner := types.NewEntityUID("User", types.String(input.OwnerID))
	accountOwner := types.NewEntityUID("User", types.String(input.AccountOwnerID))
	account := types.NewEntityUID("Account", types.String(input.AccountID))
	link := types.NewEntityUID("DelegationLink", types.String(input.LinkID))

	permissions, ok := roleToPermissions(input.Role)
	if !ok {
		return OutcomeBlock, fmt.Errorf(
			"%w: unsupported delegation role %q",
			ErrInvalidPaymentInput,
			input.Role,
		)
	}

	entities := types.EntityMap{
		delegate: {UID: delegate},
		owner:    {UID: owner},
		account: {
			UID: account,
			Attributes: types.NewRecord(types.RecordMap{
				"owner": accountOwner,
			}),
		},
		link: {
			UID: link,
			Attributes: types.NewRecord(types.RecordMap{
				"owner":       owner,
				"delegate":    delegate,
				"status":      types.String(input.LinkStatus),
				"permissions": types.NewSet(permissions...),
				"validFrom":   types.Long(input.ValidFrom),
				"validUntil":  types.Long(input.ValidUntil),
			}),
		},
	}

	request := types.Request{
		Principal: delegate,
		Action:    types.NewEntityUID("Action", "initiate_payment"),
		Resource:  account,
		Context: types.NewRecord(types.RecordMap{
			"now":              types.Long(input.Now),
			"amount":           types.Long(input.Amount),
			"recipientTrusted": types.Boolean(input.RecipientTrusted),
			"link":             link,
		}),
	}

	decision, diagnostic := cedar.Authorize(e.policies, entities, request)
	if len(diagnostic.Errors) > 0 {
		messages := make([]string, len(diagnostic.Errors))
		for i, evalErr := range diagnostic.Errors {
			messages[i] = evalErr.String()
		}
		return OutcomeBlock, fmt.Errorf("evaluating Cedar policies: %s", strings.Join(messages, "; "))
	}
	if decision == cedar.Allow {
		return OutcomeAllow, nil
	}

	return OutcomeBlock, nil
}

func validatePaymentAuthorization(input PaymentAuthorization) error {
	if strings.TrimSpace(input.DelegateID) == "" ||
		strings.TrimSpace(input.OwnerID) == "" ||
		strings.TrimSpace(input.AccountOwnerID) == "" ||
		strings.TrimSpace(input.AccountID) == "" ||
		strings.TrimSpace(input.LinkID) == "" {
		return fmt.Errorf("%w: entity IDs must not be empty", ErrInvalidPaymentInput)
	}
	switch input.LinkStatus {
	case LinkStatusActive, LinkStatusRevoked, LinkStatusExpired:
	default:
		return fmt.Errorf("%w: unsupported delegation status %q", ErrInvalidPaymentInput, input.LinkStatus)
	}
	switch input.Role {
	case RoleReadOnly, RoleApproval, RoleInitiation:
	default:
		return fmt.Errorf("%w: unsupported delegation role %q", ErrInvalidPaymentInput, input.Role)
	}
	if input.ValidUntil < input.ValidFrom {
		return fmt.Errorf("%w: validity end precedes validity start", ErrInvalidPaymentInput)
	}
	if input.Amount < 0 {
		return fmt.Errorf("%w: amounts and spending limits must not be negative", ErrInvalidPaymentInput)
	}
	return nil
}
