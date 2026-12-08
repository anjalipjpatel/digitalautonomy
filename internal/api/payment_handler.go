package api

import (
	"context"
	"digitalautonomy/internal/payment"
	"digitalautonomy/internal/session"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type paymentSessionValidator interface {
	GetUserIDByToken(ctx context.Context, token string) (string, error)
}

type paymentService interface {
	Initiate(ctx context.Context, actorID string, params payment.InitiateParams) (payment.Payment, error)
	Approve(ctx context.Context, actorID, paymentID string) (payment.Payment, error)
}

type initiatePaymentRequest struct {
	AccountID        string `json:"account_id"`
	DelegateUserID   string `json:"delegate_user_id,omitempty"`
	AmountPence      int64  `json:"amount_pence"`
	RecipientName    string `json:"recipient_name"`
	RecipientAccount string `json:"recipient_account"`
	Reference        string `json:"reference,omitempty"`
}

type PaymentHandler struct {
	sessions paymentSessionValidator
	payments paymentService
}

func NewPaymentHandler(sessions paymentSessionValidator, payments paymentService) *PaymentHandler {
	return &PaymentHandler{sessions: sessions, payments: payments}
}

// Initiate godoc
// @Summary Initiate a payment
// @Description Creates an internally approved or pending-review payment after Cedar authorization.
// @Tags payments
// @Accept json
// @Produce json
// @Param request body initiatePaymentRequest true "Payment request in pence"
// @Success 201 {object} payment.Payment "Payment recorded"
// @Failure 400 {string} string "Invalid payment request"
// @Failure 401 {string} string "Missing or invalid session"
// @Failure 403 {string} string "Payment is not authorized"
// @Failure 409 {string} string "Approval settings are not usable"
// @Failure 500 {string} string "Could not initiate payment"
// @Router /payments [post]
func (h *PaymentHandler) Initiate(w http.ResponseWriter, r *http.Request) {
	actorID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}

	var req initiatePaymentRequest
	if err := decodePaymentRequest(r, &req); err != nil {
		http.Error(w, "invalid payment request", http.StatusBadRequest)
		return
	}

	created, err := h.payments.Initiate(r.Context(), actorID, payment.InitiateParams{
		AccountID:        req.AccountID,
		DelegateUserID:   req.DelegateUserID,
		AmountPence:      req.AmountPence,
		RecipientName:    req.RecipientName,
		RecipientAccount: req.RecipientAccount,
		Reference:        req.Reference,
	})
	if h.writePaymentError(w, err) {
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

// Approve godoc
// @Summary Approve a pending payment
// @Description Approves a pending payment after checking the approver against the applicable Cedar policy.
// @Tags payments
// @Produce json
// @Param id path string true "Payment ID"
// @Success 200 {object} payment.Payment "Payment approved internally"
// @Failure 400 {string} string "Invalid payment ID"
// @Failure 401 {string} string "Missing or invalid session"
// @Failure 403 {string} string "Payment approval is not authorized"
// @Failure 404 {string} string "Payment not found"
// @Failure 409 {string} string "Payment is no longer pending"
// @Failure 500 {string} string "Could not approve payment"
// @Router /payments/{id}/approve [post]
func (h *PaymentHandler) Approve(w http.ResponseWriter, r *http.Request) {
	actorID, ok := h.authenticatedUserID(w, r)
	if !ok {
		return
	}

	approved, err := h.payments.Approve(r.Context(), actorID, r.PathValue("id"))
	if h.writePaymentError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, approved)
}

func (h *PaymentHandler) authenticatedUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	cookie, err := r.Cookie("session")
	if err != nil || cookie.Value == "" {
		http.Error(w, "missing session cookie", http.StatusUnauthorized)
		return "", false
	}

	userID, err := h.sessions.GetUserIDByToken(r.Context(), cookie.Value)
	if errors.Is(err, session.ErrInvalidSession) ||
		errors.Is(err, session.ErrTokenExpired) ||
		errors.Is(err, session.ErrTokenRevoked) {
		http.Error(w, "unauthorised", http.StatusUnauthorized)
		return "", false
	}
	if err != nil {
		http.Error(w, "could not validate session", http.StatusInternalServerError)
		return "", false
	}
	return userID, true
}

func (h *PaymentHandler) writePaymentError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, payment.ErrInvalidInput):
		http.Error(w, "invalid payment request", http.StatusBadRequest)
	case errors.Is(err, payment.ErrDelegateSelectionRequired):
		http.Error(w, "select a delegate for this payment", http.StatusBadRequest)
	case errors.Is(err, payment.ErrForbidden), errors.Is(err, payment.ErrApprovalUnavailable):
		http.Error(w, "payment action is not authorized", http.StatusForbidden)
	case errors.Is(err, payment.ErrPaymentNotFound):
		http.Error(w, "payment not found", http.StatusNotFound)
	case errors.Is(err, payment.ErrPaymentNotPending):
		http.Error(w, "payment is no longer pending review", http.StatusConflict)
	case errors.Is(err, payment.ErrAuthorizationConfigNotReady):
		http.Error(w, "payment authorization settings are not configured", http.StatusConflict)
	default:
		http.Error(w, "could not process payment", http.StatusInternalServerError)
	}
	return true
}

func decodePaymentRequest(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request must contain a single JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
