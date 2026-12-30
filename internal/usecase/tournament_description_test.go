package usecase

import (
	"strings"
	"testing"
)

func TestTournamentDescription(t *testing.T) {
	var s Schedule
	save := func(description string) error {
		var in TournamentInput
		in.Settings = TournamentSettings{Days: 1, Description: description}
		return s.apply("cup", "settings", in)
	}
	text := "Условия\n" + strings.Repeat("я", 992)
	if err := save("  " + text + "  "); err != nil || s.Settings.Description != text {
		t.Fatalf("valid description did not round-trip: %v", err)
	}
	for _, bad := range []string{text + "!", "bad\x00text"} {
		if err := save(bad); err == nil || s.Settings.Description != text {
			t.Fatal("invalid description accepted or previous value lost")
		}
	}
	if err := save(""); err != nil || s.Settings.Description != "" {
		t.Fatal("description was not cleared")
	}
}
