package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrIncompleteConfiguration              = errors.New("Open Banking mock configuration is incomplete.")
	ErrPaymentMissingProviderRequestFields  = errors.New("payment is missing required provider request fields.")
	ErrExceedsCharacterLimit                = errors.New("reference exceeds 140 character limit.")
	ErrPaymentIDAsInstructionIdentification = errors.New("payment ID cannot be used as provider instruction identification.")
	ErrOpenBankingResponseMissingData       = errors.New("Open Banking response is missing or has unexpected payment data")
)

type SubmissionResult struct {
	DomesticPaymentID string
	ConsentID         string
	Status            string
	StatusReason      string
}

type PaymentInitiator interface {
	Submit(ctx context.Context, payment Payment) (*SubmissionResult, error)
}

type OpenBankingClient struct {
	baseURL        string
	consentID      string // mock-only, pre-authorised consent
	creditorScheme string // mock-only; match test account data
	mockOutcome    string
	httpClient     *http.Client
}

func NewOpenBankingClient(baseURL, consentID, creditorScheme, mockOutcome string) (*OpenBankingClient, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsedURL, err := url.Parse(baseURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		strings.TrimSpace(consentID) == "" ||
		strings.TrimSpace(creditorScheme) == "" {
		return nil, ErrIncompleteConfiguration
	}

	if mockOutcome != "" && mockOutcome != "reject" {
		return nil, fmt.Errorf("unsupported mock payment outcome %q", mockOutcome)
	}

	return &OpenBankingClient{
		baseURL:        baseURL,
		consentID:      consentID,
		creditorScheme: creditorScheme,
		mockOutcome:    mockOutcome,
		httpClient:     &http.Client{Timeout: 10 * time.Second},
	}, nil
}

func (c *OpenBankingClient) Submit(ctx context.Context, payment Payment) (*SubmissionResult, error) {
	if payment.ID == "" || payment.AmountPence <= 0 || payment.RecipientName == "" || payment.RecipientAccount == "" {
		return nil, ErrPaymentMissingProviderRequestFields
	}
	if utf8.RuneCountInString(payment.Reference) > 140 {
		return nil, ErrExceedsCharacterLimit
	}

	// Internal payment ID is UUID - removing hyphens gives 35-char InstructionIdentification for provider.
	instructionID := strings.ReplaceAll(payment.ID, "-", "")
	if len(instructionID) == 0 || len(instructionID) > 35 {
		return nil, ErrPaymentIDAsInstructionIdentification
	}

	amount := fmt.Sprintf("%d.%02d", payment.AmountPence/100, payment.AmountPence%100)

	initiation := domesticPaymentInitiation{
		InstructionIdentification: instructionID,
		EndToEndIdentification:    instructionID,
		InstructedAmount: domesticPaymentAmount{
			Amount:   amount,
			Currency: CurrencyGBP,
		},
		CreditorAccount: domesticCreditorAccount{
			SchemeName:     c.creditorScheme,
			Identification: payment.RecipientAccount,
			Name:           payment.RecipientName,
		},
	}
	if payment.Reference != "" {
		initiation.RemittanceInformation = &domesticRemittance{
			Unstructured: []string{payment.Reference},
		}
	}

	requestBody, err := json.Marshal(domesticPaymentRequest{
		Data: domesticPaymentData{
			ConsentID:  c.consentID,
			Initiation: initiation,
		},
		Risk: domesticPaymentRisk{
			PaymentContextCode: "TransferToThirdParty",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encoding domestic payment request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/domestic-payments", bytes.NewReader(requestBody))
	if err != nil {
		return nil, fmt.Errorf("creating domestic payment request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-idempotency-key", payment.ID)
	if c.mockOutcome != "" {
		// Allows us to define what type of return to expect
		req.Header.Set("x-mock-payment-outcome", c.mockOutcome)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending domestic payment request: %w", err)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("reading domestic payment response: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("Open banking mock returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var response domesticPaymentResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return nil, fmt.Errorf("decoding domestic payment response: %w", err)
	}
	if response.Data.DomesticPaymentID == "" ||
		response.Data.ConsentID != c.consentID ||
		response.Data.Status == "" {
		return nil, ErrOpenBankingResponseMissingData
	}

	var reason string
	for _, statusReason := range response.Data.StatusReason {
		if statusReason.Description != "" {
			reason = statusReason.Description
			break
		}
	}

	return &SubmissionResult{
		DomesticPaymentID: response.Data.DomesticPaymentID,
		ConsentID:         response.Data.ConsentID,
		Status:            response.Data.Status,
		StatusReason:      reason,
	}, nil
}
