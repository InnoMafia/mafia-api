package game

import (
	"context"

	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
)

func (s *Service) GetPlayerShop(ctx context.Context, _ *v.GetPlayerShopRequest) (*v.GetPlayerShopResponse, error) {
	shop, err := s.games.PlayerShop(ctx, s.actor, s.club, nil)
	if err != nil {
		return nil, apiError(err)
	}
	out := &v.GetPlayerShopResponse{Balance: int32(shop.Balance), Shortfall: int32(shop.Shortfall), PointsPerWin: usecase.PointsPerWin}
	for _, i := range shop.Items {
		out.Items = append(out.Items, &v.ProfileItem{Category: i.Category, Key: i.Key, Price: int32(i.Price), Owned: i.Owned})
	}
	return out, nil
}
