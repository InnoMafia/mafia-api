package usecase

import "testing"

func TestSocialLink(t *testing.T) {
	for input, want := range map[string]string{"": "", "  ": "", " t.me/club ": "https://t.me/club", "http://t.me/+invite": "https://t.me/+invite", "https://t.me/example?start=1": "https://t.me/example?start=1"} {
		if got, err := socialLink(input, "t.me"); err != nil || got != want {
			t.Errorf("%q => %q, %v", input, got, err)
		}
	}
	for _, s := range []string{"https://t.me", "javascript:alert(1)", "https://t.me.example.org/club", "https://other@t.me/club", "https://vk.com/group", "https://t.me/foo bar"} {
		if _, err := socialLink(s, "t.me"); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
