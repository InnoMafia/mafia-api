package usecase

import "testing"

func TestCatalogChanges(t *testing.T) {
	catalog := DefaultCatalog()
	if len(catalog) != 40 {
		t.Fatal(len(catalog))
	}
	catalog["background:moonlight"] = ShopSetting{Hidden: true, Price: 100}
	catalog["frame:orbit"] = ShopSetting{Price: 42}
	shop := NewPlayerShop(150, nil)
	shop.ApplyCatalog(catalog)
	if _, _, err := shop.Select(ProfileSelection{"background", "moonlight", 100}, nil); err == nil {
		t.Fatal("hidden item sold")
	}
	if _, _, err := shop.Select(ProfileSelection{"frame", "orbit", 30}, nil); err == nil {
		t.Fatal("obsolete price accepted")
	}
	if _, price, err := shop.Select(ProfileSelection{"frame", "orbit", 42}, nil); price != 42 || err != nil {
		t.Fatal(price, err)
	}
	shop = NewPlayerShop(150, []ProfileItem{{Category: "background", Key: "moonlight", Price: 50}})
	shop.ApplyCatalog(catalog)
	if _, price, err := shop.Select(ProfileSelection{"background", "moonlight", 0}, nil); price != 0 || err != nil || shop.Balance != 100 {
		t.Fatal(shop.Balance, price, err)
	}
}
func TestShopAdminOnly(t *testing.T) {
	for _, action := range []string{"createItem", "configureItem", "deleteItem", "restoreItem", "wallets", "adjustWallet", "walletHistory"} {
		if (Permissions{Extra: map[string][]string{"site": {"log", "users", "profiles", "games"}}}).AllowsAdmin(action) {
			t.Fatal(action)
		}
	}
}

func TestCustomOffers(t *testing.T) {
	c := AdminCommand{Action: "createItem", Target: "frame", Value: `{"setting":{"title":"Sky","price":8,"color":"#0077ff","frameStyle":"double"}}`}
	if err := c.validateShop(); err != nil {
		t.Fatal(err)
	}
	key := c.Target[len("frame:"):]
	if !customKey.MatchString(key) {
		t.Fatal(c.Target)
	}
	catalog := DefaultCatalog()
	catalog[c.Target] = c.Setting
	s := NewPlayerShop(10, nil)
	s.ApplyCatalog(catalog)
	choice := ProfileSelection{"frame", key, 8}
	look, cost, err := s.Select(choice, nil)
	paid := []ProfileItem{{Category: "frame", Key: key, Price: 8}}
	if err != nil || cost != 8 || look.Frame != key || look.CanEquip(nil) || !look.CanEquip(paid) {
		t.Fatal(err, cost, look)
	}
	c.Setting.Deleted = true
	catalog[c.Target] = c.Setting
	s.ApplyCatalog(catalog)
	if _, _, err = s.Select(choice, nil); err == nil {
		t.Fatal("deleted item sold")
	}
	s = NewPlayerShop(10, paid)
	s.ApplyCatalog(catalog)
	if _, cost, err = s.Select(choice, nil); cost != 0 || err != nil || s.Balance != 2 {
		t.Fatal(err, cost, s.Balance)
	}
	delete(catalog, c.Target)
	s.ApplyCatalog(catalog)
	if _, _, err = s.Select(choice, nil); err == nil {
		t.Fatal("missing item offered")
	}
	for _, bad := range []AdminCommand{
		{Action: "createItem", Target: "frame", Value: `{"setting":{"title":"X","price":1,"color":"#00ffaa","frameStyle":"url()"}}`},
		{Action: "createItem", Target: "background", Value: `{"setting":{"title":"X","price":1}}`},
		{Action: "createItem", Target: "nicknameColor", Value: `{"setting":{"title":"X","price":1}}`},
		{Action: "deleteItem", Target: "club:none"},
		{Action: "deleteItem", Target: "background:base"},
	} {
		if bad.validateShop() == nil {
			t.Fatal("unexpected success", bad)
		}
	}
}
