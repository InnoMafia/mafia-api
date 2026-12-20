package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) GetAccount(ctx context.Context, q *v.GetAccountRequest) (*v.GetAccountResponse, error) {
	data, err := dataMessage(usecase.Rights(ctx))
	return &v.GetAccountResponse{Data: data}, err
}
