// Package auth is the contract between the accounts module, which signs panel users in, and the modules
// whose handlers need to know who is asking. Accounts puts a User in the request context; others read it.
package auth

import (
	"context"
	"net/http"
	"slices"

	"github.com/austeralabs/transitloom/internal/platform/httpx"
)

const (
	RoleAdmin  = "admin"  // sees and changes everything in its city
	RoleEditor = "editor" // only the feeds it is given
)

type User struct {
	ID     string
	CityID string
	Email  string
	Role   string
	// FeedIDs are the feeds an editor may change; empty for an admin, who may change all.
	FeedIDs []string
}

func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }

// CanEditFeed reports whether the user may change the feed.
func (u *User) CanEditFeed(feedID string) bool {
	return u.IsAdmin() || slices.Contains(u.FeedIDs, feedID)
}

type key struct{}

func WithUser(ctx context.Context, u *User) context.Context { return context.WithValue(ctx, key{}, u) }

// UserFrom returns the signed-in user. Behind a RequireUser middleware it is never nil.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(key{}).(*User)
	return u
}

// NoPermission is the answer for a user whose role does not allow the action.
func NoPermission(w http.ResponseWriter) {
	httpx.Forbidden(w, "You do not have permission for this. Ask the city administrator.")
}

// AdminOnly wraps a handler that only admins may call; it must sit behind the accounts module's RequireUser.
func AdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFrom(r.Context()); u == nil || !u.IsAdmin() {
			NoPermission(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}
