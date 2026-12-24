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
	case *v.AuthenticateRequest, *v.ReadBroadcastRequest, *v.GetDirectoryRequest:
		return next(ctx, req)
	}
	p, err := s.access.Current(ctx, session(ctx))
	if err != nil {
		return nil, apiError(err)
	}
	ctx = usecase.WithPermissions(ctx, p)
	switch req.(type) {
	case *v.TournamentRequest, *v.ListGamesRequest:
		return next(ctx, req)
	}
	if _, ok := req.(*v.GetAccountRequest); ok {
		return next(ctx, req)
	}
	denied := apiError(usecase.ErrGameForbidden)
	if p.ID == "" {
		return nil, denied
	}
	allowed := false
	switch q := req.(type) {
	case *v.AdminRequest:
		allowed = p.Admin
	case *v.DeleteClubRequest:
		allowed = p.Clubs[q.Id]
	case *v.DeleteEventRequest:
		allowed = p.CanOrganize(q.Id)
	case *v.SaveClubRequest:
		allowed = q.Id == "" || p.Clubs[q.Id]
	case *v.SavePlayerRequest:
		allowed = p.CanManagePlayer(q.Id, q.ClubId)
	case *v.CreateEventRequest:
		if q.Id != "" {
			allowed = p.CanOrganize(q.Id)
		} else {
			allowed = p.Clubs[q.ClubId] || (q.Kind == "ratings" && p.ClubJudge[q.ClubId])
		}
	case *v.PublishRoundRequest:
		allowed = p.CanOrganize(q.EventId)
	case *v.CreateGameRequest:
		allowed = p.Judge[q.EventId]
	case *v.GetGameRequest:
		allowed = p.Admin || s.access.CanPlay(ctx, q.Id)
	case *v.ApplyGameCommandRequest:
		allowed = p.Admin || s.access.CanPlay(ctx, q.Id)
	case *v.DeleteGameRequest:
		allowed = p.Admin || s.access.CanPlay(ctx, q.Id)
	case *v.UploadImageRequest, *v.ManageAccessRequest, *v.StudioRequest:
		allowed = true // checked against the requested object in Access
	}
	if !allowed {
		return nil, denied
	}
	return next(ctx, req)
}
