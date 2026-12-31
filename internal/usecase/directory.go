package usecase

import (
	"context"
	"errors"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InnoMafia/mafia-api/internal/usecase/judge"
)

var (
	ErrClubMembership = errors.New("Игрок уже состоит в другом клубе")
	ErrClubOwner      = errors.New("Сначала передайте клуб другому участнику или удалите клуб")
	ErrAliasCooldown  = errors.New("Alias можно менять раз в месяц")
	ErrAlias          = errors.New("Этот адрес уже занят")
	ErrEntry          = errors.New("Проверьте поля и выбранные записи")
	ErrTelegram       = errors.New("Укажите ссылку на Telegram в формате https://t.me/club")
	ErrVK             = errors.New("Укажите ссылку на ВКонтакте в формате https://vk.com/club")
	ErrRound          = errors.New("Тур уже опубликован или номер тура изменился. Обновите страницу")
	ErrUnfinished     = errors.New("Сначала завершите незаконченные игры")
	aliasPattern      = regexp.MustCompile("^[a-z0-9_]{3,24}$")
)

type Club struct {
	Logo                                        []byte `json:"-"`
	ClubStyle                                   string
	EloVerified                                 bool
	AdminOverride                               bool
	ID, Alias, Name, City, Description, OwnerID string
	Address, Telegram, VK                       string
}
type ProfileAppearance struct {
	Frame         string `json:"frame"`
	Background    string `json:"background"`
	NicknameColor string `json:"nicknameColor"`
}

func (a ProfileAppearance) valid() bool {
	return (a.Frame == "none" || premiumKey("frame", a.Frame)) &&
		(a.Background == "base" || premiumKey("background", a.Background)) &&
		(a.NicknameColor == "white" || premiumKey("nicknameColor", a.NicknameColor))
}

type Profile struct {
	EloWeek                       []int32
	Appearance                    *ProfileAppearance
	Elo                           int
	EloGames                      int
	AdminOverride                 bool
	ID, Alias, Name, City, ClubID string
	Stats                         Standing
}
type Event struct {
	Logo                           []byte              `json:"-"`
	InitialSettings                *TournamentSettings `json:"-"`
	Closed                         bool
	Tournament                     Tournament `json:"-"`
	ID, ClubID, Name, Kind, Method string
	CiEnabled                      bool
	Rounds                         int
	Roster                         []string
	Standings                      []Standing
}
type Standing struct {
	PlayerID                     string
	Games, Wins, Rank            int
	Points, Rate, Average, Score float64
}
type Directory struct {
	Clubs   []Club
	Players []Profile
	Events  []Event
}
type DirectoryRepository interface {
	ReadDirectory(context.Context, string) (Directory, error)
	SaveClub(context.Context, string, Club) error
	SavePlayer(context.Context, string, Profile) error
	FindPlayer(context.Context, string, string) (Profile, error)
	CreateEvent(context.Context, string, Event) (string, error)
	PublishRound(context.Context, string, string, int, []string, []judge.State) error
}

func (g *Games) directoryRepo(actor GameActor, workspace string) (DirectoryRepository, error) {
	repo, ok := g.repo.(DirectoryRepository)
	if !actor.canJudge(workspace) || !ok {
		return nil, ErrGameForbidden
	}
	return repo, nil
}

func validText(v string, min, max int) bool {
	n := utf8.RuneCountInString(v)
	return n >= min && n <= max && !strings.ContainsRune(v, 0)
}
func normalize(alias string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(alias), "@"))
}

func socialLink(raw string, hosts ...string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || !slices.Contains(hosts, strings.ToLower(u.Host)) || strings.Trim(u.Path, "/ ") == "" || strings.ContainsAny(raw, " \t\n\r") {
		return "", ErrEntry
	}
	u.Scheme = "https"
	if len(u.String()) > 512 {
		return "", ErrEntry
	}
	return u.String(), nil
}

func (g *Games) SaveClub(ctx context.Context, a GameActor, w string, c Club) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	if c.ID == "" {
		user := Rights(ctx)
		if user.ID == "" {
			return "", ErrGameForbidden
		}
		if user.ClubID != "" {
			return "", ErrClubMembership
		}
	}
	c.AdminOverride = c.AdminOverride && Rights(ctx).Admin
	c.Alias = normalize(c.Alias)
	c.Name = strings.TrimSpace(c.Name)
	c.City = strings.TrimSpace(c.City)
	c.Description = strings.TrimSpace(c.Description)
	c.Address = strings.TrimSpace(c.Address)
	if !validText(c.Address, 0, 300) {
		return "", ErrEntry
	}
	if c.Telegram, err = socialLink(c.Telegram, "t.me", "telegram.me", "www.t.me"); err != nil {
		return "", ErrTelegram
	}
	if c.VK, err = socialLink(c.VK, "vk.com", "vk.ru", "www.vk.com", "www.vk.ru", "m.vk.com", "m.vk.ru"); err != nil {
		return "", ErrVK
	}
	if !aliasPattern.MatchString(c.Alias) || !validText(c.Name, 1, 80) || !validText(c.City, 0, 80) || !validText(c.Description, 0, 1000) {
		return "", ErrEntry
	}
	if len(c.Logo) > 0 {
		if c.ID != "" {
			return "", ErrEntry
		}
		if c.Logo, err = prepareImage(c.Logo); err != nil {
			return "", invalid("Проверьте логотип")
		}
	}
	return c.Alias, r.SaveClub(ctx, w, c)
}

func (g *Games) SavePlayer(ctx context.Context, a GameActor, w string, p Profile) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	if p.Appearance != nil {
		if p.ID == "" || Rights(ctx).ID != p.ID {
			return "", ErrGameForbidden
		}
		if !p.Appearance.valid() {
			return "", ErrEntry
		}
	}
	p.AdminOverride = p.AdminOverride && Rights(ctx).Site("profiles")
	p.Alias = normalize(p.Alias)
	p.Name = strings.TrimSpace(p.Name)
	p.City = strings.TrimSpace(p.City)
	if !aliasPattern.MatchString(p.Alias) || !validText(p.Name, 1, 40) || !validText(p.City, 0, 80) {
		return "", ErrEntry
	}
	return p.Alias, r.SavePlayer(ctx, w, p)
}

func (g *Games) CreateEvent(ctx context.Context, a GameActor, w string, e Event) (string, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return "", err
	}
	e.Name = strings.TrimSpace(e.Name)
	if !validText(e.Name, 1, 100) || e.ClubID == "" || !slices.Contains([]string{"ratings", "tournaments"}, e.Kind) || !slices.Contains([]string{"sum", "average", "weighted"}, e.Method) {
		return "", ErrEntry
	}
	if e.Kind == "tournaments" {
		e.Method = "sum"
	}
	if e.InitialSettings != nil {
		if e.ID != "" || e.Kind != "tournaments" {
			return "", ErrEntry
		}
		if e.InitialSettings.Hidden && !Rights(ctx).Club(e.ClubID, "publish") {
			return "", ErrGameForbidden
		}
		var s Schedule
		if err = s.setSettings(*e.InitialSettings); err != nil {
			return "", err
		}
		s.Settings.CiEnabled = e.CiEnabled
		s.Version = 1
		if s.Settings.Hidden {
			s.Frozen = s.freezeTable()
		}
		e.Tournament = s.Tournament
	}
	if len(e.Logo) > 0 {
		if e.ID != "" {
			return "", ErrEntry
		}
		if e.Logo, err = prepareImage(e.Logo); err != nil {
			return "", invalid("Проверьте логотип")
		}
	}
	return r.CreateEvent(ctx, w, e)
}

func (g *Games) PublishRound(ctx context.Context, a GameActor, w, id string, round int, ids []string) error {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return err
	}
	if round < 1 || len(ids) < 10 || len(ids)%10 != 0 || len(ids) > 500 {
		return ErrEntry
	}
	d, err := r.ReadDirectory(ctx, w)
	if err != nil {
		return err
	}
	profiles := map[string]Profile{}
	for _, p := range d.Players {
		profiles[p.ID] = p
	}
	tables := make([]judge.State, len(ids)/10)
	for i, pid := range ids {
		p, ok := profiles[pid]
		if !ok {
			return ErrEntry
		}
		delete(profiles, pid)
		t := i / 10
		if i%10 == 0 {
			tables[t] = judge.NewState()
			tables[t].Round = round
			tables[t].Table = t + 1
			tables[t].EventID = id
		}
		seat := &tables[t].Players[i%10]
		seat.ProfileID, seat.Name, seat.Alias = p.ID, p.Name, p.Alias
	}
	return r.PublishRound(ctx, w, id, round, ids, tables)
}

func (g *Games) Directory(ctx context.Context, a GameActor, w string) (Directory, error) {
	r, err := g.directoryRepo(a, w)
	if err != nil {
		return Directory{}, err
	}
	d, err := r.ReadDirectory(ctx, w)
	if err != nil {
		return Directory{}, err
	}
	games, ratings, err := g.history(ctx, a, w)
	if err != nil {
		return Directory{}, err
	}
	d.calculate(games)
	week := weeklyElo(games, time.Now())
	for i := range d.Players {
		p := &d.Players[i]
		p.Elo = initialElo
		p.EloWeek = week[p.ID]
		if entry, ok := ratings[p.ID]; ok {
			p.Elo = entry.rating
			p.EloGames = entry.games
		}
	}
	byEvent := map[string][]GameRecord{}
	for _, g := range games {
		if g.State.Round > 0 {
			byEvent[g.State.EventID] = append(byEvent[g.State.EventID], g)
		}
	}
	for i := range d.Events {
		e := &d.Events[i]
		if e.Kind == "tournaments" {
			e.Closed = e.Tournament.Closed
		}
		if e.Kind != "tournaments" {
			continue
		}
		if e.Tournament.Settings.Hidden {
			e.Standings = nil
			if frozen := e.Tournament.Frozen; frozen != nil {
				e.Standings = frozen.Rows
			}
			continue
		}
		schedule := Schedule{EventID: e.ID, Tournament: e.Tournament, Games: byEvent[e.ID]}
		schedule.bootstrap()
		e.Standings, _ = schedule.standings()
	}
	return d, nil
}

func (s *Standing) add(pid string, score judge.Score, factor float64) {
	s.PlayerID = pid
	s.Games++
	if score.Victory > 0 {
		s.Wins++
	}
	s.Points += score.Total() * factor
}
func (s *Standing) finish(method string) {
	if s.Games == 0 {
		return
	}
	s.Points = math.Round(s.Points*1000) / 1000
	s.Rate = math.Round(float64(s.Wins)*10000/float64(s.Games)) / 10000
	s.Average = math.Round(s.Points*10000/float64(s.Games)) / 10000
	s.Score = s.Points
	switch method {
	case "weighted":
		s.Score = math.Round(math.Round(s.Points*1000)*math.Round(s.Rate*10000)/100000) / 100
	case "average":
		s.Score = s.Average
	}
}
func (d *Directory) calculate(games []GameRecord) {
	all := map[string]*Standing{}
	for i, p := range d.Players {
		all[p.ID] = &d.Players[i].Stats
	}
	byEvent := map[string]rankingRows{}
	for _, e := range d.Events {
		// Tournament stages, exclusions and snapshots are handled by Schedule.
		if e.Kind != "tournaments" {
			byEvent[e.ID] = rankingRows{}
		}
	}
	for _, g := range games {
		if g.State.Outcome == nil || g.State.Excluded {
			continue
		}
		rows := byEvent[g.State.EventID]
		for _, p := range g.State.Players {
			if all[p.ProfileID] == nil {
				continue
			}
			score := g.Score(p)
			all[p.ProfileID].add(p.ProfileID, score, 1)
			if rows != nil {
				rows.entry(p.ProfileID).addGame(&g, p, score, 1)
			}
		}
	}
	for _, s := range all {
		s.finish("sum")
	}
	for i := range d.Events {
		e := &d.Events[i]
		if rows := byEvent[e.ID]; rows != nil {
			e.Standings = rows.ranked(e.ID, e.Method)
		}
	}
}
