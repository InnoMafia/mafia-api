package repository

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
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
	g := usecase.NewGames(db)
	actor := usecase.GameActor{Memberships: map[string][]string{"one": {"judge"}, "two": {"judge"}}}
	empty, err := g.Directory(ctx, actor, "one")
	must(err)
	if len(empty.Clubs)+len(empty.Players)+len(empty.Events) != 0 {
		t.Fatal("fresh workspace must be empty")
	}
	_, err = g.SaveClub(ctx, actor, "one", usecase.Club{Alias: "test", Name: "Club"})
	must(err)
	initial, err := g.Directory(ctx, actor, "one")
	must(err)
	clubID := initial.Clubs[0].ID
	rating, err := g.CreateEvent(ctx, actor, "one", usecase.Event{ClubID: clubID, Name: "Rating", Kind: "ratings", Method: "sum"})
	must(err)
	_, err = g.SavePlayer(ctx, actor, "one", usecase.Profile{Alias: "Test", Name: "Player", ClubID: clubID})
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
	if _, err = g.CreateInEvent(ctx, actor, "one", false, false, ""); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("accepted game without event")
	}
	game, err := g.CreateInEvent(ctx, actor, "one", false, false, rating)
	must(err)
	seat := 1
	game, err = g.Apply(ctx, actor, "one", game.ID, game.Revision, judge.Command{Type: "rename", ID: &seat, ProfileID: pid, Name: "fake"})
	must(err)
	if game.State.Players[0].Name != "Player" {
		t.Fatal("untrusted display name stored")
	}
	must(db.EnsureGamesSchema(ctx))
	afterRestart, err := g.Directory(ctx, actor, "one")
	must(err)
	if len(afterRestart.Clubs) != 1 || len(afterRestart.Events) != 1 {
		t.Fatal("restart seeded extra data")
	}
	second, err := g.CreateInEvent(ctx, actor, "one", false, false, rating)
	must(err)
	second, err = g.Apply(ctx, actor, "one", second.ID, second.Revision, judge.Command{Type: "copySeating"})
	must(err)
	if second.State.Players[0].ProfileID != pid {
		t.Fatal("did not copy profile")
	}
	winner := "civilian"
	_, err = g.Apply(ctx, actor, "one", game.ID, game.Revision, judge.Command{Type: "outcome", TextValue: &winner})
	must(err)
	d, err = g.Directory(ctx, actor, "one")
	must(err)
	if d.Players[0].Stats.Wins != 1 || len(d.Events[0].Standings) != 1 {
		t.Fatal("missing result")
	}
	profile := d.Players[0]
	profile.Alias = "fresh"
	_, err = g.SavePlayer(ctx, actor, "one", profile)
	must(err)
	profile.City = "City"
	_, err = g.SavePlayer(ctx, actor, "one", profile)
	must(err)
	profile.Alias = "second"
	profile.AdminOverride = true
	if _, err = g.SavePlayer(ctx, actor, "one", profile); !errors.Is(err, usecase.ErrAliasCooldown) {
		t.Fatalf("bypassed cooldown: %v", err)
	}
	admin := usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{Admin: true}})
	_, err = g.SavePlayer(admin, actor, "one", profile)
	must(err)
	club := d.Clubs[0]
	club.Alias = "club2"
	_, err = g.SaveClub(ctx, actor, "one", club)
	must(err)
	club.Alias = "club3"
	if _, err = g.SaveClub(ctx, actor, "one", club); !errors.Is(err, usecase.ErrAliasCooldown) {
		t.Fatalf("club cooldown: %v", err)
	}
	event := d.Events[0]
	event.Name = "Edited"
	event.Method = "average"
	saved, err := g.CreateEvent(ctx, actor, "one", event)
	must(err)
	if saved != rating {
		t.Fatal("edit changed event ID")
	}
	updated, err := g.Directory(ctx, actor, "one")
	must(err)
	if len(updated.Events) != 1 || updated.Events[0].Name != event.Name || len(updated.Events[0].Standings) != 1 {
		t.Fatal("editing lost results")
	}
	applicant, err := db.Register(ctx, "one", "member@example.test", "member", "Member", []byte("salt"), []byte("digest"), false)
	must(err)
	access := usecase.NewAccess(db, "one", "")
	member := usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: applicant}})
	change := usecase.Change{Scope: "club", Target: clubID, Action: "apply"}
	must(access.Change(member, change))
	change.Action = "withdraw"
	change.Player = pid
	must(access.Change(member, change))
	permissions, err := db.Permissions(ctx, "one", usecase.Identity{ID: applicant})
	must(err)
	if len(permissions.Entries) != 0 {
		t.Fatal("withdraw did not remove own pending application")
	}
	change.Action = "apply"
	must(access.Change(member, change))
	must(g.Delete(ctx, actor, "one", game.ID))
	d, err = g.Directory(ctx, actor, "one")
	must(err)
	if d.Players[0].Stats.Games != 0 || len(d.Events[0].Standings) != 0 {
		t.Fatal("deleted game counted")
	}

	adminID, err := db.Register(ctx, "one", "admin@example.test", "testadmin", "Admin", []byte("salt"), []byte("digest"), true)
	must(err)
	admin = usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: adminID, Admin: true}})
	if _, err := access.Admin(member, usecase.AdminCommand{Action: "list"}); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("member saw private data")
	}
	run := func(action, target, value string) {
		t.Helper()
		_, err := access.Admin(admin, usecase.AdminCommand{Action: action, Target: target, Value: value})
		must(err)
	}
	run("promote", applicant, "")
	run("demote", applicant, "")
	run("transfer", clubID, applicant)
	run("restoreGame", game.ID, "")
	run("merge", pid, applicant)
	must(db.DeleteEntry(admin, "one", "club", clubID, usecase.Rights(admin).Identity))
	hidden, err := g.Directory(ctx, actor, "one")
	must(err)
	if len(hidden.Clubs) != 0 || len(hidden.Events) != 0 {
		t.Fatal("archived resources visible")
	}
	run("restoreClub", clubID, "")
	restored, err := g.Directory(ctx, actor, "one")
	must(err)
	if len(restored.Events) != 1 || len(restored.Events[0].Standings) != 1 || restored.Events[0].Standings[0].PlayerID != applicant || restored.Clubs[0].OwnerID != applicant {
		t.Fatal("restoration lost results or ownership")
	}
	staffID, err := db.Register(ctx, "one", "staff@example.test", "staff", "Staff", []byte("salt"), []byte("digest"), false)
	must(err)
	candidateID, err := db.Register(ctx, "one", "candidate@example.test", "candidate", "Candidate", []byte("salt"), []byte("digest"), false)
	must(err)
	as := func(id string) context.Context {
		permissions, err := db.Permissions(ctx, "one", usecase.Identity{ID: id})
		must(err)
		return usecase.WithPermissions(ctx, permissions)
	}
	tournament, err := g.CreateEvent(ctx, actor, "one", usecase.Event{ClubID: clubID, Name: "Cup", Kind: "tournaments", Method: "sum"})
	must(err)
	if err := access.Change(as(candidateID), usecase.Change{Scope: "rating", Target: rating, Action: "apply"}); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("rating accepted application")
	}
	for _, target := range []struct{ scope, id string }{{"club", clubID}, {"rating", rating}, {"tournament", tournament}} {
		grant := usecase.Change{Scope: target.scope, Target: target.id, Action: "grant", Player: applicant, Role: "judge"}
		if err := access.Change(as(applicant), grant); !errors.Is(err, usecase.ErrGameForbidden) {
			t.Fatal("owner assigned self")
		}
	}
	ratingGrant := usecase.Change{Scope: "rating", Target: rating, Player: staffID, Role: "judge", Action: "grant"}
	must(access.Change(as(applicant), ratingGrant))
	if !usecase.Rights(as(staffID)).Judge[rating] {
		t.Fatal("rating admin lost game permissions")
	}
	ratingGrant.Action = "revoke"
	must(access.Change(as(applicant), ratingGrant))
	for _, action := range []string{"apply", "withdraw", "accept", "reject"} {
		if err := access.Change(as(applicant), usecase.Change{Scope: "tournament", Target: tournament, Action: action, Player: candidateID}); !errors.Is(err, usecase.ErrEntry) {
			t.Fatal("tournament application action allowed", action, err)
		}
	}
	tournamentGrant := usecase.Change{Scope: "tournament", Target: tournament, Action: "grant", Player: staffID, Role: "organizer"}
	must(access.Change(as(applicant), tournamentGrant))
	if !usecase.Rights(as(staffID)).CanOrganize(tournament) {
		t.Fatal("organizer cannot select participants")
	}
	_, err = pool.Exec(ctx, "UPDATE players SET club_id=$1 WHERE id=$2", clubID, staffID)
	must(err)
	application := usecase.Change{Scope: "club", Target: clubID, Action: "apply"}
	must(access.Change(as(candidateID), application))
	application.Action = "accept"
	application.Player = candidateID
	if err = access.Change(as(staffID), application); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("unassigned reviewer", "club", err)
	}
	grant := usecase.Change{Scope: "club", Target: clubID, Player: staffID, Role: "judge", Action: "grant"}
	must(access.Change(as(applicant), grant))
	staff := as(staffID)
	rights := usecase.Rights(staff)
	if rights.Admin || rights.Clubs[clubID] || rights.Manage[clubID] || !rights.CanReviewClub(clubID) {
		t.Fatal("incorrect admin scope", "club")
	}
	if err = access.Change(staff, grant); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("delegated ownership")
	}
	must(access.Change(staff, application))
	grant.Action = "revoke"
	must(access.Change(as(applicant), grant))
	if usecase.Rights(as(staffID)).CanReviewClub(clubID) {
		t.Fatal("role not revoked")
	}

	t.Run("Tournament", func(t *testing.T) {
		tournamentGrant.Action = "revoke"
		must(access.Change(as(applicant), tournamentGrant))
		tournamentGrant.Role = "judge"
		tournamentGrant.Action = "grant"
		must(access.Change(as(applicant), tournamentGrant))
		if err := access.Change(as(staffID), tournamentGrant); !errors.Is(err, usecase.ErrGameForbidden) {
			t.Fatal("admin assigned admin")
		}
		var v usecase.TournamentView
		call := func(who, action string, in usecase.TournamentInput) {
			t.Helper()
			var err error
			v, err = access.Tournament(as(who), tournament, action, v.Version, in)
			if err != nil {
				t.Fatal(action, err)
			}
		}
		empty := usecase.TournamentInput{}
		for _, action := range []string{"members", "stages", "create", "seat", "judges", "clear", "finish"} {
			if _, err := access.Tournament(as(candidateID), tournament, action, 0, empty); !errors.Is(err, usecase.ErrGameForbidden) {
				t.Fatal("unprivileged", action, err)
			}
		}
		var in usecase.TournamentInput
		in.Settings = usecase.TournamentSettings{Hidden: true, Days: 1, Teams: true}
		call(applicant, "settings", in)
		for i := range 20 {
			var id string
			must(pool.QueryRow(ctx, "INSERT INTO players(workspace,name,alias) VALUES('one',$1,$1) RETURNING id", fmt.Sprintf("demo%02d", i)).Scan(&id))
			in.Members = append(in.Members, usecase.Participant{ID: id, Confirmed: true, Paid: true, Team: fmt.Sprint(i % 2)})
		}
		call(staffID, "members", in)
		in.Stages = []usecase.Stage{{Name: "Round", Count: 20, Rounds: 2, Factor: 2}}
		call(staffID, "stages", in)
		in.Judges = map[string]int{candidateID: 1}
		call(staffID, "judges", in)
		in.Pairs = []usecase.Pair{{A: in.Members[0].ID, B: in.Members[1].ID}}
		call(staffID, "pairs", in)
		call(staffID, "create", empty)
		call(staffID, "seat", empty)
		if len(v.Fixtures) != 4 {
			t.Fatal("fixtures")
		}
		for _, f := range v.Fixtures {
			if len(f.Players) != 10 || access.CanPlay(as(candidateID), f.ID) != (f.Table == 1) {
				t.Fatal("table permission")
			}
			if slices.Contains(f.Players, in.Members[0].ID) && slices.Contains(f.Players, in.Members[1].ID) {
				t.Fatal("blocked pair")
			}
		}
		pub, err := access.Tournament(ctx, tournament, "read", 0, empty)
		must(err)
		if pub.Members[0].Paid || len(pub.Results) > 0 || len(pub.Pairs) > 0 {
			t.Fatal("private fields")
		}
		for _, f := range v.Fixtures {
			game, err := db.GetGame(ctx, "one", f.ID)
			must(err)
			winner := "draw"
			_, err = g.Apply(ctx, actor, "one", f.ID, game.Revision, judge.Command{Type: "outcome", TextValue: &winner})
			must(err)
		}
		call(staffID, "finish", empty)
		if !v.Closed || len(v.Results) != 20 || len(v.TeamResults) != 2 {
			t.Fatal("final results")
		}
		if _, err := access.Tournament(as(staffID), tournament, "clear", v.Version, empty); err == nil {
			t.Fatal("closed changes")
		}
		list, err := db.ListGames(ctx, "one")
		must(err)
		for _, game := range list {
			if game.State.EventID == tournament {
				t.Fatal("hidden game")
			}
		}
		call(applicant, "visibility", empty)
		visible, err := g.Directory(ctx, actor, "one")
		must(err)
		for _, event := range visible.Events {
			if event.ID == tournament && len(event.Standings) != 20 {
				t.Fatal("missing standings")
			}
		}
	})
}
