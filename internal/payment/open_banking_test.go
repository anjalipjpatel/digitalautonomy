package payment

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"digitalautonomy/internal/authz"
)

func TestOpenBankingClientSubmitSendsDomesticPaymentAndParsesResponse(t *testing.T) {
	var request struct {
		Data struct {
			ConsentID  string `json:"ConsentId"`
			Initiation struct {
				InstructionIdentification string `json:"InstructionIdentification"`
				EndToEndIdentification    string `json:"EndToEndIdentification"`
				InstructedAmount          struct {
					Amount   string `json:"Amount"`
					Currency string `json:"Currency"`
				} `json:"InstructedAmount"`
				CreditorAccount struct {
					SchemeName     string `json:"SchemeName"`
					Identification string `json:"Identification"`
					Name           string `json:"Name"`
				} `json:"CreditorAccount"`
				RemittanceInformation struct {
					Unstructured []string `json:"Unstructured"`
				} `json:"RemittanceInformation"`
			} `json:"Initiation"`
		} `json:"Data"`
		Risk struct {
			PaymentContextCode string `json:"PaymentContextCode"`
		} `json:"Risk"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("request method = %q, want POST", r.Method)
		}
		if r.URL.Path != "/open-banking/v4.0/pisp/domestic-payments" {
			t.Errorf("request path = %q, want /open-banking/v4.0/pisp/domestic-payments", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := r.Header.Get("x-idempotency-key"); got != "123e4567-e89b-12d3-a456-426614174000" {
			t.Errorf("x-idempotency-key = %q, want payment ID", got)
		}
		if got := r.Header.Get("x-mock-payment-outcome"); got != "" {
			t.Errorf("x-mock-payment-outcome = %q, want no override for default outcome", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decoding request body: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{
			"Data": {
				"DomesticPaymentId": "provider-payment-001",
				"ConsentId": "mock-consent-001",
				"Status": "ACSP",
				"StatusReason": [
					{"StatusReasonDescription": "Accepted for processing."}
				]
			}
		}`)
	}))
	defer server.Close()

	client, err := NewOpenBankingClient(
		server.URL+"/open-banking/v4.0/pisp",
		"mock-consent-001",
		"UK.OBIE.IBAN",
		"",
	)
	if err != nil {
		t.Fatalf("NewOpenBankingClient() error = %v", err)
	}

	payment := Payment{
		ID:               "123e4567-e89b-12d3-a456-426614174000",
		AmountPence:      1234,
		RecipientName:    "Example Recipient",
		RecipientAccount: "GB00TEST",
		Reference:        "Invoice 42",
	}
	result, err := client.Submit(context.Background(), payment)
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}

	wantInstructionID := "123e4567e89b12d3a456426614174000"
	if request.Data.ConsentID != "mock-consent-001" {
		t.Errorf("request ConsentId = %q, want mock-consent-001", request.Data.ConsentID)
	}
	if request.Data.Initiation.InstructionIdentification != wantInstructionID ||
		request.Data.Initiation.EndToEndIdentification != wantInstructionID {
		t.Errorf("request identifiers = %q/%q, want %q",
			request.Data.Initiation.InstructionIdentification,
			request.Data.Initiation.EndToEndIdentification,
			wantInstructionID)
	}
	if request.Data.Initiation.InstructedAmount.Amount != "12.34" ||
		request.Data.Initiation.InstructedAmount.Currency != CurrencyGBP {
		t.Errorf("request amount = %#v, want GBP 12.34", request.Data.Initiation.InstructedAmount)
	}
	if request.Data.Initiation.CreditorAccount.Identification != payment.RecipientAccount ||
		request.Data.Initiation.CreditorAccount.Name != payment.RecipientName ||
		request.Data.Initiation.CreditorAccount.SchemeName != "UK.OBIE.IBAN" {
		t.Errorf("request creditor account = %#v, want account from payment", request.Data.Initiation.CreditorAccount)
	}
	if len(request.Data.Initiation.RemittanceInformation.Unstructured) != 1 ||
		request.Data.Initiation.RemittanceInformation.Unstructured[0] != payment.Reference {
		t.Errorf("request remittance information = %#v, want %q",
			request.Data.Initiation.RemittanceInformation.Unstructured,
			payment.Reference)
	}
	if request.Risk.PaymentContextCode != "TransferToThirdParty" {
		t.Errorf("Risk.PaymentContextCode = %q, want TransferToThirdParty", request.Risk.PaymentContextCode)
	}

	if result == nil {
		t.Fatal("Submit() returned a nil result")
	}
	if result.DomesticPaymentID != "provider-payment-001" ||
		result.ConsentID != "mock-consent-001" ||
		result.Status != "ACSP" ||
		result.StatusReason != "Accepted for processing." {
		t.Errorf("Submit() result = %#v, want parsed provider response", result)
	}
}

func TestInitiateSubmitsToMockAndPersistsProviderOutcomes(t *testing.T) {
	tests := []struct {
		name                 string
		mockOutcome          string
		providerStatus       string
		providerPaymentID    string
		providerStatusReason string
		wantPaymentStatus    string
	}{
		{
			name:              "default accepted response",
			providerStatus:    "ACSP",
			providerPaymentID: "mock-payment-001",
			wantPaymentStatus: string(StatusSubmitted),
		},
		{
			name:                 "header-selected rejection response",
			mockOutcome:          "reject",
			providerStatus:       "RJCT",
			providerPaymentID:    "mock-payment-rejected-001",
			providerStatusReason: "Rejected by mock.",
			wantPaymentStatus:    string(StatusFailed),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("x-mock-payment-outcome"); got != tt.mockOutcome {
					t.Errorf("x-mock-payment-outcome = %q, want %q", got, tt.mockOutcome)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = fmt.Fprintf(w, `{
					"Data": {
						"DomesticPaymentId": %q,
						"ConsentId": "mock-consent-001",
						"Status": %q,
						"StatusReason": [
							{"StatusReasonDescription": %q}
						]
					}
				}`, tt.providerPaymentID, tt.providerStatus, tt.providerStatusReason)
			}))
			defer server.Close()

			client, err := NewOpenBankingClient(
				server.URL+"/open-banking/v4.0/pisp",
				"mock-consent-001",
				"UK.OBIE.IBAN",
				tt.mockOutcome,
			)
			if err != nil {
				t.Fatalf("NewOpenBankingClient() error = %v", err)
			}

			engine, err := authz.NewEngine("../../policies/delegation.cedar")
			if err != nil {
				t.Fatalf("NewEngine() error = %v", err)
			}
			tx := &testTransaction{accountOwnerID: "owner-1"}
			service := NewService(testStore{tx: tx}, engine, client)
			service.now = func() time.Time { return time.Unix(150, 0).UTC() }

			created, err := service.Initiate(context.Background(), "owner-1", InitiateParams{
				AccountID:        "account-1",
				AmountPence:      1234,
				RecipientName:    "Recipient",
				RecipientAccount: "GB00TEST",
			})
			if err != nil {
				t.Fatalf("Initiate() error = %v", err)
			}
			if created.Status != tt.wantPaymentStatus {
				t.Errorf("Initiate() status = %q, want %q", created.Status, tt.wantPaymentStatus)
			}
			if created.ProviderPaymentID != tt.providerPaymentID ||
				created.ProviderStatus != tt.providerStatus ||
				created.ProviderStatusReason != tt.providerStatusReason {
				t.Errorf("Initiate() provider fields = %#v, want ID=%q status=%q reason=%q",
					created,
					tt.providerPaymentID,
					tt.providerStatus,
					tt.providerStatusReason)
			}
			if !tx.committed || !tx.submissionRecorded {
				t.Errorf("payment committed=%v submissionRecorded=%v, want both true",
					tx.committed, tx.submissionRecorded)
			}
		})
	}
}
