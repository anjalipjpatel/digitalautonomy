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
var ErrInvalidViewTransactionsInput = errors.New("invalid transaction-view authorization input")

type DecisionOutcome string

const (
	OutcomeAllow                  DecisionOutcome = "ALLOW"
	OutcomeRequirePrimaryApproval DecisionOutcome = "REQUIRE_PRIMARY_APPROVAL"
	OutcomeBlock                  DecisionOutcome = "BLOCK"

	policyDailyCapExceeded = "forbid_daily_cap_exceeded"
	policyEscalateApproval = "escalate_require_primary_approval"
)

const (
	// Status
	LinkStatusPending = "pending"
	LinkStatusActive  = "active"
	LinkStatusRevoked = "revoked"
	LinkStatusExpired = "expired"
)

type InitiatePaymentAuthorization struct {
	DelegateID       string
	OwnerID          string
	AccountOwnerID   string
	AccountID        string
	LinkID           string
	LinkStatus       string
	Permissions      []string
	ValidFrom        int64
	ValidUntil       int64
	Now              int64
	Amount           int64
	DailySpent       int64
	MaxTxThreshold   int64
	DailyCap         int64
	RecipientTrusted bool
}

type ViewTransactionsAuthorization struct {
	DelegateID     string
	OwnerID        string
	AccountOwnerID string
	AccountID      string
	LinkID         string
	LinkStatus     string
	Permissions    []string
	ValidFrom      int64
	ValidUntil     int64
	Now            int64
}

type PaymentApprovalAuthorization struct {
	DelegateID         string
	LinkOwnerID        string
	PaymentOwnerID     string
	PaymentDelegateID  string
	PaymentInitiatorID string
	LinkID             string
	PaymentID          string
	LinkStatus         string
	PaymentStatus      string
	Permissions        []string
	ValidFrom          int64
	ValidUntil         int64
	Now                int64
	PaymentAmount      int64
}

type PrimaryPaymentApprovalAuthorization struct {
	PrimaryUserID      string
	PaymentOwnerID     string
	PaymentDelegateID  string
	PaymentInitiatorID string
	PaymentID          string
	PaymentStatus      string
	PaymentAmount      int64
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

func (e *Engine) EvaluatePayment(input InitiatePaymentAuthorization) (DecisionOutcome, error) {
	if e == nil || e.policies == nil {
		return OutcomeBlock, errors.New("Cedar authorization engine is not initialized")
	}
	if err := validateInitiatePayment(input); err != nil {
		return OutcomeBlock, err
	}

	delegate := types.NewEntityUID("User", types.String(input.DelegateID))
	owner := types.NewEntityUID("User", types.String(input.OwnerID))
	accountOwner := types.NewEntityUID("User", types.String(input.AccountOwnerID))
	account := types.NewEntityUID("Account", types.String(input.AccountID))
	link := types.NewEntityUID("DelegationLink", types.String(input.LinkID))

	permissionValues := make([]types.Value, 0, len(input.Permissions))
	for _, permission := range input.Permissions {
		permissionValues = append(permissionValues, types.String(permission))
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
				"owner":          owner,
				"delegate":       delegate,
				"status":         types.String(input.LinkStatus),
				"permissions":    types.NewSet(permissionValues...),
				"validFrom":      types.Long(input.ValidFrom),
				"validUntil":     types.Long(input.ValidUntil),
				"maxTxThreshold": types.Long(input.MaxTxThreshold),
				"dailyCap":       types.Long(input.DailyCap),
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
			"dailySpent":       types.Long(input.DailySpent),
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

	hasDailyCapForbid := false
	hasEscalationForbid := false
	for _, reason := range diagnostic.Reasons {
		switch string(reason.PolicyID) {
		case policyDailyCapExceeded:
			hasDailyCapForbid = true
		case policyEscalateApproval:
			hasEscalationForbid = true
		}
	}
	if hasDailyCapForbid {
		return OutcomeBlock, nil
	}
	if hasEscalationForbid {
		return OutcomeRequirePrimaryApproval, nil
	}
	return OutcomeBlock, nil
}

func (e *Engine) EvaluateViewTransactions(input ViewTransactionsAuthorization) (DecisionOutcome, error) {
	if e == nil || e.policies == nil {
		return OutcomeBlock, errors.New("Cedar authorization engine is not initialized")
	}
	if err := validateViewTransactionsAuthorization(input); err != nil {
		return OutcomeBlock, err
	}

	delegate := types.NewEntityUID("User", types.String(input.DelegateID))
	owner := types.NewEntityUID("User", types.String(input.OwnerID))
	accountOwner := types.NewEntityUID("User", types.String(input.AccountOwnerID))
	account := types.NewEntityUID("Account", types.String(input.AccountID))
	link := types.NewEntityUID("DelegationLink", types.String(input.LinkID))

	permissionValues := make([]types.Value, 0, len(input.Permissions))
	for _, permission := range input.Permissions {
		permissionValues = append(permissionValues, types.String(permission))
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
				"permissions": types.NewSet(permissionValues...),
				"validFrom":   types.Long(input.ValidFrom),
				"validUntil":  types.Long(input.ValidUntil),
			}),
		},
	}

	request := types.Request{
		Principal: delegate,
		Action:    types.NewEntityUID("Action", "view_transactions"),
		Resource:  account,
		Context: types.NewRecord(types.RecordMap{
			"now":  types.Long(input.Now),
			"link": link,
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

func (e *Engine) EvaluatePaymentApproval(input PaymentApprovalAuthorization) (DecisionOutcome, error) {
	if e == nil || e.policies == nil {
		return OutcomeBlock, errors.New("Cedar authorization engine is not initialized")
	}
	if err := validatePaymentApprovalAuthorization(input); err != nil {
		return OutcomeBlock, err
	}

	delegate := types.NewEntityUID("User", types.String(input.DelegateID))
	linkOwner := types.NewEntityUID("User", types.String(input.LinkOwnerID))
	paymentOwner := types.NewEntityUID("User", types.String(input.PaymentOwnerID))
	paymentDelegate := types.NewEntityUID("User", types.String(input.PaymentDelegateID))
	paymentInitiator := types.NewEntityUID("User", types.String(input.PaymentInitiatorID))
	payment := types.NewEntityUID("Payment", types.String(input.PaymentID))
	link := types.NewEntityUID("DelegationLink", types.String(input.LinkID))

	permissionValues := make([]types.Value, 0, len(input.Permissions))
	for _, permission := range input.Permissions {
		permissionValues = append(permissionValues, types.String(permission))
	}

	entities := types.EntityMap{
		delegate:         {UID: delegate},
		linkOwner:        {UID: linkOwner},
		paymentOwner:     {UID: paymentOwner},
		paymentDelegate:  {UID: paymentDelegate},
		paymentInitiator: {UID: paymentInitiator},
		payment: {
			UID: payment,
			Attributes: types.NewRecord(types.RecordMap{
				"owner":       paymentOwner,
				"delegate":    paymentDelegate,
				"initiatedBy": paymentInitiator,
				"status":      types.String(input.PaymentStatus),
				"amount":      types.Long(input.PaymentAmount),
			}),
		},
		link: {
			UID: link,
			Attributes: types.NewRecord(types.RecordMap{
				"owner":       linkOwner,
				"delegate":    delegate,
				"status":      types.String(input.LinkStatus),
				"permissions": types.NewSet(permissionValues...),
				"validFrom":   types.Long(input.ValidFrom),
				"validUntil":  types.Long(input.ValidUntil),
			}),
		},
	}

	request := types.Request{
		Principal: delegate,
		Action:    types.NewEntityUID("Action", "approve_payment"),
		Resource:  payment,
		Context: types.NewRecord(types.RecordMap{
			"now":  types.Long(input.Now),
			"link": link,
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

func (e *Engine) EvaluatePrimaryPaymentApproval(input PrimaryPaymentApprovalAuthorization) (DecisionOutcome, error) {
	if e == nil || e.policies == nil {
		return OutcomeBlock, errors.New("Cedar authorization engine is not initialized")
	}
	if err := validatePrimaryPaymentApprovalAuthorization(input); err != nil {
		return OutcomeBlock, err
	}

	primary := types.NewEntityUID("User", types.String(input.PrimaryUserID))
	paymentOwner := types.NewEntityUID("User", types.String(input.PaymentOwnerID))
	paymentDelegate := types.NewEntityUID("User", types.String(input.PaymentDelegateID))
	paymentInitiator := types.NewEntityUID("User", types.String(input.PaymentInitiatorID))
	payment := types.NewEntityUID("Payment", types.String(input.PaymentID))

	entities := types.EntityMap{
		primary:          {UID: primary},
		paymentOwner:     {UID: paymentOwner},
		paymentDelegate:  {UID: paymentDelegate},
		paymentInitiator: {UID: paymentInitiator},
		payment: {
			UID: payment,
			Attributes: types.NewRecord(types.RecordMap{
				"owner":       paymentOwner,
				"delegate":    paymentDelegate,
				"initiatedBy": paymentInitiator,
				"status":      types.String(input.PaymentStatus),
				"amount":      types.Long(input.PaymentAmount),
			}),
		},
	}

	request := types.Request{
		Principal: primary,
		Action:    types.NewEntityUID("Action", "approve_delegate_payment"),
		Resource:  payment,
		Context:   types.NewRecord(types.RecordMap{}),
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

func validateInitiatePayment(input InitiatePaymentAuthorization) error {
	if strings.TrimSpace(input.DelegateID) == "" ||
		strings.TrimSpace(input.OwnerID) == "" ||
		strings.TrimSpace(input.AccountOwnerID) == "" ||
		strings.TrimSpace(input.AccountID) == "" ||
		strings.TrimSpace(input.LinkID) == "" {
		return fmt.Errorf("%w: entity IDs must not be empty", ErrInvalidPaymentInput)
	}
	switch input.LinkStatus {
	case LinkStatusPending, LinkStatusActive, LinkStatusRevoked, LinkStatusExpired:
	default:
		return fmt.Errorf("%w: unsupported delegation status %q", ErrInvalidPaymentInput, input.LinkStatus)
	}
	for _, permission := range input.Permissions {
		if !IsKnownPermission(permission) {
			return fmt.Errorf("%w: unsupported delegation permission %q", ErrInvalidPaymentInput, permission)
		}
	}
	if input.ValidUntil < input.ValidFrom {
		return fmt.Errorf("%w: validity end precedes validity start", ErrInvalidPaymentInput)
	}
	if input.Amount < 0 || input.DailySpent < 0 || input.MaxTxThreshold < 0 || input.DailyCap < 0 {
		return fmt.Errorf("%w: amounts and spending limits must not be negative", ErrInvalidPaymentInput)
	}
	if input.Amount > int64(^uint64(0)>>1)-input.DailySpent {
		return fmt.Errorf("%w: amount plus daily spending overflows Cedar Long", ErrInvalidPaymentInput)
	}
	return nil
}

func validateViewTransactionsAuthorization(input ViewTransactionsAuthorization) error {
	if strings.TrimSpace(input.DelegateID) == "" ||
		strings.TrimSpace(input.OwnerID) == "" ||
		strings.TrimSpace(input.AccountOwnerID) == "" ||
		strings.TrimSpace(input.AccountID) == "" ||
		strings.TrimSpace(input.LinkID) == "" {
		return fmt.Errorf("%w: entity IDs must not be empty", ErrInvalidViewTransactionsInput)
	}
	switch input.LinkStatus {
	case LinkStatusPending, LinkStatusActive, LinkStatusRevoked, LinkStatusExpired:
	default:
		return fmt.Errorf("%w: unsupported delegation status %q", ErrInvalidViewTransactionsInput, input.LinkStatus)
	}
	for _, permission := range input.Permissions {
		if !IsKnownPermission(permission) {
			return fmt.Errorf("%w: unsupported delegation permission %q", ErrInvalidViewTransactionsInput, permission)
		}
	}
	if input.ValidUntil < input.ValidFrom {
		return fmt.Errorf("%w: validity end precedes start", ErrInvalidViewTransactionsInput)
	}
	return nil
}

func validatePaymentApprovalAuthorization(input PaymentApprovalAuthorization) error {
	if strings.TrimSpace(input.DelegateID) == "" ||
		strings.TrimSpace(input.LinkOwnerID) == "" ||
		strings.TrimSpace(input.PaymentOwnerID) == "" ||
		strings.TrimSpace(input.PaymentDelegateID) == "" ||
		strings.TrimSpace(input.PaymentInitiatorID) == "" ||
		strings.TrimSpace(input.LinkID) == "" ||
		strings.TrimSpace(input.PaymentID) == "" {
		return fmt.Errorf("%w: entity IDs must not be empty", ErrInvalidPaymentInput)
	}
	switch input.LinkStatus {
	case LinkStatusPending, LinkStatusActive, LinkStatusRevoked, LinkStatusExpired:
	default:
		return fmt.Errorf("%w: unsupported delegation status %q", ErrInvalidPaymentInput, input.LinkStatus)
	}
	for _, permission := range input.Permissions {
		if !IsKnownPermission(permission) {
			return fmt.Errorf("%w: unsupported delegation permission %q", ErrInvalidPaymentInput, permission)
		}
	}
	if input.ValidUntil < input.ValidFrom {
		return fmt.Errorf("%w: validity end precedes start", ErrInvalidPaymentInput)
	}
	if input.PaymentAmount < 0 {
		return fmt.Errorf("%w: payment amount must not be negative", ErrInvalidPaymentInput)
	}
	return nil
}

func validatePrimaryPaymentApprovalAuthorization(input PrimaryPaymentApprovalAuthorization) error {
	if strings.TrimSpace(input.PrimaryUserID) == "" ||
		strings.TrimSpace(input.PaymentOwnerID) == "" ||
		strings.TrimSpace(input.PaymentDelegateID) == "" ||
		strings.TrimSpace(input.PaymentInitiatorID) == "" ||
		strings.TrimSpace(input.PaymentID) == "" {
		return fmt.Errorf("%w: entity IDs must not be empty", ErrInvalidPaymentInput)
	}
	if input.PaymentAmount < 0 {
		return fmt.Errorf("%w: payment amount must not be negative", ErrInvalidPaymentInput)
	}
	return nil
}
