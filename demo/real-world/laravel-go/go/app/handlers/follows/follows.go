// Package follows is the port of FollowController: store, destroy.
package follows

import (
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/conduit"
)

func change(r *web.Request, query string) *web.Response {
	username, user := r.PathValue("username"), conduit.UserID(r)
	ids, err := db.Select[string](r, `select "id" from "users" where "username" = ? limit 1`, username)
	if err != nil {
		return conduit.ServerError()
	}
	if len(ids) == 0 {
		return conduit.Message(404, "User (username: "+username+") could not be found.")
	}
	if n, err := db.SelectOne[int64](r, `select count(*) from "users" where "id" = ?`, user); err != nil || n == 0 {
		return conduit.ServerError()
	}
	if _, err := db.Exec(r, query, user, ids[0]); err != nil {
		return conduit.ServerError()
	}
	p, err := conduit.ProfileByUsername(r, username, user)
	if err != nil || p == nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Profile *conduit.Profile `json:"profile"`
	}{p})
}

// Store is makeFollow.
func Store(r *web.Request) *web.Response {
	return change(r, `insert into "follows" ("follower_id", "followee_id") values (?, ?) on conflict ("follower_id", "followee_id") do update set "follower_id" = "excluded"."follower_id", "followee_id" = "excluded"."followee_id"`)
}

// Destroy is unfollow.
func Destroy(r *web.Request) *web.Response {
	return change(r, `delete from "follows" where "follower_id" = ? and "followee_id" = ?`)
}
