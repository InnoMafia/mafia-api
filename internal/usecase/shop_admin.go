package usecase

import (
	"crypto/rand"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

type ShopSetting struct {
	Deleted    bool   `json:"deleted"`
	FrameStyle string `json:"frameStyle"`
	Title      string `json:"title"`
	Price      int    `json:"price"`
	Color      string `json:"color"`
	Hidden     bool   `json:"hidden"`
	Revision   int    `json:"revision"`
}
type ShopChange struct {
	Setting    ShopSetting
	Image      []byte
	ResetImage bool
	IDs        []string
	Amount     int
	Expected   *int
	RequestID  string
}

func DefaultCatalog() map[string]ShopSetting {
	out := make(map[string]ShopSetting)
	for _, p := range premium {
		out[p.Category+":"+p.Key] = ShopSetting{Price: p.Price}
	}
	for _, p := range clubStyles() {
		if p.Price > 0 {
			out["club:"+p.Key] = ShopSetting{Price: p.Price}
		}
	}
	return out
}

var customKey = regexp.MustCompile("^custom_[A-Za-z0-9]{26}$")

func validCategory(kind string) bool {
	return kind == "background" || kind == "club" || kind == "frame" || kind == "nicknameColor"
}

var shopColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var operationKey = regexp.MustCompile("^[a-zA-Z0-9_-]{16,64}$")

func (c *AdminCommand) validateShop() error {
	if c.Action == "createItem" {
		if !validCategory(c.Target) || c.Revision != 0 {
			return ErrEntry
		}
		c.Target += ":custom_" + rand.Text()
	}
	kind, key, _ := strings.Cut(c.Target, ":")
	if c.Action == "deleteItem" || c.Action == "restoreItem" {
		if c.Revision < 0 || !validCategory(kind) {
			return ErrEntry
		}
		if _, ok := DefaultCatalog()[c.Target]; !ok && !customKey.MatchString(key) {
			return ErrEntry
		}
		return nil
	}
	if c.Action != "walletHistory" && json.Unmarshal([]byte(c.Value), &c.ShopChange) != nil {
		return ErrEntry
	}
	if c.Action == "createItem" || c.Action == "configureItem" {
		custom := customKey.MatchString(key)
		if !validCategory(kind) || custom && c.Action == "configureItem" && c.Revision == 0 {
			return ErrEntry
		}
		s := &c.Setting
		s.Title = strings.TrimSpace(s.Title)
		if _, ok := DefaultCatalog()[c.Target]; !ok && !custom || !validText(s.Title, 1, 40) || s.Price < 1 || s.Price > 1000000 || c.Revision < 0 {
			return ErrEntry
		}
		if custom && kind == "frame" {
			if !slices.Contains([]string{"solid", "double", "dashed", "dotted", "glow"}, s.FrameStyle) {
				return ErrEntry
			}
		} else if s.FrameStyle != "" {
			return ErrEntry
		}
		if kind == "background" || kind == "club" {
			if custom && c.ResetImage || c.Action == "createItem" && len(c.Image) == 0 {
				return ErrEntry
			}
			if s.Color != "" || c.ResetImage && len(c.Image) > 0 {
				return ErrEntry
			}
			data, err := prepareImage(c.Image)
			c.Image = data
			return err
		}
		if custom && s.Color == "" || len(c.Image) > 0 || c.ResetImage || s.Color != "" && !shopColor.MatchString(s.Color) {
			return ErrEntry
		}
		return nil
	}
	if kind != "player" && kind != "club" {
		return ErrEntry
	}
	if c.Action == "wallets" {
		if kind != c.Target || len(c.IDs) < 1 || len(c.IDs) > 10 {
			return ErrEntry
		}
		for _, id := range c.IDs {
			if len(id) == 0 || len(id) > 100 {
				return ErrEntry
			}
		}
		return nil
	}
	if key == "" || len(key) > 100 {
		return ErrEntry
	}
	if c.Action == "adjustWallet" {
		if !validText(c.Reason, 3, 300) {
			return ErrReason
		}
		if c.Expected == nil || c.Amount == 0 || c.Amount > 1000000 || c.Amount < -1000000 || !operationKey.MatchString(c.RequestID) {
			return ErrEntry
		}
	}
	return nil
}

// Keep original ordering, then append custom offers in a stable order.
func customOffers(catalog map[string]ShopSetting) []string {
	var ids []string
	for id := range catalog {
		if _, key, _ := strings.Cut(id, ":"); customKey.MatchString(key) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Removed items can still be equipped by their owners.
func (s *PlayerShop) ApplyCatalog(catalog map[string]ShopSetting) {
	items := make([]ProfileItem, 0, len(catalog))
	add := func(kind, key string) {
		setting, ok := catalog[kind+":"+key]
		owned := s.owned[[2]string{kind, key}]
		if !ok || setting.Price <= 0 || (setting.Hidden || setting.Deleted) && !owned {
			return
		}
		items = append(items, ProfileItem{Category: kind, Key: key, Price: setting.Price, Owned: owned})
	}
	for _, item := range premium {
		add(item.Category, item.Key)
	}
	for _, id := range customOffers(catalog) {
		kind, key, _ := strings.Cut(id, ":")
		if kind != "club" && validCategory(kind) {
			add(kind, key)
		}
	}
	s.Items = items
}

func (t *Treasury) ApplyCatalog(catalog map[string]ShopSetting) {
	styles := []ClubStyle{{Key: "none", Owned: true, Active: t.activeStyle == "none"}}
	add := func(key string) {
		setting, ok := catalog["club:"+key]
		owned := t.purchased[key] > 0
		if !ok || setting.Price <= 0 || (setting.Hidden || setting.Deleted) && !owned {
			return
		}
		styles = append(styles, ClubStyle{Key: key, Price: setting.Price, Owned: owned, Active: key == t.activeStyle})
	}
	for _, key := range backgroundKeys {
		add(key)
	}
	for _, id := range customOffers(catalog) {
		if key, ok := strings.CutPrefix(id, "club:"); ok {
			add(key)
		}
	}
	t.Styles = styles
}
