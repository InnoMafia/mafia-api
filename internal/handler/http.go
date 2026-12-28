package handler

import (
	"context"
	"io"
	"net/http"

	"github.com/InnoMafia/mafia-api"
	gamev1 "github.com/InnoMafia/mafia-api/gen/go/mafia/game/v1"
	platformv1 "github.com/InnoMafia/mafia-api/gen/go/mafia/platform/v1"
	"github.com/InnoMafia/mafia-api/internal/handler/platform"
	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/swaggest/swgui/v5emb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func New(ctx context.Context, rpc *grpc.Server, conn *grpc.ClientConn, getServiceStatus *usecase.GetServiceStatus, games gamev1.GameServiceServer) (http.Handler, error) {
	platformv1.RegisterPlatformServiceServer(rpc, platform.New(getServiceStatus))

	gateway := runtime.NewServeMux(runtime.WithMetadata(func(ctx context.Context, r *http.Request) metadata.MD {
		if c, err := r.Cookie("inno_session"); err == nil {
			return metadata.Pairs("inno-session", c.Value)
		}
		return nil
	}), runtime.WithOutgoingHeaderMatcher(func(key string) (string, bool) { return "Set-Cookie", key == "inno-cookie" }))
	if err := platformv1.RegisterPlatformServiceHandler(ctx, gateway, conn); err != nil {
		return nil, err
	}
	if games != nil {
		gamev1.RegisterGameServiceServer(rpc, games)
		if err := gamev1.RegisterGameServiceHandler(ctx, gateway, conn); err != nil {
			return nil, err
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if !getServiceStatus.Execute(r.Context()) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	const openAPIPath = "/api/openapi.json"
	mux.HandleFunc("GET "+openAPIPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, mafiaapi.OpenAPI())
	})
	const docsPath = "/api/docs/"
	mux.Handle("GET "+docsPath, v5emb.New("InnoMafia API", openAPIPath, docsPath))
	const gamesOpenAPIPath = "/api/games-openapi.json"
	mux.HandleFunc("GET "+gamesOpenAPIPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, mafiaapi.GamesOpenAPI())
	})
	if files, ok := games.(interface {
		Image(http.ResponseWriter, *http.Request)
	}); ok {
		mux.HandleFunc("GET /api/v1/images/{version}", files.Image)
	}
	if feeds, ok := games.(interface {
		BroadcastSocket(http.ResponseWriter, *http.Request)
	}); ok {
		mux.HandleFunc("GET /api/v1/broadcast/live", feeds.BroadcastSocket)
	}
	mux.Handle("/api/", http.MaxBytesHandler(gateway, 3<<20))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	}), nil
}
