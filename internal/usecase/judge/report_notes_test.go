package judge

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestReportNotes(t *testing.T) {
	s := NewState()
	a, b := 1, 2
	play(t, &s, Command{Type: "notes", Notes: "game"})
	play(t, &s, Command{Type: "addReport", ID: &a})
	play(t, &s, Command{Type: "night", Field: "shot", ID: &b})
	play(t, &s, Command{Type: "reportNotes", ID: &a, Notes: "manual"})
	play(t, &s, Command{Type: "reportNotes", ID: &b, Notes: "night"})
	play(t, &s, Command{Type: "reportPicks", ID: &b, Field: "red", Picks: []int{a}})
	play(t, &s, Command{Type: "reportPicks", ID: &b, Field: "red"})
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var saved State
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Notes != "game" || saved.report(a).Notes != "manual" || saved.report(b).Notes != "night" {
		t.Fatal("notes must stay with their own report")
	}
	play(t, &saved, Command{Type: "night", Field: "shot"})
	if saved.report(b) == nil || saved.report(b).Notes != "night" {
		t.Fatal("changed shot lost notes")
	}
	play(t, &saved, Command{Type: "reportNotes", ID: &b})
	if saved.report(b) != nil {
		t.Fatal("empty automatic report remained")
	}
	play(t, &saved, Command{Type: "deleteReport", ID: &a})
	if err := saved.Apply(Command{Type: "reportNotes", ID: &a, Notes: "late"}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatal("deleted report accepted notes")
	}
	play(t, &saved, Command{Type: "addReport", ID: &a})
	if saved.report(a).Notes != "" {
		t.Fatal("old notes reappeared")
	}
	play(t, &saved, Command{Type: "reportNotes", ID: &a, Notes: strings.Repeat("я", 2000)})
	if err := saved.Apply(Command{Type: "reportNotes", ID: &a, Notes: strings.Repeat("я", 2001)}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatal("oversized note accepted")
	}
}
