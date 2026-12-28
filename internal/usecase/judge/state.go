package judge

import (
	"math"
	"slices"
	"strings"
)

const seats = 10

type Player struct {
	ProfileID       string    `json:"profileId,omitempty"`
	Alias           string    `json:"alias,omitempty"`
	Seat            int       `json:"seat"`
	Name            string    `json:"name"`
	Role            string    `json:"role"`
	Fouls           int       `json:"fouls"`
	Status          string    `json:"status"`
	RestoredThrough int       `json:"restoredThrough"`
	TechFouls       []float64 `json:"techFouls"`
	Bonus           float64   `json:"bonus"`
	Penalty         float64   `json:"penalty"`
	Technical       float64   `json:"technical"`
	BestMove        []int     `json:"bestMove"`
}

type Vote struct {
	Candidate int   `json:"candidate"`
	Count     *int  `json:"count"`
	Voters    []int `json:"voters"`
}

type Day struct {
	Stage            string `json:"stage"`
	Main             []Vote `json:"main"`
	Runoff           []Vote `json:"runoff"`
	MainElectorate   []int  `json:"mainElectorate"`
	RunoffElectorate []int  `json:"runoffElectorate"`
	Tied             []int  `json:"tied"`
	Out              []int  `json:"out"`
	Opener           int    `json:"opener"`
	Morning          bool   `json:"morning"`
}

type Night struct {
	Shot    *int `json:"shot"`
	Don     *int `json:"don"`
	Sheriff *int `json:"sheriff"`
}

type Report struct {
	Notes          string `json:"notes"`
	Player         int    `json:"player"`
	Black          []int  `json:"black"`
	Red            []int  `json:"red"`
	Sheriff        *int   `json:"sheriff"`
	Manual         bool   `json:"manual"`
	DismissedNight *int   `json:"dismissedNight"`
}

type Speech struct {
	ID        string `json:"id"`
	Speaker   int    `json:"speaker"`
	Nominees  []int  `json:"nominees"`
	ExtraUsed bool   `json:"extraUsed"`
}

type Review struct {
	Index int `json:"index"`
	Day   Day `json:"day"`
}

type State struct {
	Excluded        bool     `json:"excluded,omitempty"`
	EventID         string   `json:"eventId,omitempty"`
	Round           int      `json:"round,omitempty"`
	Table           int      `json:"table,omitempty"`
	Players         []Player `json:"players"`
	Days            []Day    `json:"days"`
	Nights          []Night  `json:"nights"`
	Reports         []Report `json:"reports"`
	BestMoveOrder   []int    `json:"bestMoveOrder"`
	Review          *Review  `json:"review"`
	Speech          *Speech  `json:"speech"`
	Notes           string   `json:"notes"`
	Outcome         *string  `json:"outcome"`
	ActivityStarted bool     `json:"activityStarted"`
	HideRoles       bool     `json:"hideRoles"`
	NamedVoting     bool     `json:"namedVoting"`
}

type PlayerView struct {
	Status    string  `json:"status"`
	ShotNight int     `json:"shotNight"`
	Technical float64 `json:"technical"`
}

type View struct {
	*State
	PlayerViews     map[int]PlayerView  `json:"playerViews"`
	VisibleReports  []Report            `json:"visibleReports"`
	Election        Election            `json:"election"`
	CurrentElection Election            `json:"currentElection"`
	ShootingChecks  []map[string]string `json:"shootingChecks"`
}

func NewState() State {
	players := make([]Player, seats)
	for i := range players {
		players[i] = Player{Seat: i + 1, Role: "civilian", Status: "alive", RestoredThrough: -1, TechFouls: []float64{}, BestMove: []int{}}
	}
	return State{Players: players, Days: []Day{newDay(1, false)}, Nights: []Night{{}}, Reports: []Report{}, BestMoveOrder: []int{}}
}

func newDay(opener int, morning bool) Day {
	return Day{Stage: "main", Main: []Vote{}, Runoff: []Vote{}, Tied: []int{}, Out: []int{}, Opener: opener, Morning: morning}
}

func newReport(id int, manual bool) Report {
	return Report{Player: id, Manual: manual, Black: []int{}, Red: []int{}}
}

func (s *State) player(id int) *Player {
	for i := range s.Players {
		if s.Players[i].Seat == id {
			return &s.Players[i]
		}
	}
	return nil
}

func (s *State) currentDay() *Day { return &s.Days[len(s.Days)-1] }

func (s *State) shotNight(id int) int {
	return slices.IndexFunc(s.Nights, func(n Night) bool { return n.Shot != nil && *n.Shot == id })
}

func (s *State) status(p Player) string {
	if s.shotNight(p.Seat) >= 0 {
		return "killed"
	}
	if p.Fouls >= 4 || len(p.TechFouls) == 2 || p.Status == "removed" {
		return "removed"
	}
	if p.Status == "voted" {
		return "voted"
	}
	for index, day := range s.Days {
		if index > p.RestoredThrough && slices.Contains(day.Out, p.Seat) {
			return "voted"
		}
	}
	return "alive"
}

func (s *State) eligible() []int {
	ids := []int{}
	for _, p := range s.Players {
		if strings.TrimSpace(p.Name) != "" && s.status(p) == "alive" {
			ids = append(ids, p.Seat)
		}
	}
	return ids
}

func (s *State) report(id int) *Report {
	night := s.shotNight(id)
	for _, report := range s.Reports {
		if report.Player != id {
			continue
		}
		if report.DismissedNight == nil {
			return &report
		}
		if night < 0 || *report.DismissedNight == night {
			return nil
		}
		break
	}
	if night < 0 {
		return nil
	}
	report := newReport(id, false)
	return &report
}

func technicalPoints(player Player) float64 {
	if len(player.TechFouls) == 0 {
		return player.Technical
	}
	total := player.TechFouls[0]
	if len(player.TechFouls) == 2 {
		total += 2 * player.TechFouls[1]
	}
	return math.Round(total*100) / 100
}

func isBlack(role string) bool {
	return role == "mafia" || role == "don"
}

type Score struct {
	Victory, BestMove, Bonus, Penalty, Technical, Ci float64
}

func (score Score) Total() float64 {
	points := score.Bonus - score.Penalty - score.Technical + score.Victory + score.BestMove
	return math.Round(points*100)/100 + score.Ci
}

func (s *State) Score(player Player) Score {
	score := Score{Bonus: player.Bonus, Penalty: player.Penalty, Technical: technicalPoints(player)}
	if s.Outcome != nil {
		switch *s.Outcome {
		case "mafia":
			if isBlack(player.Role) {
				score.Victory = 1
			}
		case "civilian":
			// Older games stored the default civilian role as "unassigned".
			if player.Role == "civilian" || player.Role == "unassigned" || player.Role == "sheriff" {
				score.Victory = 1
			}
		}
	}

	hits := 0
	for _, seat := range player.BestMove {
		if picked := s.player(seat); picked != nil && isBlack(picked.Role) {
			hits++
		}
	}
	bestMovePoints := [...]float64{0, 0.1, 0.3, 0.6}
	score.BestMove = bestMovePoints[min(hits, len(bestMovePoints)-1)]
	return score
}

func (s *State) check(field string, id *int) string {
	if id == nil || s.HideRoles {
		return ""
	}
	p := s.player(*id)
	if p == nil {
		return ""
	}
	if field == "don" {
		if p.Role == "sheriff" {
			return "Шериф"
		}
		return "Не шериф"
	}
	if isBlack(p.Role) {
		return "Чёрный"
	}
	return "Красный"
}

func (s *State) View() View {
	v := View{State: s, PlayerViews: map[int]PlayerView{}, VisibleReports: []Report{}, Election: s.election(s.Review), CurrentElection: s.election(nil), ShootingChecks: []map[string]string{}}
	for _, p := range s.Players {
		v.PlayerViews[p.Seat] = PlayerView{Status: s.status(p), ShotNight: s.shotNight(p.Seat), Technical: technicalPoints(p)}
		if report := s.report(p.Seat); report != nil {
			v.VisibleReports = append(v.VisibleReports, *report)
		}
	}
	for _, night := range s.Nights {
		v.ShootingChecks = append(v.ShootingChecks, map[string]string{"don": s.check("don", night.Don), "sheriff": s.check("sheriff", night.Sheriff)})
	}
	return v
}
