package usecase

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	_ "image/png"
)

type Channel struct {
	Token string `json:"token,omitempty"`
	Scene string `json:"scene"`
	Game  string `json:"gameId"`
	Event string `json:"eventId"`
	Title string `json:"title"`
	Club  string `json:"clubId"`
}
type Frame struct {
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
	if p.ID == "" || !(scope == "player" && (p.ID == target || p.Admin) || scope == "club" && p.Clubs[target] || scope == "rating" && p.Manage[target] || scope == "tournament" && p.CanOrganize(target)) {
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

func (a *Access) Studio(ctx context.Context, event, action, game, scene string) (Frame, error) {
	if !Rights(ctx).Operator[event] {
		return Frame{}, ErrGameForbidden
	}
	if action != "preview" && action != "take" && action != "rotate" && action != "read" {
		return Frame{}, ErrEntry
	}
	if action == "preview" || action == "take" {
		if scene != "table" && scene != "result" && scene != "off" {
			return Frame{}, ErrEntry
		}
		if scene == "off" {
			game = ""
		} else {
			g, err := a.db.GetGame(ctx, a.workspace, game)
			if err != nil || g.State.EventID != event || scene == "result" && g.State.Outcome == nil {
				return Frame{}, ErrEntry
			}
		}
	}
	c, err := a.db.Channel(ctx, a.workspace, event, action, game, scene)
	if err != nil {
		return Frame{}, err
	}
	if action == "preview" {
		c.Game = game
		c.Scene = scene
	}
	return a.frame(ctx, c)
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
	return a.frame(ctx, c)
}
func (a *Access) frame(ctx context.Context, c Channel) (Frame, error) {
	f := Frame{Channel: c, Players: []map[string]any{}}
	if c.Scene == "off" {
		return f, nil
	}
	game, err := a.db.GetGame(ctx, a.workspace, c.Game)
	if err != nil || game.State.EventID != c.Event {
		return Frame{}, ErrGameNotFound
	}
	s := game.State
	if c.Scene == "result" && s.Outcome == nil {
		f.Scene = "off"
		return f, nil
	}
	perms, err := a.db.Permissions(ctx, a.workspace, Identity{})
	if err != nil {
		return Frame{}, err
	}
	f.Logo = perms.Images["tournament:"+c.Event]
	if f.Logo == "" {
		f.Logo = perms.Images["club:"+c.Club]
	}
	f.Day = len(s.Days)
	f.Round = s.Round
	f.Table = s.Table
	f.Number = game.Number
	view := s.View()
	// Build the broadcast projection explicitly. No private judge state crosses this boundary.
	for i, p := range s.Players {
		row := map[string]any{"place": i + 1, "name": p.Name, "avatar": perms.Images["player:"+p.ProfileID], "fouls": p.Fouls, "status": view.PlayerViews[p.Seat].Status}
		if c.Scene == "result" {
			f.Outcome = *s.Outcome
			row["points"] = s.Score(p).Total()
		}
		f.Players = append(f.Players, row)
	}
	return f, nil
}
