package game

import (
	"context"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

func (s *Service) ApplyGameCommand(ctx context.Context, request *gamev1.ApplyGameCommandRequest) (*gamev1.ApplyGameCommandResponse, error) {
	payload := request.GetCommand()
	if payload == nil {
		return nil, apiError(judge.ErrInvalidCommand)
	}
	picks := make([]int, len(payload.GetPicks()))
	for i, pick := range payload.GetPicks() {
		picks[i] = int(pick)
	}
	command := judge.Command{
		Type: payload.GetType(), ProfileID: payload.GetPlayerId(), ID: toInt(payload.Id), Name: payload.GetName(), Role: payload.GetRole(),
		Delta: int(payload.GetDelta()), Field: payload.GetField(), Picks: picks, SpeechID: payload.GetSpeechId(),
		Index: int(payload.GetIndex()), Voter: toInt(payload.Voter), Round: payload.GetRound(),
		Confirmed: payload.GetConfirmed(), Eliminate: payload.GetEliminate(), Key: payload.GetKey(), Notes: payload.GetNotes(),
		NumberValue: payload.NumberValue, TextValue: payload.TextValue, BoolValue: payload.BoolValue,
	}
	record, err := s.games.Apply(ctx, s.actor, s.club, request.GetId(), int(request.GetRevision()), command)
	if err != nil {
		return nil, apiError(err)
	}
	game, err := gameMessage(record)
	if err != nil {
		return nil, err
	}
	return &gamev1.ApplyGameCommandResponse{Game: game}, nil
}

func toInt(value *int32) *int {
	if value == nil {
		return nil
	}
	result := int(*value)
	return &result
}
