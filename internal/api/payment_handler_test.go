package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"digitalautonomy/internal/payment"
	"digitalautonomy/internal/session"
)

type paymentTestSessions struct {
	userID string
	err    error
}

func (s paymentTestSessions) GetUserIDByToken(context.Context, string) (string, error) {
	return s.userID, s.err
}

type paymentTestService struct {
	actorID string
	params  payment.InitiateParams
	payment payment.Payment
	err     error
	calls   int
}

func (s *paymentTestService) Initiate(
	_ context.Context,
	actorID string,
	params payment.InitiateParams,
) (payment.Payment, error) {
	s.calls++
	s.actorID = actorID
	s.params = params
	return s.payment, s.err
}

func (s *paymentTestService) Approve(context.Context, string, string) (payment.Payment, error) {
	return s.payment, s.err
}

func TestPaymentHandlerInitiateUsesSessionAndIntegerPence(t *testing.T) {
	service := &paymentTestService{
		payment: payment.Payment{
			ID:                "payment-1",
			OwnerID:           "owner-1",
			AmountPence:       1234,
			CurrencyCode:      payment.CurrencyGBP,
			InitiatedByUserID: "owner-1",
			Status:            payment.StatusApproved,
		},
	}
	handler := NewPaymentHandler(paymentTestSessions{userID: "owner-1"}, service)
	request := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(
		`{"account_id":"account-1","amount_pence":1234,"recipient_name":"Recipient","recipient_account":"GB00TEST"}`,
	))
	request.AddCookie(&http.Cookie{Name: "session", Value: "token"})
	response := httptest.NewRecorder()

	handler.Initiate(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("Initiate() status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body)
	}
	if service.calls != 1 || service.actorID != "owner-1" {
		t.Fatalf("service calls=%d actor=%q, want one call as owner-1", service.calls, service.actorID)
	}
	if service.params.AmountPence != 1234 || service.params.AccountID != "account-1" {
		t.Errorf("service params = %#v, want integer pence and account-1", service.params)
	}
}

func TestPaymentHandlerRejectsFractionalPence(t *testing.T) {
	service := &paymentTestService{}
	handler := NewPaymentHandler(paymentTestSessions{userID: "owner-1"}, service)
	request := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(
		`{"account_id":"account-1","amount_pence":12.34,"recipient_name":"Recipient","recipient_account":"GB00TEST"}`,
	))
	request.AddCookie(&http.Cookie{Name: "session", Value: "token"})
	response := httptest.NewRecorder()

	handler.Initiate(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("Initiate() status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if service.calls != 0 {
		t.Fatalf("service calls = %d, want 0", service.calls)
	}
}

func TestPaymentHandlerRejectsInvalidSession(t *testing.T) {
	service := &paymentTestService{}
	handler := NewPaymentHandler(paymentTestSessions{err: session.ErrTokenExpired}, service)
	request := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(`{}`))
	request.AddCookie(&http.Cookie{Name: "session", Value: "expired"})
	response := httptest.NewRecorder()

	handler.Initiate(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("Initiate() status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if service.calls != 0 {
		t.Fatalf("service calls = %d, want 0", service.calls)
	}
}
