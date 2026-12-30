package game

import (
	"encoding/json"
	"errors"

	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

type Service struct {
	feeds  feedRegistry
	access *usecase.Access
	gamev1.UnimplementedGameServiceServer
	games *usecase.Games
	actor usecase.GameActor
	club  string
}

func New(games *usecase.Games, actor usecase.GameActor, club string, access *usecase.Access) *Service {
	return &Service{access: access, games: games, actor: actor, club: club}
}

func apiError(err error) error {
	switch {
	case errors.Is(err, usecase.ErrLogin):
		return status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, usecase.ErrAttempts):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, usecase.ErrAlias), errors.Is(err, usecase.ErrRound):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, usecase.ErrPlayerFunds), errors.Is(err, usecase.ErrStyleFunds), errors.Is(err, usecase.ErrClubMembership), errors.Is(err, usecase.ErrClubOwner),
		errors.Is(err, usecase.ErrUnfinished), errors.Is(err, usecase.ErrAliasCooldown), errors.Is(err, usecase.ErrAdminConflict), errors.Is(err, usecase.ErrMergeConflict):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, usecase.ErrReason), errors.Is(err, usecase.ErrEntry), errors.Is(err, usecase.ErrTelegram), errors.Is(err, usecase.ErrVK):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, usecase.ErrGameForbidden):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, usecase.ErrGameNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, usecase.ErrGameConflict):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, judge.ErrConfirmation):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, judge.ErrNoSeating), errors.Is(err, judge.ErrDifferentRoster), errors.Is(err, judge.ErrSeatingStarted), errors.Is(err, judge.ErrInvalidCommand):
		return status.Error(codes.InvalidArgument, err.Error())
	default:
		return status.Error(codes.Internal, "could not complete game request")
	}
}

func gameMessage(record usecase.GameRecord) (*gamev1.Game, error) {
	encoded, err := json.Marshal(record.State.View())
	if err != nil {
		return nil, apiError(err)
	}
	state := &structpb.Struct{}
	if err := state.UnmarshalJSON(encoded); err != nil {
		return nil, apiError(err)
	}
	return &gamev1.Game{Id: record.ID, Number: int32(record.Number), Revision: int32(record.Revision), State: state}, nil
}
