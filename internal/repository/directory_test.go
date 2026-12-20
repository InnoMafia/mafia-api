package repository

import (
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/InnoMafia/mafia-api/internal/usecase"
	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This test only creates tables in a fresh schema on the explicit test DB.
func TestDirectoryPostgres(t *testing.T) {
	url := os.Getenv("MAFIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MAFIA_TEST_DATABASE_URL to test with PostgreSQL")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	schema := "directory_" + strings.ToLower(rand.Text())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer pool.Close()
	db := &Database{pool: pool}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer pool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	must(db.EnsureGamesSchema(ctx))
	must(db.EnsureWorkspace(ctx, "one"))
	must(db.EnsureWorkspace(ctx, "two"))
	g := usecase.NewGames(db)
	actor := usecase.GameActor{Memberships: map[string][]string{"one": {"judge"}, "two": {"judge"}}}
	_, err = g.SaveClub(ctx, actor, "one", usecase.Club{Alias: "test", Name: "Club"})
	must(err)
	_, err = g.SavePlayer(ctx, actor, "one", usecase.Profile{Alias: "Test", Name: "Player", ClubID: "one"})
	must(err)
	_, err = g.SavePlayer(ctx, actor, "one", usecase.Profile{Alias: "@TEST", Name: "Player"})
	if !errors.Is(err, usecase.ErrAlias) {
		t.Fatalf("expected alias conflict, got %v", err)
	}
	d, err := g.Directory(ctx, actor, "one")
	must(err)
	pid := d.Players[0].ID
	if _, err := g.SavePlayer(ctx, actor, "two", d.Players[0]); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("foreign profile editable")
	}
	if _, err := g.CreateInEvent(ctx, actor, "two", false, false, d.Events[0].ID); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("foreign event accepted")
	}
	game, err := g.Create(ctx, actor, "one", false, false)
	must(err)
	seat := 1
	game, err = g.Apply(ctx, actor, "one", game.ID, game.Revision, judge.Command{Type: "rename", ID: &seat, ProfileID: pid, Name: "fake"})
	must(err)
	if game.State.Players[0].Name != "Player" {
		t.Fatal("untrusted display name stored")
	}
	winner := "civilian"
	_, err = g.Apply(ctx, actor, "one", game.ID, game.Revision, judge.Command{Type: "outcome", TextValue: &winner})
	must(err)
	d, err = g.Directory(ctx, actor, "one")
	must(err)
	if d.Players[0].Stats.Wins != 1 || len(d.Events[0].Standings) != 1 {
		t.Fatal("missing result")
	}
	must(g.Delete(ctx, actor, "one", game.ID))
	d, err = g.Directory(ctx, actor, "one")
	must(err)
	if d.Players[0].Stats.Games != 0 || len(d.Events[0].Standings) != 0 {
		t.Fatal("deleted game counted")
	}
}
