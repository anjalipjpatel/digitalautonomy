package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

type testAuthorizer struct {
	err   error
	calls int
	order *[]string
}

func (a *testAuthorizer) AuthorizeViewTransactions(
	context.Context,
	string,
	string,
) error {
	a.calls++
	if a.order != nil {
		*a.order = append(*a.order, "authorize")
	}
	return a.err
}

type testReader struct {
	result json.RawMessage
	err    error
	calls  int
	order  *[]string
}

func (r *testReader) ListTransactions(context.Context, string) (json.RawMessage, error) {
	r.calls++
	if r.order != nil {
		*r.order = append(*r.order, "read")
	}
	return r.result, r.err
}

func TestServiceAuthorizesBeforeReadingTransactions(t *testing.T) {
	var order []string
	authorizer := &testAuthorizer{order: &order}
	reader := &testReader{
		result: json.RawMessage(`{"Data":{"Transaction":[]}}`),
		order:  &order,
	}
	service := NewService(authorizer, reader)

	got, err := service.ListTransactions(context.Background(), "delegate-1", "account-1")
	if err != nil {
		t.Fatalf("ListTransactions() error = %v", err)
	}
	if string(got) != string(reader.result) {
		t.Errorf("ListTransactions() = %s, want %s", got, reader.result)
	}
	if authorizer.calls != 1 || reader.calls != 1 {
		t.Errorf("calls: authorize=%d reader=%d, want one each", authorizer.calls, reader.calls)
	}
	if !reflect.DeepEqual(order, []string{"authorize", "read"}) {
		t.Errorf("call order = %v, want [authorize read]", order)
	}
}

func TestServiceDoesNotReadTransactionsWhenAuthorizationDenied(t *testing.T) {
	denied := errors.New("access denied")
	authorizer := &testAuthorizer{err: denied}
	reader := &testReader{result: json.RawMessage(`{"Data":{"Transaction":[]}}`)}
	service := NewService(authorizer, reader)

	_, err := service.ListTransactions(context.Background(), "delegate-1", "account-1")
	if !errors.Is(err, denied) {
		t.Fatalf("ListTransactions() error = %v, want %v", err, denied)
	}
	if authorizer.calls != 1 {
		t.Errorf("authorization calls = %d, want 1", authorizer.calls)
	}
	if reader.calls != 0 {
		t.Errorf("transaction reader calls = %d, want 0 after denial", reader.calls)
	}
}

func TestServiceReturnsReaderError(t *testing.T) {
	readErr := errors.New("transaction source unavailable")
	authorizer := &testAuthorizer{}
	reader := &testReader{err: readErr}
	service := NewService(authorizer, reader)

	_, err := service.ListTransactions(context.Background(), "owner-1", "account-1")
	if !errors.Is(err, readErr) {
		t.Fatalf("ListTransactions() error = %v, want %v", err, readErr)
	}
	if reader.calls != 1 {
		t.Errorf("transaction reader calls = %d, want 1", reader.calls)
	}
}
