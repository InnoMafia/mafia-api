package game

import (
	"context"
	v "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"net/http"
	"os"
)

func (s *Service) Authenticate(ctx context.Context, q *v.AuthenticateRequest) (*v.AuthenticateResponse, error) {
	token, err := s.access.Authenticate(ctx, q.Action, q.Email, q.Alias, q.Password, q.Name, q.Setup, session(ctx))
	if err != nil {
		return nil, apiError(err)
	}
	if q.Action == "email" {
		return &v.AuthenticateResponse{}, nil
	}
	cookie := http.Cookie{Name: "inno_session", Value: token, Path: "/api/", MaxAge: 604800, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: os.Getenv("MAFIA_SECURE_COOKIES") == "true"}
	if token == "" {
		cookie.MaxAge = -1
	}
	if err = grpc.SetHeader(ctx, metadata.Pairs("inno-cookie", cookie.String())); err != nil {
		return nil, apiError(err)
	}
	return &v.AuthenticateResponse{}, nil
}
