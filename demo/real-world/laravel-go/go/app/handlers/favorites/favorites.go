// Package favorites is the port of FavoriteController: store, destroy.
package favorites

import (
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/conduit"
)

// change checks the user and the article as Favorite::makeFavorite and UnfavoriteService do,
// runs the change, and answers the article.
func change(r *web.Request, query string) *web.Response {
	slug, user := r.PathValue("slug"), conduit.UserID(r)
	if n, err := db.SelectOne[int64](r, `select count(*) from "users" where "id" = ?`, user); err != nil || n == 0 {
		return conduit.ServerError()
	}
	if n, err := db.SelectOne[int64](r, `select count(*) from "articles" where "slug" = ?`, slug); err != nil {
		return conduit.ServerError()
	} else if n == 0 {
		return conduit.Message(404, "Article "+slug+" could not be found.")
	}
	if _, err := db.Exec(r, query, slug, user); err != nil {
		return conduit.ServerError()
	}
	a, err := conduit.SingleArticleOf(r, slug, user)
	if err != nil || a == nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Article *conduit.SingleArticle `json:"article"`
	}{a})
}

// Store is makeFavorite.
func Store(r *web.Request) *web.Response {
	return change(r, `insert into "favorites" ("slug", "user_id") values (?, ?) on conflict ("slug", "user_id") do update set "slug" = "excluded"."slug", "user_id" = "excluded"."user_id"`)
}

// Destroy is unfavorite.
func Destroy(r *web.Request) *web.Response {
	return change(r, `delete from "favorites" where "slug" = ? and "user_id" = ?`)
}
