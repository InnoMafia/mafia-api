package game

import (
	"context"
	"encoding/json"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/structpb"
	"net/http"
	"strings"
)

func session(ctx context.Context) string {
	values := metadata.ValueFromIncomingContext(ctx, "inno-session")
	if len(values) == 1 {
		return values[0]
	}
	return ""
}
func dataMessage(value any) (*structpb.Struct, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return nil, apiError(err)
	}
	out := &structpb.Struct{}
	if err = out.UnmarshalJSON(b); err != nil {
		return nil, apiError(err)
	}
	return out, nil
}
func (s *Service) Image(w http.ResponseWriter, r *http.Request) {
	data, err := s.access.Media(r.Context(), r.PathValue("version"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public,max-age=3600")
	w.Write(data)
}

// Both native gRPC and the HTTP gateway enter here. Unknown game methods fail closed.
func (s *Service) Authorize(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	if !strings.HasPrefix(info.FullMethod, "/mafia.game.v1.GameService/") {
		return next(ctx, req)
	}
	switch req.(type) {
	case *v.AuthenticateRequest, *v.ReadBroadcastRequest, *v.GetDirectoryRequest, *v.ListNewsRequest:
		return next(ctx, req)
	}
	_, account := req.(*v.GetAccountRequest)
	p, err := s.access.Current(ctx, session(ctx), account)
	if err != nil {
		return nil, apiError(err)
	}
	ctx = usecase.WithPermissions(ctx, p)
	switch req.(type) {
	case *v.TournamentRequest:
		out, err := next(ctx, req)
		if q := req.(*v.TournamentRequest); err == nil && q.Action != "read" {
			s.feeds.notify(q.EventId)
		}
		return out, err
	case *v.GetAccountRequest, *v.ListGamesRequest:
		return next(ctx, req)
	}
	denied := apiError(usecase.ErrGameForbidden)
	if p.ID == "" {
		return nil, denied
	}
	allowed := false
	switch q := req.(type) {
	case *v.ManageNewsRequest:
		allowed = p.Admin
	case *v.AdminRequest:
		allowed = true // per-action checks in Access.Admin
	case *v.GetPlayerShopRequest, *v.SelectProfileItemRequest:
		allowed = true // Always scoped to the authenticated player.
	case *v.SelectClubStyleRequest:
		allowed = q.Id != "" && p.ClubID == q.Id && p.Clubs[q.Id]
	case *v.GetClubTreasuryRequest:
		allowed = q.Id != "" && p.ClubID == q.Id
	case *v.DeleteClubRequest:
		allowed = p.Clubs[q.Id]
	case *v.DeleteEventRequest:
		allowed = p.Event(q.Id, "delete")
	case *v.SaveClubRequest:
		allowed = q.Id == "" || p.Club(q.Id, "settings")
	case *v.SavePlayerRequest:
		allowed = p.CanManagePlayer(q.Id, q.ClubId)
	case *v.CreateEventRequest:
		if q.Id != "" {
			allowed = p.Event(q.Id, "settings")
		} else {
			allowed = q.Kind == "ratings" && p.Club(q.ClubId, "rating.create") || q.Kind == "tournaments" && p.Club(q.ClubId, "tournament.create")
		}
	case *v.SetRatingStatusRequest:
		allowed = p.Event(q.EventId, "finish")
	case *v.PublishRoundRequest:
		allowed = p.Event(q.EventId, "generate")
	case *v.CreateGameRequest:
		allowed = p.Event(q.EventId, "play")
	case *v.GetGameRequest:
		allowed = p.Admin || s.access.CanPlay(ctx, q.Id)
	case *v.ApplyGameCommandRequest:
		allowed = p.Admin || s.access.CanPlay(ctx, q.Id)
	case *v.DeleteGameRequest:
		game, err := s.games.Get(ctx, s.actor, s.club, q.Id)
		allowed = err == nil && game.State.Outcome == nil && s.access.CanPlay(ctx, q.Id)
	case *v.SyncSpeechClockRequest, *v.UploadImageRequest, *v.ManageAccessRequest, *v.StudioRequest:
		allowed = true // checked against the requested object in Access
	}
	if !allowed {
		return nil, denied
	}
	out, err := next(ctx, req)
	if err == nil {
		switch cmd := req.(type) {
		case *v.StudioRequest:
			if cmd.Action == "read" || cmd.Action == "preview" {
				return out, nil
			}
			s.feeds.notify(cmd.EventId)
		case *v.ApplyGameCommandRequest:
			if updated, ok := out.(*v.ApplyGameCommandResponse); ok {
				s.feeds.notify(updated.GetGame().GetState().GetFields()["eventId"].GetStringValue())
			}
		case *v.SyncSpeechClockRequest, *v.ManageAccessRequest, *v.UploadImageRequest, *v.DeleteEventRequest, *v.DeleteClubRequest:
			s.feeds.notify("")
		}
	}
	return out, err
}
