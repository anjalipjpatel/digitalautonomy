package transaction

import (
	"context"
	"encoding/json"
)

type accessAuthorizer interface {
	AuthorizeViewTransactions(ctx context.Context, actorID, accountID string) error
}

type reader interface {
	ListTransactions(ctx context.Context, accountID string) (json.RawMessage, error)
}

type Service struct {
	authorization accessAuthorizer
	reader        reader
}

func NewService(authorization accessAuthorizer, reader reader) *Service {
	return &Service{authorization: authorization, reader: reader}
}

func (s *Service) ListTransactions(
	ctx context.Context,
	actorID string,
	accountID string,
) (json.RawMessage, error) {
	if err := s.authorization.AuthorizeViewTransactions(ctx, actorID, accountID); err != nil {
		return nil, err
	}
	return s.reader.ListTransactions(ctx, accountID)
}
