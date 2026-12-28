package usecase

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	_ "image/png"
	"regexp"
)

type Channel struct {
	Slot     int         `json:"channel"`
	Settings HUDSettings `json:"settings"`
	Hidden   bool        `json:"hidden"`
	Kind     string      `json:"-"`
	Token    string      `json:"token,omitempty"`
	Scene    string      `json:"scene"`
	Game     string      `json:"gameId"`
	Event    string      `json:"eventId"`
	Title    string      `json:"title"`
	Club     string      `json:"clubId"`
}
type Frame struct {
	Clock     *SpeechClock     `json:"clock,omitempty"`
	Standings []map[string]any `json:"standings,omitempty"`
	Nights    []map[string]int `json:"nights,omitempty"`
	Sponsors  []string         `json:"sponsors,omitempty"`
	Ci        bool             `json:"ci"`
	Channel
	Round   int              `json:"round"`
	Table   int              `json:"table"`
	Number  int              `json:"number"`
	Day     int              `json:"day"`
	Outcome string           `json:"outcome"`
	Players []map[string]any `json:"players"`
	Logo    string           `json:"logo"`
}

func (a *Access) Upload(ctx context.Context, scope, target string, data []byte) error {
	p := Rights(ctx)
	if p.ID == "" || !((scope == "sponsor1" || scope == "sponsor2") && p.Event(target, "broadcast") || scope == "player" && (p.ID == target || p.Site("profiles")) || scope == "club" && p.Club(target, "settings") || scope == "rating" && p.Event(target, "settings") || scope == "tournament" && p.Event(target, "settings")) {
		return ErrGameForbidden
	}
	data, err := prepareImage(data)
	if err != nil {
		return err
	}
	return a.db.StoreMedia(ctx, a.workspace, scope, target, data)
}
func prepareImage(data []byte) ([]byte, error) {
	if len(data) > 2<<20 {
		return nil, ErrEntry
	}
	if len(data) > 0 {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
			return nil, ErrEntry
		}
		im, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, ErrEntry
		}
		var out bytes.Buffer
		if err = jpeg.Encode(&out, im, &jpeg.Options{Quality: 88}); err != nil {
			return nil, ErrEntry
		}
		data = out.Bytes()
	}
	return data, nil
}
func (a *Access) Media(ctx context.Context, id string) ([]byte, error) {
	return a.db.Media(ctx, a.workspace, id)
}

type HUDSettings struct {
	Mode        string `json:"mode"`
	Height      int    `json:"height"`
	Side        int    `json:"side"`
	Bottom      int    `json:"bottom"`
	Gap         int    `json:"gap"`
	Timer       int    `json:"timer"`
	Red         string `json:"red"`
	Black       string `json:"black"`
	Photos      bool   `json:"photos"`
	Logo        bool   `json:"logo"`
	Sponsors    bool   `json:"sponsors"`
	Fouls       bool   `json:"fouls"`
	Nominations bool   `json:"nominations"`
	Roles       bool   `json:"roles"`
	Nights      bool   `json:"nights"`
	Points      bool   `json:"points"`
	Auto        bool   `json:"auto"`
	Page        int    `json:"page"`
}
type StudioOptions struct {
	Slot     int
	Settings *HUDSettings
}

func DefaultHUD() HUDSettings {
	return HUDSettings{Mode: "hall", Height: 236, Side: 40, Bottom: 30, Gap: 12, Timer: 100, Red: "#c41e3a", Black: "#000000", Photos: true, Logo: true, Sponsors: true, Fouls: true, Nominations: true, Points: true, Page: 1}
}

var hexColor = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func (h HUDSettings) valid() bool {
	return (h.Mode == "hall" || h.Mode == "audience") && h.Height >= 145 && h.Height <= 320 && h.Side >= 0 && h.Side <= 300 && h.Bottom >= 0 && h.Bottom <= 250 && h.Gap >= 0 && h.Gap <= 28 && h.Timer >= 50 && h.Timer <= 150 && hexColor.MatchString(h.Red) && hexColor.MatchString(h.Black) && h.Page >= 1 && h.Page <= 1000
}

type SpeechClock struct {
	Speaker   int  `json:"speaker"`
	Remaining int  `json:"remainingMs"`
	Running   bool `json:"running"`
}

func (a *Access) SyncClock(ctx context.Context, id string, t SpeechClock) error {
	if !a.CanPlay(ctx, id) {
		return ErrGameForbidden
	}
	if t.Speaker < 0 || t.Speaker > 10 || t.Remaining < 0 || t.Remaining > 90000 {
		return ErrEntry
	}
	return a.db.SetClock(ctx, a.workspace, id, t)
}

func (a *Access) Studio(ctx context.Context, event, action, game, scene string, opt StudioOptions) (Frame, error) {
	if !Rights(ctx).Event(event, "broadcast") {
		return Frame{}, ErrGameForbidden
	}
	if opt.Slot < 0 || opt.Slot > 1000 {
		return Frame{}, ErrEntry
	}
	switch action {
	case "read", "rotate":
	case "settings":
		if opt.Settings == nil || !opt.Settings.valid() {
			return Frame{}, ErrEntry
		}
		if opt.Settings.Mode == "hall" {
			opt.Settings.Roles = false
			opt.Settings.Nights = false
		}
	case "take", "preview":
		switch scene {
		case "off", "standings":
			game = ""
		case "table", "victory", "result":
			g, err := a.db.GetGame(ctx, a.workspace, game)
			if err != nil || g.State.Excluded || g.State.EventID != event || opt.Slot > 0 && opt.Slot != g.State.Table || scene != "table" && g.State.Outcome == nil {
				return Frame{}, ErrEntry
			}
		default:
			return Frame{}, ErrEntry
		}
		if scene != "off" && scene != "table" {
			current, err := a.db.Channel(ctx, a.workspace, event, "read", "", "", opt)
			if err != nil {
				return Frame{}, err
			}
			if current.Hidden || scene == "standings" && current.Kind != "tournaments" {
				return Frame{}, ErrEntry
			}
		}
	default:
		return Frame{}, ErrEntry
	}
	c, err := a.db.Channel(ctx, a.workspace, event, action, game, scene, opt)
	if err != nil {
		return Frame{}, err
	}
	if action == "preview" {
		if opt.Settings != nil {
			if !opt.Settings.valid() {
				return Frame{}, ErrEntry
			}
			c.Settings = *opt.Settings
		}
		c.Game = game
		c.Scene = scene
	}
	return a.frame(ctx, c, action != "preview")
}
func (a *Access) Broadcast(ctx context.Context, token string) (Frame, error) {
	if token == "" {
		return Frame{}, ErrGameNotFound
	}
	c, err := a.db.Live(ctx, a.workspace, token)
	if err != nil {
		return Frame{}, err
	}
	c.Token = ""
	return a.frame(ctx, c, true)
}

func (a *Access) standings(ctx context.Context, f *Frame) error {
	var rows []Standing
	err := a.db.WithTournament(ctx, a.workspace, f.Event, false, func(s *Schedule) error {
		if s.Settings.Hidden {
			f.Scene = "off"
			return nil
		}
		s.bootstrap()
		rows, _ = s.results()
		return nil
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.PlayerID
	}
	names, err := a.db.BroadcastNames(ctx, a.workspace, ids)
	if err != nil {
		return err
	}
	for _, r := range rows {
		row := map[string]any{"name": names[r.PlayerID], "rank": r.Rank, "games": r.Games, "wins": r.Wins}
		if f.Settings.Points {
			row["points"] = r.Score
		}
		f.Standings = append(f.Standings, row)
	}
	return nil
}

func (a *Access) frame(ctx context.Context, c Channel, live bool) (Frame, error) {
	f := Frame{Channel: c, Players: []map[string]any{}}
	h := c.Settings
	if c.Scene == "off" || c.Hidden && c.Scene != "table" {
		f.Scene = "off"
		return f, nil
	}
	perms, err := a.db.Permissions(ctx, a.workspace, Identity{})
	if err != nil {
		return Frame{}, err
	}
	if h.Logo {
		f.Logo = perms.Images["tournament:"+c.Event]
		if c.Kind == "ratings" {
			f.Logo = perms.Images["rating:"+c.Event]
		}
		if f.Logo == "" {
			f.Logo = perms.Images["club:"+c.Club]
		}
	}
	if h.Sponsors {
		for _, key := range []string{"sponsor1:", "sponsor2:"} {
			if id := perms.Images[key+c.Event]; id != "" {
				f.Sponsors = append(f.Sponsors, id)
			}
		}
	}
	if c.Scene == "standings" {
		err = a.standings(ctx, &f)
		return f, err
	}
	game, err := a.db.GetGame(ctx, a.workspace, c.Game)
	if err == ErrGameNotFound {
		f.Scene = "off"
		return f, nil
	}
	if err != nil {
		return Frame{}, err
	}
	if live && h.Auto && c.Scene == "table" && c.Slot > 0 && game.State.Outcome != nil {
		next, err := a.db.NextLiveGame(ctx, a.workspace, c.Event, c.Slot, game.State.Round)
		if err != nil {
			return Frame{}, err
		}
		if next != "" {
			game, err = a.db.GetGame(ctx, a.workspace, next)
			if err != nil {
				return Frame{}, err
			}
			f.Game = next
			f.Scene = "table"
		}
	}
	s := game.State
	if s.Excluded || s.EventID != c.Event || c.Slot > 0 && s.Table != c.Slot || f.Scene != "table" && s.Outcome == nil {
		f.Scene = "off"
		return f, nil
	}
	if live && h.Auto && f.Scene == "table" && s.Outcome != nil && !c.Hidden {
		f.Scene = "victory"
	}
	if f.Scene == "result" && h.Points && game.CiEnabled {
		if p := game.firstRedShot(); p != nil && p.ProfileID != "" && s.Score(*p).BestMove > 0 {
			games, err := a.db.PlayerEventGames(ctx, a.workspace, c.Event, p.ProfileID)
			if err != nil {
				return Frame{}, err
			}
			calculateCi(games, nil)
			for _, g := range games {
				if g.ID == game.ID && g.Revision == game.Revision {
					game = g
					break
				}
			}
		}
	}
	f.Day = len(s.Days)
	f.Round = s.Round
	f.Table = s.Table
	f.Number = game.Number
	if f.Scene != "table" {
		f.Outcome = *s.Outcome
	}
	view := s.View()
	// References from the judge are stable seat IDs, not display positions.
	places := map[int]int{}
	for i, p := range s.Players {
		places[p.Seat] = i + 1
	}
	if f.Scene == "table" && s.Outcome == nil {
		f.Clock, err = a.db.Clock(ctx, game.ID)
		if err != nil {
			return Frame{}, err
		}
		if f.Clock != nil {
			f.Clock.Speaker = places[f.Clock.Speaker]
		}
		if h.Mode == "audience" && h.Nights && !s.HideRoles {
			for _, n := range s.Nights {
				night := map[string]int{}
				for key, id := range map[string]*int{"shot": n.Shot, "don": n.Don, "sheriff": n.Sheriff} {
					if id != nil {
						night[key] = places[*id]
					}
				}
				f.Nights = append(f.Nights, night)
			}
		}
	}
	// Never send the judge state, player IDs, reports or notes to a source.
	for i, p := range s.Players {
		row := map[string]any{"place": i + 1, "name": p.Name, "avatar": "", "status": view.PlayerViews[p.Seat].Status}
		if h.Photos {
			row["avatar"] = perms.Images["player:"+p.ProfileID]
		}
		if h.Fouls {
			row["fouls"] = p.Fouls
		}
		if h.Mode == "audience" && h.Roles && !s.HideRoles {
			row["role"] = p.Role
		}
		if f.Scene == "table" && h.Nominations {
			for _, v := range view.CurrentElection.Votes {
				if v.Candidate == p.Seat {
					row["nominated"] = true
				}
			}
		}
		if f.Scene == "table" && len(p.BestMove) > 0 {
			picks := []int{}
			for _, id := range p.BestMove {
				picks = append(picks, places[id])
			}
			row["bestMove"] = picks
		}
		if f.Scene == "result" && h.Points {
			score := game.Score(p)
			row["points"] = score.Total()
			row["bonus"] = score.Bonus
			row["penalty"] = score.Penalty + score.Technical
			row["move"] = score.BestMove
			if game.CiEnabled {
				row["ci"] = score.Ci
				f.Ci = true
			}
		}
		f.Players = append(f.Players, row)
	}
	return f, nil
}
