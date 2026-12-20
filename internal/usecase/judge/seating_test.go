package judge

import (
	"reflect"
	"strconv"
	"testing"
)

func TestCopySeating(t *testing.T) {
	previous := NewState()
	previous.Players[2].Name = "Guest"
	previous.Players[2].Role = "don"
	previous.Players[2].Fouls = 3
	previous.Players[2].Status = "killed"
	previous.Players[4].Name = "Player"
	previous.Players[4].ProfileID = "id"
	previous.Players[4].Alias = "alias"
	previous.Players[4], previous.Players[2] = previous.Players[2], previous.Players[4]
	current := NewState()
	current.Players[0].Name = "Old"
	if err := current.CopySeating(previous.Players, false); err != ErrConfirmation || current.Players[0].Name != "Old" {
		t.Fatal("overwrote seating without confirmation")
	}
	if err := current.CopySeating(previous.Players, true); err != nil {
		t.Fatal(err)
	}
	expected := NewState()
	expected.Players[2].Name = "Player"
	expected.Players[2].ProfileID = "id"
	expected.Players[2].Alias = "alias"
	expected.Players[4].Name = "Guest"
	expected.Days[0].Opener = 3
	if !reflect.DeepEqual(current, expected) {
		t.Fatal("expected identities in display order with fresh game state")
	}
	current.ActivityStarted = true
	if err := current.CopySeating(previous.Players, true); err != ErrSeatingStarted {
		t.Fatal("replaced active seating")
	}
}

func TestCopyTournamentSeatingProtectsPublishedRoster(t *testing.T) {
	current, previous := NewState(), NewState()
	current.Round = 2
	for i := range current.Players {
		p := &current.Players[i]
		p.ProfileID = strconv.Itoa(i + 1)
		p.Name = "Player " + p.ProfileID
		previous.Players[seats-i-1] = *p
	}
	previous.Players[0].ProfileID = "other-table"
	if err := current.CopySeating(previous.Players, true); err != ErrDifferentRoster {
		t.Fatal("accepted player from another table")
	}
	previous.Players[0].ProfileID = "10"
	if err := current.CopySeating(previous.Players, true); err != nil || current.Players[0].ProfileID != "10" {
		t.Fatal("could not restore table order")
	}
}
