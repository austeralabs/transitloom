package accounts

import (
	"errors"
	"testing"

	"github.com/austeralabs/transitloom/internal/platform/ids"
)

func TestUsersListsOnlyTheCity(t *testing.T) {
	m, _ := newModule(t)
	city, other := ids.New(), ids.New()
	feed := ids.New()
	if _, err := m.CreateUser(t.Context(), city, "b@test.org", "editor", []string{feed}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateUser(t.Context(), city, "a@test.org", "admin", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateUser(t.Context(), other, "c@test.org", "admin", nil); err != nil {
		t.Fatal(err)
	}

	list, err := m.Users(t.Context(), city)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Email != "a@test.org" || list[1].Email != "b@test.org" {
		t.Fatalf("users: %+v", list)
	}
	if len(list[1].FeedIDs) != 1 || list[1].FeedIDs[0] != feed || list[0].FeedIDs == nil {
		t.Fatalf("feeds: %+v", list)
	}
}

func TestChangeUserReturnsBeforeAndClosingEndsSessions(t *testing.T) {
	m, _ := newModule(t)
	city := ids.New()
	if err := m.CreateUserWithPassword(t.Context(), city, "d@test.org", password); err != nil {
		t.Fatal(err)
	}
	list, _ := m.Users(t.Context(), city)
	id := list[0].ID
	token, err := m.login(t.Context(), "d@test.org", password)
	if err != nil {
		t.Fatal(err)
	}

	before, err := m.ChangeUser(t.Context(), city, id, "editor", []string{ids.New()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if before.Role != "admin" || before.Disabled || before.Email != "d@test.org" {
		t.Fatalf("before: %+v", before)
	}
	if u, _ := m.userForToken(t.Context(), token); u != nil {
		t.Fatal("session survived closing the account")
	}
	if _, err := m.login(t.Context(), "d@test.org", password); !errors.Is(err, errRefused) {
		t.Fatalf("closed account signed in: %v", err)
	}
}

func TestChangeUserOtherCityIsNotFound(t *testing.T) {
	m, _ := newModule(t)
	city := ids.New()
	if _, err := m.CreateUser(t.Context(), city, "e@test.org", "admin", nil); err != nil {
		t.Fatal(err)
	}
	list, _ := m.Users(t.Context(), city)
	if _, err := m.ChangeUser(t.Context(), ids.New(), list[0].ID, "editor", nil, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := m.ResetUserPassword(t.Context(), ids.New(), list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reset err = %v", err)
	}
}

func TestResetUserPasswordEndsOldSessionsAndUnlocks(t *testing.T) {
	m, _ := newModule(t)
	city := ids.New()
	if err := m.CreateUserWithPassword(t.Context(), city, "f@test.org", password); err != nil {
		t.Fatal(err)
	}
	list, _ := m.Users(t.Context(), city)
	token, err := m.login(t.Context(), "f@test.org", password)
	if err != nil {
		t.Fatal(err)
	}

	email, replacement, err := m.ResetUserPassword(t.Context(), city, list[0].ID)
	if err != nil || email != "f@test.org" {
		t.Fatalf("reset: %q %v", email, err)
	}
	if u, _ := m.userForToken(t.Context(), token); u != nil {
		t.Fatal("old session survived the reset")
	}
	if _, err := m.login(t.Context(), "f@test.org", password); !errors.Is(err, errRefused) {
		t.Fatal("old password still works")
	}
	if _, err := m.login(t.Context(), "f@test.org", replacement); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestHistorySplitsFeedsFromAccounts(t *testing.T) {
	m, _ := newModule(t)
	city, feed := ids.New(), ids.New()
	if err := m.Record(t.Context(), city, "a@test.org", &feed, "edit_stops", "s2", map[string]string{"name": "Yeni"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Record(t.Context(), city, "a@test.org", nil, "user_created", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Record(t.Context(), ids.New(), "x@test.org", nil, "user_created", "other", nil); err != nil {
		t.Fatal(err)
	}

	feedRows, err := m.FeedHistory(t.Context(), city, feed, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(feedRows) != 1 || feedRows[0].Action != "edit_stops" || feedRows[0].Target == nil || *feedRows[0].Target != "s2" ||
		feedRows[0].Details == nil {
		t.Fatalf("feed history: %+v", feedRows)
	}

	accountRows, err := m.AccountHistory(t.Context(), city, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountRows) != 1 || accountRows[0].Target != nil || accountRows[0].Details != nil {
		t.Fatalf("account history: %+v", accountRows)
	}
}
