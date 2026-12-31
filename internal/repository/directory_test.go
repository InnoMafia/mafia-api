package repository

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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
	creator, err := db.Register(ctx, "one", "creator@example.test", "test", "Player", []byte("salt"), []byte("digest"), false)
	must(err)
	creatorCtx := usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: creator}})
	_, err = g.SaveClub(creatorCtx, actor, "one", usecase.Club{Alias: "test", Name: "Club"})
	must(err)
	initial, err := g.Directory(ctx, actor, "one")
	must(err)
	clubID := initial.Clubs[0].ID
	t.Run("simultaneous purchases", func(t *testing.T) {
		owner := usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: creator, ClubID: clubID}, Clubs: map[string]bool{clubID: true}})
		buy := func(key string, price int) error {
			return g.SelectClubStyle(owner, actor, "one", clubID, usecase.StyleSelection{Key: key, ConfirmedPrice: price})
		}
		if err := buy("amethyst", 500); !errors.Is(err, usecase.ErrStyleFunds) {
			t.Fatal(err)
		}
		if err := g.SelectClubStyle(owner, actor, "two", clubID, usecase.StyleSelection{Key: "none"}); !errors.Is(err, usecase.ErrGameForbidden) {
			t.Fatal(err)
		}
		_, err := pool.Exec(ctx, "UPDATE activity_log SET happened=now()-interval '13 months' WHERE entity='clubs' AND target=$1 AND operation='INSERT'", clubID)
		if err != nil {
			t.Fatal(err)
		}
		replies := make(chan error, 2)
		for range 2 {
			go func() { replies <- buy("amethyst", 500) }()
		}
		for range 2 {
			if err := <-replies; err != nil {
				t.Fatal(err)
			}
		}
		if err := buy("moonlight", 1000); !errors.Is(err, usecase.ErrStyleFunds) {
			t.Fatal(err)
		}
		if err := buy("none", 0); err != nil {
			t.Fatal(err)
		}
		if err := buy("amethyst", 0); err != nil {
			t.Fatal(err)
		}
		funds, err := g.ClubTreasury(owner, actor, "one", clubID)
		if err != nil || funds.Balance != 500 || funds.Spent != 500 {
			t.Fatal(funds, err)
		}
		saved, err := g.Directory(ctx, actor, "one")
		if err != nil || saved.Clubs[0].ClubStyle != "amethyst" {
			t.Fatal(saved.Clubs, err)
		}
		if err := buy("none", 0); err != nil {
			t.Fatal(err)
		}
	})

	rating, err := g.CreateEvent(ctx, actor, "one", usecase.Event{ClubID: clubID, Name: "Rating", Kind: "ratings", Method: "sum"})
	must(err)
	if initial.Clubs[0].OwnerID != creator || initial.Players[0].ClubID != clubID {
		t.Fatal("creator missing from club")
	}
	if _, err = g.SaveClub(creatorCtx, actor, "one", usecase.Club{Alias: "extra", Name: "Extra"}); !errors.Is(err, usecase.ErrClubMembership) {
		t.Fatalf("second club: %v", err)
	}
	if err = db.LeaveClub(ctx, "one", clubID, creator, ""); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("owner left without successor")
	}
	_, err = g.SavePlayer(ctx, actor, "one", usecase.Profile{Alias: "@TEST", Name: "Player"})
	if !errors.Is(err, usecase.ErrAlias) {
		t.Fatalf("expected alias conflict, got %v", err)
	}
	d, err := g.Directory(ctx, actor, "one")
	must(err)
	pid := d.Players[0].ID
	t.Run("profile appearance", func(t *testing.T) {
		p := d.Players[0]
		look := usecase.ProfileAppearance{Frame: "carat", Background: "north", NicknameColor: "ice"}
		p.Appearance = &look
		if _, err := g.SavePlayer(ctx, actor, "one", p); !errors.Is(err, usecase.ErrGameForbidden) {
			t.Fatalf("foreign appearance: %v", err)
		}
		for _, invalid := range []usecase.ProfileAppearance{{Frame: "bad", Background: "north", NicknameColor: "ice"}, {Frame: "ice", Background: "url(bad)", NicknameColor: "white"}, {Frame: "none", Background: "base", NicknameColor: "red"}} {
			p.Appearance = &invalid
			if _, err := g.SavePlayer(creatorCtx, actor, "one", p); !errors.Is(err, usecase.ErrEntry) {
				t.Fatalf("invalid appearance: %v", err)
			}
		}
		p.Appearance = &look
		if _, err := g.SavePlayer(creatorCtx, actor, "one", p); !errors.Is(err, usecase.ErrGameForbidden) {
			t.Fatal("unowned profile item", err)
		}
		_, err := pool.Exec(ctx, "INSERT INTO profile_purchases(player_id,category,item,price) VALUES($1,'frame','carat',30),($1,'background','north',50),($1,'nicknameColor','ice',10)", pid)
		must(err)
		if _, err := g.SavePlayer(creatorCtx, actor, "one", p); err != nil {
			t.Fatal(err)
		}
		p.Appearance = nil
		if _, err := g.SavePlayer(creatorCtx, actor, "one", p); err != nil {
			t.Fatal(err)
		}
		saved, err := g.Directory(ctx, actor, "one")
		if err != nil || !reflect.DeepEqual(saved.Players[0].Appearance, &look) {
			t.Fatalf("appearance lost: %v", err)
		}
		if _, err := pool.Exec(ctx, "UPDATE players SET appearance=NULL WHERE id=$1", pid); err != nil {
			t.Fatal(err)
		}
	})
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
	event := d.Events[0]
	event.CiEnabled = true
	_, err = g.CreateEvent(ctx, actor, "one", event)
	must(err)
	history, err := db.PlayerEventGames(ctx, "one", rating, pid)
	must(err)
	if len(history) != 1 || !history[0].CiEnabled || history[0].ID != game.ID {
		t.Fatal("missing player distance")
	}
	event.CiEnabled = false
	_, err = g.CreateEvent(ctx, actor, "one", event)
	must(err)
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
	event = d.Events[0]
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
	if err := g.Delete(ctx, actor, "one", game.ID); err == nil {
		t.Fatal("deleted a finished game")
	}
	// Simulate a game already in the trash before the archive migration.
	_, err = pool.Exec(ctx, "UPDATE games SET deleted_at=now() WHERE id=$1", game.ID)
	must(err)
	d, err = g.Directory(ctx, actor, "one")
	must(err)
	if d.Players[0].Stats.Games != 0 || len(d.Events[0].Standings) != 0 {
		t.Fatal("deleted game counted")
	}

	adminID, err := db.Register(ctx, "one", "admin@example.test", "testadmin", "Admin", []byte("salt"), []byte("digest"), true)
	must(err)
	admin = usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: adminID, Admin: true}})
	t.Run("site news", func(t *testing.T) { testNews(t, db, admin, member) })
	if _, err := access.Admin(member, usecase.AdminCommand{Action: "list"}); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("member saw private data")
	}
	run := func(action, target, value string) {
		t.Helper()
		_, err := access.Admin(admin, usecase.AdminCommand{Action: action, Target: target, Value: value})
		must(err)
	}
	detached := profile
	detached.ClubID = ""
	if _, err = g.SavePlayer(admin, actor, "one", detached); !errors.Is(err, usecase.ErrClubOwner) {
		t.Fatal("removed owner via profile")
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
	// An archived club must not reserve its URL or take it back on restore.
	replacement := usecase.Club{Alias: "@Club2", Name: "Replacement"}
	_, err = g.SaveClub(admin, actor, "one", replacement)
	must(err)
	if _, err := g.SaveClub(admin, actor, "one", replacement); !errors.Is(err, usecase.ErrAlias) {
		t.Fatalf("duplicate active alias: %v", err)
	}
	command := usecase.AdminCommand{Action: "restoreClub", Target: clubID}
	if _, err := access.Admin(admin, command); !errors.Is(err, usecase.ErrAlias) {
		t.Fatalf("restore took an occupied alias: %v", err)
	}
	var taken string
	var occupied string
	must(pool.QueryRow(ctx, "SELECT (data->'trash'->0->>'takenAlias') FROM ("+adminOverview+" AS data) AS overview", "one").Scan(&occupied))
	if occupied != "club2" {
		t.Fatal("alias conflict missing in trash")
	}
	must(pool.QueryRow(ctx, "SELECT id FROM active_clubs WHERE alias='club2'").Scan(&taken))
	if taken == clubID {
		t.Fatal("restoring club displaced its replacement")
	}
	command.Value = "bad alias"
	if _, err := access.Admin(admin, command); !errors.Is(err, usecase.ErrEntry) {
		t.Fatalf("invalid recovery alias: %v", err)
	}
	_, err = g.SaveClub(member, actor, "one", usecase.Club{Alias: "other", Name: "Other"})
	must(err)
	if _, err := access.Admin(admin, usecase.AdminCommand{Action: "transfer", Target: taken, Value: applicant}); !errors.Is(err, usecase.ErrClubMembership) {
		t.Fatalf("transferred club across memberships: %v", err)
	}
	if _, err := access.Admin(admin, usecase.AdminCommand{Action: "restoreClub", Target: clubID, Value: "@Reopened"}); !errors.Is(err, usecase.ErrClubMembership) {
		t.Fatalf("restored club across memberships: %v", err)
	}
	var other string
	must(pool.QueryRow(ctx, "SELECT id FROM active_clubs WHERE alias='other'").Scan(&other))
	must(db.DeleteEntry(admin, "one", "club", other, usecase.Rights(admin).Identity))
	run("restoreClub", clubID, "@Reopened")
	var alias string
	must(pool.QueryRow(ctx, "SELECT alias FROM active_clubs WHERE id=$1", clubID).Scan(&alias))
	if alias != "reopened" {
		t.Fatal("new alias not assigned on restore")
	}
	must(db.DeleteEntry(admin, "one", "club", taken, usecase.Rights(admin).Identity))
	must(db.DeleteEntry(admin, "one", "club", clubID, usecase.Rights(admin).Identity))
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
	if err := access.SetRatingStatus(as(candidateID), rating, "finish"); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("unprivileged rating finish", err)
	}
	if err := access.SetRatingStatus(as(applicant), tournament, "finish"); !errors.Is(err, usecase.ErrEntry) {
		t.Fatal("rating endpoint accepted tournament", err)
	}
	if err := access.SetRatingStatus(as(applicant), rating, "finish"); !errors.Is(err, usecase.ErrUnfinished) {
		t.Fatal("unfinished game ignored", err)
	}
	second, err = db.GetGame(ctx, "one", second.ID)
	must(err)
	second, err = g.Apply(ctx, actor, "one", second.ID, second.Revision, judge.Command{Type: "outcome", TextValue: &winner})
	must(err)
	must(access.SetRatingStatus(as(applicant), rating, "finish"))
	closedDir, err := g.Directory(ctx, actor, "one")
	must(err)
	ix := slices.IndexFunc(closedDir.Events, func(e usecase.Event) bool { return e.ID == rating })
	if ix < 0 || !closedDir.Events[ix].Closed || len(closedDir.Events[ix].Standings) == 0 {
		t.Fatal("rating not archived with standings")
	}
	if _, err := g.CreateInEvent(ctx, actor, "one", false, false, rating); err == nil {
		t.Fatal("created game in finished rating")
	}
	if _, err := g.Apply(ctx, actor, "one", second.ID, second.Revision, judge.Command{Type: "outcome", TextValue: &winner}); !errors.Is(err, usecase.ErrGameForbidden) {
		t.Fatal("edited game in finished rating", err)
	}
	if err := g.Delete(ctx, actor, "one", second.ID); err == nil {
		t.Fatal("deleted game in finished rating")
	}
	must(access.SetRatingStatus(as(applicant), rating, "reopen"))
	if _, err := g.CreateInEvent(ctx, actor, "one", false, false, rating); err != nil {
		t.Fatal("rating did not reopen", err)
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
	if usecase.Rights(as(staffID)).CanGrant(usecase.Grant{Scope: "tournament", Target: tournament, Player: candidateID, Permissions: []string{"annul"}}) {
		t.Fatal("legacy organizer delegated annulment")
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
		if len(v.Results) != 0 || len(v.TeamResults) != 0 || v.Frozen != nil {
			t.Fatal("judge saw frozen results")
		}
		if access.CanPlay(as(staffID), v.Fixtures[0].ID) {
			t.Fatal("judge could reopen frozen result")
		}
		hiddenGames, err := db.ListGames(as(staffID), "one")
		must(err)
		for _, game := range hiddenGames {
			if game.State.EventID == tournament {
				t.Fatal("judge received hidden game")
			}
		}
		call(applicant, "read", empty)
		finalDir, err := g.Directory(ctx, actor, "one")
		must(err)
		if !slices.ContainsFunc(finalDir.Events, func(e usecase.Event) bool { return e.ID == tournament && e.Closed }) {
			t.Fatal("closed tournament still active in directory")
		}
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
		call(applicant, "visibility", in)
		call(applicant, "reopen", empty)
		call(applicant, "read", empty)
		_, err = pool.Exec(ctx, "UPDATE games SET state=state-'outcome' WHERE event_id=$1", tournament)
		must(err)
		call(applicant, "read", empty)
		if v.Results[0].Games != 0 {
			t.Fatal("organizer cannot see latest results")
		}
		frozen, err := access.Tournament(ctx, tournament, "read", 0, empty)
		must(err)
		if len(frozen.Results) != 20 || frozen.Results[0].Games != 2 || len(frozen.TeamResults) != 2 || len(frozen.FrozenTotals) != 20 {
			t.Fatal("published standings changed during freeze")
		}
		call(applicant, "visibility", empty)
		published, err := access.Tournament(ctx, tournament, "read", 0, empty)
		must(err)
		if published.Results[0].Games != 0 || published.FrozenTotals != nil {
			t.Fatal("stale standings after thaw")
		}
	})

	t.Run("profile email and eligible successor", func(t *testing.T) {
		const w = "settings"
		a := usecase.NewAccess(db, w, "")
		const password = "example-pass-12345"
		token, err := a.Authenticate(ctx, "register", "owner@example.test", "leader", password, "Leader", "", "")
		must(err)
		current := func() usecase.Permissions {
			p, e := a.Current(ctx, token, true)
			must(e)
			return p
		}
		owner := current().ID
		if _, err = a.Authenticate(ctx, "email", "new@example.test", "", "incorrect-12345", "", "", token); !errors.Is(err, usecase.ErrLogin) {
			t.Fatal("email changed without current password")
		}
		if _, err = a.Authenticate(ctx, "email", "new@example.test", "", password, "", "", ""); !errors.Is(err, usecase.ErrLogin) {
			t.Fatal("email changed without session")
		}
		_, err = a.Authenticate(ctx, "email", "new@example.test", "", password, "", "", token)
		must(err)
		if current().Email != "new@example.test" || current().ID != owner {
			t.Fatal("email not updated")
		}
		actor := usecase.GameActor{Memberships: map[string][]string{w: {"judge"}}}
		_, err = g.SaveClub(usecase.WithPermissions(ctx, current()), actor, w, usecase.Club{Alias: "settings", Name: "Club"})
		must(err)
		cid := current().ClubID
		successor, err := db.Register(ctx, w, "nextowner@example.test", "nextowner", "Member", []byte("salt"), []byte("digest"), false)
		must(err)
		leave := func(id string) error {
			return a.Change(usecase.WithPermissions(ctx, current()), usecase.Change{Scope: "club", Target: cid, Action: "leave", Player: id})
		}
		for _, id := range []string{"", owner, successor} {
			if leave(id) == nil {
				t.Fatal("ineligible transfer")
			}
		}
		_, err = pool.Exec(ctx, "UPDATE players SET club_id=$1 WHERE id=$2", cid, successor)
		must(err)
		_, err = pool.Exec(ctx, "UPDATE accounts SET blocked=true WHERE player_id=$1", successor)
		must(err)
		if slices.Contains(current().Registered, successor) || leave(successor) == nil || !current().Clubs[cid] {
			t.Fatal("blocked successor or lost club")
		}
		_, err = pool.Exec(ctx, "UPDATE accounts SET blocked=false WHERE player_id=$1", successor)
		must(err)
		must(leave(successor))
		next, err := db.Permissions(ctx, w, usecase.Identity{ID: successor})
		must(err)
		if !next.Clubs[cid] || current().ClubID != "" || current().Clubs[cid] {
			t.Fatal("transfer incomplete")
		}
	})
	t.Run("scoped permissions and retained history", func(t *testing.T) {
		const w = "roles"
		actor := usecase.GameActor{Memberships: map[string][]string{w: {"judge"}}}
		a := usecase.NewAccess(db, w, "")
		person := func(name string) string {
			id, e := db.Register(ctx, w, name+"@example.test", name, name, []byte("salt"), []byte("digest"), name == "root")
			must(e)
			return id
		}
		root, owner, mod, other, guest := person("root"), person("owner"), person("moderator"), person("other"), person("guest")
		as := func(id string) context.Context {
			p, e := db.Permissions(ctx, w, usecase.Identity{ID: id, Admin: id == root})
			must(e)
			return usecase.WithPermissions(ctx, p)
		}
		club := func(id, name string) string {
			_, e := g.SaveClub(as(id), actor, w, usecase.Club{Alias: name, Name: name})
			must(e)
			var target string
			must(pool.QueryRow(ctx, "SELECT id FROM clubs WHERE workspace=$1 AND alias=$2", w, name).Scan(&target))
			return target
		}
		cid, foreign := club(owner, "localclub"), club(other, "awayclub")
		event := func(club, kind string) string {
			id, e := g.CreateEvent(ctx, actor, w, usecase.Event{Name: "Winter", Kind: kind, Method: "sum", ClubID: club})
			must(e)
			return id
		}
		r1, r2, cup := event(cid, "ratings"), event(foreign, "ratings"), event(cid, "tournaments")
		_, err := pool.Exec(ctx, "UPDATE players SET club_id=$1 WHERE id=ANY($2::text[])", cid, []string{mod, guest})
		must(err)
		deny := func(err error) {
			t.Helper()
			if !errors.Is(err, usecase.ErrGameForbidden) {
				t.Fatalf("expected forbidden, got %v", err)
			}
		}
		req := usecase.Grant{Scope: "club", Target: cid, Label: "Judge", Player: mod, Permissions: []string{"staff", "play", "own", "log", "rating.finish"}}
		assign := func(id string, r usecase.Grant) error { _, err := a.Configure(as(id), "assign", r); return err }
		deny(assign(other, req))
		must(assign(owner, req))
		p := usecase.Rights(as(mod))
		if !p.Event(r1, "play") || !p.Event(cup, "own") || !p.Event(r1, "finish") || p.Event(cup, "finish") || p.Event(r2, "play") || p.Event(r1, "settings") || p.CanReviewClub(cid) {
			t.Fatal("rights escaped their scope")
		}
		if !p.GameAllowed(r1, 0, true, mod) || p.GameAllowed(r1, 0, true, other) {
			t.Fatal("game ownership")
		}
		deny(assign(mod, req))
		bad := req
		bad.Player = owner
		deny(assign(mod, bad))
		bad.Player = guest
		bad.Permissions = []string{"review"}
		deny(assign(mod, bad))
		bad.Permissions = []string{"play"}
		must(assign(mod, bad))
		t.Run("only tournament broadcasts", func(t *testing.T) {
			for _, user := range []string{owner, root} {
				if _, err := a.Studio(as(user), r1, "read", "", "", usecase.StudioOptions{}); !errors.Is(err, usecase.ErrGameForbidden) {
					t.Fatal("rating studio", err)
				}
				if err := a.Upload(as(user), "sponsor1", r1, nil); !errors.Is(err, usecase.ErrGameForbidden) {
					t.Fatal("rating sponsors", err)
				}
				if !usecase.Rights(as(user)).Event(cup, "broadcast") {
					t.Fatal("lost tournament operator")
				}
			}
			if err := assign(owner, usecase.Grant{Scope: "rating", Target: r1, Label: "Operator", Player: guest, Permissions: []string{"broadcast"}}); !errors.Is(err, usecase.ErrEntry) {
				t.Fatal("rating grant", err)
			}
			if _, err := db.Channel(ctx, w, r1, "read", "", "", usecase.StudioOptions{}); !errors.Is(err, usecase.ErrGameNotFound) {
				t.Fatal("created rating channel", err)
			}
			if _, err := pool.Exec(ctx, "INSERT INTO channels(event_id,token) VALUES($1,'legacy-rating-token')", r1); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Broadcast(ctx, "legacy-rating-token"); !errors.Is(err, usecase.ErrGameNotFound) {
				t.Fatal("old rating link", err)
			}
		})
		t.Run("broadcast revocation", func(t *testing.T) {
			operator := usecase.Grant{Scope: "tournament", Target: cup, Label: "Operator", Player: guest, Permissions: []string{"broadcast"}}
			must(assign(owner, operator))
			live, err := a.Studio(as(guest), cup, "read", "", "", usecase.StudioOptions{})
			must(err)
			_, err = a.Broadcast(ctx, live.Token)
			must(err)
			_, err = a.Configure(as(owner), "unassign", operator)
			must(err)
			if _, err := a.Broadcast(ctx, live.Token); !errors.Is(err, usecase.ErrGameNotFound) {
				t.Fatal("broadcast link still active after revocation")
			}
			expiry := time.Now().Add(time.Hour)
			operator.ExpiresAt = &expiry
			must(assign(owner, operator))
			fresh, err := a.Studio(as(guest), cup, "read", "", "", usecase.StudioOptions{})
			must(err)
			if fresh.Token == live.Token {
				t.Fatal("old OBS token recycled")
			}
			// Simulate elapsed time without relying on sleeps.
			_, err = pool.Exec(ctx, "UPDATE channels SET issued_at=now()-interval '2 hours' WHERE event_id=$1", cup)
			must(err)
			_, err = pool.Exec(ctx, "UPDATE delegations SET expires_at=now()-interval '1 hour' WHERE target=$1 AND player_id=$2", cup, guest)
			must(err)
			if _, err := a.Broadcast(ctx, fresh.Token); !errors.Is(err, usecase.ErrGameNotFound) {
				t.Fatal("expired OBS link")
			}
			second := usecase.Grant{Scope: "club", Target: cid, Label: "Operator", Player: guest, Permissions: []string{"broadcast"}}
			must(assign(owner, second))
			if usecase.Rights(as(guest)).Event(r1, "broadcast") {
				t.Fatal("club operator can broadcast a rating")
			}
			reopened, err := a.Studio(as(guest), cup, "read", "", "", usecase.StudioOptions{})
			must(err)
			_, err = a.Broadcast(ctx, reopened.Token)
			must(err)
			_, err = a.Configure(as(owner), "unassign", usecase.Grant{Scope: "tournament", Target: cup, Player: guest})
			must(err)
			_, err = a.Broadcast(ctx, reopened.Token)
			must(err)
			must(assign(owner, bad))
			if _, err := a.Broadcast(ctx, reopened.Token); !errors.Is(err, usecase.ErrGameNotFound) {
				t.Fatal("broadcast survived removal of club broadcast permission")
			}
		})
		for _, id := range []string{mod, guest, owner, root} {
			full := usecase.Rights(as(id))
			lean, e := db.RequestRights(ctx, w, full.Identity)
			must(e)
			if len(full.Shop) != 40 || lean.Shop != nil {
				t.Fatal("catalog must be present on account view only")
			}
			full.Shop = nil
			full.Registered, full.Entries, full.Grants, full.Images, full.AliasAvailable = []string{}, []usecase.Change{}, []usecase.Grant{}, map[string]string{}, map[string]string{}
			if !reflect.DeepEqual(full, lean) {
				t.Fatal("request permissions differ from account rights")
			}
		}
		_, err = a.Configure(as(owner), "saveTemplate", req)
		must(err)
		_, err = a.Configure(as(mod), "clubLog", req)
		must(err)
		_, err = a.Configure(as(other), "clubLog", req)
		deny(err)
		timed := req
		timed.Player = guest
		end := time.Now().Add(time.Hour)
		timed.ExpiresAt = &end
		must(assign(owner, timed))
		_, err = pool.Exec(ctx, "UPDATE delegations SET expires_at=now()-interval '1 minute' WHERE player_id=$1", guest)
		must(err)
		if usecase.Rights(as(guest)).Event(r1, "play") {
			t.Fatal("expired grant")
		}
		single := usecase.Grant{Scope: "rating", Target: r1, Label: "Review", Player: other, Permissions: []string{"edit"}, UntilFinish: true}
		must(assign(owner, single))
		must(a.SetRatingStatus(as(mod), r1, "finish"))
		must(a.SetRatingStatus(as(owner), r1, "reopen"))
		if usecase.Rights(as(other)).Has(r1, "edit") {
			t.Fatal("revived expired grant")
		}
		single.Scope = "tournament"
		single.Target = cup
		single.Permissions = []string{"members"}
		must(assign(owner, single))
		_, err = a.Tournament(as(other), cup, "finish", 0, usecase.TournamentInput{})
		deny(err)
		_, err = a.Tournament(as(other), cup, "settings", 0, usecase.TournamentInput{})
		deny(err)
		site := usecase.Grant{Scope: "site", Target: "site", Label: "Sport", Player: guest, Permissions: []string{"annul"}}
		deny(assign(owner, site))
		must(assign(root, site))
		_, err = a.Admin(as(guest), usecase.AdminCommand{Action: "block", Target: mod})
		deny(err)
		_, err = a.Admin(as(guest), usecase.AdminCommand{Action: "list"})
		must(err)
		game, e := g.CreateInEvent(as(mod), actor, w, false, false, r1)
		must(e)
		seat := 1
		game, e = g.Apply(as(mod), actor, w, game.ID, game.Revision, judge.Command{Type: "rename", ID: &seat, ProfileID: guest})
		must(e)
		game, e = g.Apply(as(mod), actor, w, game.ID, game.Revision, judge.Command{Type: "outcome", TextValue: &winner})
		must(e)
		if !a.CanPlay(as(mod), game.ID) || a.CanPlay(as(other), game.ID) {
			t.Fatal("wrong editor")
		}
		cmd := usecase.AdminCommand{Action: "exclude", Target: game.ID, Revision: game.Revision}
		if _, err = a.Admin(as(guest), cmd); !errors.Is(err, usecase.ErrReason) {
			t.Fatal("no reason")
		}
		cmd.Reason = "test game"
		_, err = a.Admin(as(mod), cmd)
		deny(err)
		_, err = a.Admin(as(guest), cmd)
		must(err)
		check := func(expected int, archive bool) {
			dir, err := g.Directory(ctx, actor, w)
			must(err)
			i := slices.IndexFunc(dir.Players, func(p usecase.Profile) bool { return p.ID == guest })
			if i < 0 || dir.Players[i].Stats.Games != expected {
				t.Fatal("incorrect player stats", expected)
			}
			games, err := db.ListGames(ctx, w)
			must(err)
			if len(games) != 1 || games[0].Archived != archive || games[0].EventName != "Winter" || games[0].ClubName != "localclub" {
				t.Fatal("lost game or labels")
			}
		}
		check(0, false)
		cmd.Action = "include"
		cmd.Revision++
		cmd.Reason = "verified"
		_, err = a.Admin(as(guest), cmd)
		must(err)
		check(1, false)
		_, err = g.CreateInEvent(as(mod), actor, w, false, false, r1)
		must(err)
		must(a.Delete(as(owner), "event", r1))
		check(1, true)
		if a.CanPlay(as(owner), game.ID) {
			t.Fatal("editable archive")
		}
		_, err = a.Admin(as(root), usecase.AdminCommand{Action: "restoreEvent", Target: r1})
		must(err)
		must(a.Change(as(mod), usecase.Change{Scope: "club", Action: "leave", Target: cid}))
		if usecase.Rights(as(mod)).Event(r1, "play") {
			t.Fatal("permissions survived departure")
		}
		must(a.Delete(as(owner), "club", cid))
		check(1, true)
		_, err = pool.Exec(ctx, `UPDATE events SET tournament='{"Settings":{"Hidden":true}}' WHERE id=$1`, r1)
		must(err)
		games, err := db.ListGames(ctx, w)
		must(err)
		if len(games) != 0 {
			t.Fatal("hidden games published on deletion")
		}
		for _, act := range []string{"promote", "demote"} {
			_, err = a.Admin(as(root), usecase.AdminCommand{Action: act, Target: guest})
			must(err)
			if act == "promote" {
				// A second administrator must not prevent the next API startup.
				must(db.EnsureGamesSchema(ctx))
				var count int
				must(pool.QueryRow(ctx, "SELECT count(*) FROM accounts WHERE workspace=$1 AND admin", w).Scan(&count))
				if count != 2 {
					t.Fatal("restart changed administrators")
				}
			}
		}
		if usecase.Rights(as(guest)).Site("annul") {
			t.Fatal("demoted administrator retained site privileges")
		}
	})
	t.Run("concurrent club creation", func(t *testing.T) {
		id, err := db.Register(ctx, "two", "race@example.test", "race", "Race", []byte("salt"), []byte("digest"), false)
		must(err)
		user := usecase.WithPermissions(ctx, usecase.Permissions{Identity: usecase.Identity{ID: id}})
		results := make(chan error, 2)
		for _, alias := range []string{"alpha", "beta"} {
			go func() {
				_, err := g.SaveClub(user, actor, "two", usecase.Club{Alias: alias, Name: alias})
				results <- err
			}()
		}
		var successes int
		for range 2 {
			if err := <-results; err == nil {
				successes++
			} else if !errors.Is(err, usecase.ErrClubMembership) {
				t.Fatal(err)
			}
		}
		dir, err := g.Directory(ctx, actor, "two")
		must(err)
		if successes != 1 || len(dir.Clubs) != 1 || dir.Players[0].ClubID != dir.Clubs[0].ID {
			t.Fatal("inconsistent membership")
		}
	})
}
