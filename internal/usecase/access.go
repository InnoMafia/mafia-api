package usecase

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var ErrLogin = errors.New("Неверная почта или пароль")
var ErrAttempts = errors.New("Слишком много попыток. Попробуйте через минуту")

type AccessStore interface {
	UpdateEmail(context.Context, string, Identity, string, []byte) error
	Admin(context.Context, string, AdminCommand) (map[string]any, error)
	DeleteEntry(context.Context, string, string, string, Identity) error
	LeaveClub(context.Context, string, string, string, string) error
	Register(context.Context, string, string, string, string, []byte, []byte, bool) (string, error)
	Password(context.Context, string, string) (string, []byte, []byte, error)
	Login(context.Context, string, []byte, []byte) error
	Logout(context.Context, []byte) error
	Identify(context.Context, string, []byte) (Identity, error)
	Permissions(context.Context, string, Identity) (Permissions, error)
	RequestRights(context.Context, string, Identity) (Permissions, error)
	TournamentStore
	NewsStore
	SetRatingClosed(context.Context, string, string, bool) error
	Configure(context.Context, string, string, Grant) (map[string]any, error)
	ChangeAccess(context.Context, string, Change) error
	StoreMedia(context.Context, string, string, string, []byte) error
	Media(context.Context, string, string) ([]byte, error)
	Channel(context.Context, string, string, string, string, string, StudioOptions) (Channel, error)
	SetClock(context.Context, string, string, SpeechClock) error
	Clock(context.Context, string) (*SpeechClock, error)
	NextLiveGame(context.Context, string, string, int, int) (string, error)
	BroadcastNames(context.Context, string, []string) (map[string]string, error)
	Live(context.Context, string, string) (Channel, error)
	GetGame(context.Context, string, string) (GameRecord, error)
	PlayerEventGames(context.Context, string, string, string) ([]GameRecord, error)
}

type Identity struct {
	Email  string `json:"email,omitempty"`
	ID     string `json:"id"`
	Alias  string `json:"alias"`
	ClubID string `json:"clubId"`
	Admin  bool   `json:"admin"`
}
type Change struct {
	Scope  string `json:"scope"`
	Target string `json:"target"`
	Player string `json:"playerId"`
	Role   string `json:"role"`
	Action string `json:"status"`
}
type Permissions struct {
	AvatarFrame string              `json:"avatarFrame,omitempty"`
	Extra       map[string][]string `json:"permissions"`
	Grants      []Grant             `json:"grants"`

	AliasAvailable map[string]string `json:"aliasAvailable"`
	Identity
	ClubJudge  map[string]bool        `json:"clubJudge"`
	Referee    map[string]int         `json:"referee"`
	Organizer  map[string]bool        `json:"organizer"`
	Clubs      map[string]bool        `json:"clubs"`
	Manage     map[string]bool        `json:"manage"`
	Judge      map[string]bool        `json:"judge"`
	Operator   map[string]bool        `json:"operator"`
	Shop       map[string]ShopSetting `json:"shop,omitempty"`
	Images     map[string]string      `json:"images"`
	Entries    []Change               `json:"entries"`
	Registered []string               `json:"registered"`
}
type Access struct {
	db               AccessStore
	workspace, setup string
	mu               sync.Mutex
	reset            time.Time
	attempts         map[string]int
}

func NewAccess(db AccessStore, workspace, setup string) *Access {
	return &Access{db: db, workspace: workspace, setup: setup}
}
func digest(v string) []byte { h := sha256.Sum256([]byte(v)); return h[:] }
func (a *Access) Authenticate(ctx context.Context, action, email, alias, password, name, setup, previous string) (string, error) {
	if action == "logout" {
		return "", a.db.Logout(ctx, digest(previous))
	}
	email = strings.ToLower(strings.TrimSpace(email))
	address, parseErr := mail.ParseAddress(email)
	alias = normalize(alias)
	if a.workspace == "" || parseErr != nil || address.Address != email || len(email) > 254 || utf8.RuneCountInString(password) < 10 || utf8.RuneCountInString(password) > 128 {
		return "", ErrLogin
	}
	var user Identity
	lookup := email
	if action == "email" {
		var err error
		user, err = a.db.Identify(ctx, a.workspace, digest(previous))
		if err != nil || user.ID == "" {
			return "", ErrLogin
		}
		lookup = user.Email
	}
	a.mu.Lock()
	if time.Now().After(a.reset) {
		a.reset = time.Now().Add(time.Minute)
		a.attempts = map[string]int{}
	}
	a.attempts[lookup]++
	a.attempts[""]++
	limited := a.attempts[lookup] > 10 || a.attempts[""] > 100
	a.mu.Unlock()
	if limited {
		return "", ErrAttempts
	}
	var id string
	var err error
	switch action {
	case "register":
		name = strings.TrimSpace(name)
		if !aliasPattern.MatchString(alias) || !validText(name, 1, 40) {
			return "", ErrEntry
		}
		admin := setup != ""
		if admin && (len(a.setup) < 24 || subtle.ConstantTimeCompare(digest(setup), digest(a.setup)) != 1) {
			return "", ErrLogin
		}
		salt := make([]byte, 16)
		rand.Read(salt)
		hash, errHash := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
		if errHash != nil {
			return "", errHash
		}
		id, err = a.db.Register(ctx, a.workspace, email, alias, name, salt, hash, admin)
	case "login", "email":
		var salt, expected []byte
		id, salt, expected, err = a.db.Password(ctx, a.workspace, lookup)
		actual, hashErr := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
		if hashErr != nil || err != nil || subtle.ConstantTimeCompare(actual, expected) != 1 {
			return "", ErrLogin
		}
		if action == "email" {
			if id != user.ID {
				return "", ErrLogin
			}
			return previous, a.db.UpdateEmail(WithPermissions(ctx, Permissions{Identity: user}), a.workspace, user, email, digest(previous))
		}
	default:
		return "", ErrEntry
	}
	if err != nil {
		return "", err
	}
	token := rand.Text() + rand.Text()
	return token, a.db.Login(ctx, id, digest(token), digest(previous))
}

type permissionKey struct{}

func WithPermissions(ctx context.Context, p Permissions) context.Context {
	return context.WithValue(ctx, permissionKey{}, p)
}
func Rights(ctx context.Context) Permissions {
	p, _ := ctx.Value(permissionKey{}).(Permissions)
	return p
}
func (a *Access) Current(ctx context.Context, token string, includeAccount bool) (Permissions, error) {
	var who Identity
	if token != "" {
		var err error
		who, err = a.db.Identify(ctx, a.workspace, digest(token))
		if err != nil {
			return Permissions{}, err
		}
	}
	if includeAccount {
		return a.db.Permissions(ctx, a.workspace, who)
	}
	if who.ID == "" {
		return Permissions{}, nil
	}
	return a.db.RequestRights(ctx, a.workspace, who)
}
func (a *Access) CanPlay(ctx context.Context, id string) bool {
	g, err := a.db.GetGame(ctx, a.workspace, id)
	p := Rights(ctx)
	if g.EloHidden && g.State.Outcome != nil && !p.Event(g.State.EventID, "publish") {
		return false
	}
	return err == nil && !g.State.Excluded && p.GameAllowed(g.State.EventID, g.State.Table, g.State.Outcome != nil, g.JudgeID)
}
func (a *Access) Change(ctx context.Context, c Change) error {
	p := Rights(ctx)
	if p.ID == "" || c.Target == "" {
		return ErrGameForbidden
	}
	club := c.Scope == "club"
	if c.Action == "grant" || c.Action == "revoke" {
		if c.Player == p.ID {
			return ErrGameForbidden
		}
		if !p.canAssign(c.Scope, c.Target, c.Role) {
			return ErrGameForbidden
		}
		if c.Player == "" {
			return ErrEntry
		}
		return a.db.ChangeAccess(ctx, a.workspace, c)
	}
	if !club {
		return ErrEntry
	}
	manager := p.CanReviewClub(c.Target)
	switch c.Action {
	case "kick":
		if c.Player == "" || c.Player == p.ID || !p.Club(c.Target, "remove") {
			return ErrGameForbidden
		}
		return a.db.LeaveClub(ctx, a.workspace, c.Target, c.Player, "")
	case "leave":
		return a.db.LeaveClub(ctx, a.workspace, c.Target, p.ID, c.Player)
	case "withdraw":
		c.Player = p.ID
	case "apply":
		c.Player = p.ID
		if p.ClubID != "" {
			return ErrEntry
		}
	case "accept", "reject":
		if !manager {
			return ErrGameForbidden
		}
	default:
		return ErrEntry
	}
	return a.db.ChangeAccess(ctx, a.workspace, c)
}
func (p Permissions) CanManagePlayer(id, club string) bool {
	return p.Site("profiles") || (p.ID != "" && p.ID == id && club == p.ClubID)
}

func (a *Access) Delete(ctx context.Context, scope, id string) error {
	p := Rights(ctx)
	if p.ID == "" || id == "" || !(scope == "club" && p.Clubs[id] || scope == "event" && p.Event(id, "delete")) {
		return ErrGameForbidden
	}
	return a.db.DeleteEntry(ctx, a.workspace, scope, id, p.Identity)
}

// Reviewing applications does not grant ownership or staff assignment rights.
func (p Permissions) CanReviewClub(id string) bool {
	return p.Club(id, "review")
}

func (p Permissions) CanOrganize(event string) bool {
	return p.Manage[event] || p.Organizer[event]
}
func (p Permissions) canAssign(scope, target, role string) bool {
	switch scope {
	case "club":
		return role == "judge" && p.Clubs[target]
	case "rating":
		return role == "judge" && p.Manage[target]
	case "tournament":
		if role == "organizer" {
			return p.Manage[target]
		}
		return (role == "judge" || role == "operator") && p.Manage[target]
	}
	return false
}
