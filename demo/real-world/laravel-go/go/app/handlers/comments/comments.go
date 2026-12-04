// Package comments is the port of CommentController: index, store, destroy.
package comments

import (
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/conduit"
)

type commentRow struct {
	ID        string `db:"id"`
	Body      string `db:"body"`
	CreatedAt string `db:"created_at"`
	UpdatedAt string `db:"updated_at"`
	AuthorID  string `db:"author_id"`
}

func list(r *web.Request, query string, args ...any) ([]conduit.Comment, error) {
	rows, err := db.Select[commentRow](r, query, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := map[string]bool{}
	for _, c := range rows {
		if !seen[c.AuthorID] {
			seen[c.AuthorID] = true
			ids = append(ids, c.AuthorID)
		}
	}
	profiles, err := conduit.Profiles(r, ids, conduit.UserID(r))
	if err != nil {
		return nil, err
	}
	out := []conduit.Comment{}
	for _, c := range rows {
		out = append(out, conduit.Comment{ID: c.ID, Body: c.Body, CreatedAt: conduit.ISO(c.CreatedAt), UpdatedAt: conduit.ISO(c.UpdatedAt), Author: profiles[c.AuthorID]})
	}
	return out, nil
}

// Index is getComments, oldest first.
func Index(r *web.Request) *web.Response {
	comments, err := list(r, `select "comments".*, users.username AS author_username from "comments" inner join "users" on "comments"."author_id" = "users"."id" where "comments"."slug" = ? order by "comments"."created_at" asc`, r.PathValue("slug"))
	if err != nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Comments []conduit.Comment `json:"comments"`
	}{comments})
}

var rules = []conduit.Rule{{Key: "comment.body", Rules: []string{"required", "string", "max:300"}}}

// Store is postComment; a missing article is the original's uncaught ArticleNotFoundException.
func Store(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, rules); bad != nil {
		return bad.Response()
	}
	slug, user := r.PathValue("slug"), conduit.UserID(r)
	if n, err := db.SelectOne[int64](r, `select count(*) from "articles" where "slug" = ?`, slug); err != nil || n == 0 {
		return conduit.ServerError()
	}
	if n, err := db.SelectOne[int64](r, `select count(*) from "users" where "id" = ?`, user); err != nil || n == 0 {
		return conduit.ServerError()
	}
	body, _ := conduit.Get(in, "comment.body")
	id, now := conduit.UUID7(), conduit.Now()
	if _, err := db.Exec(r, `insert into "comments" ("author_id", "body", "created_at", "id", "slug", "updated_at") values (?, ?, ?, ?, ?, ?) on conflict ("id") do update set "author_id" = "excluded"."author_id", "body" = "excluded"."body", "created_at" = "excluded"."created_at", "id" = "excluded"."id", "slug" = "excluded"."slug", "updated_at" = "excluded"."updated_at"`,
		user, body, now, id, slug, now); err != nil {
		return conduit.ServerError()
	}
	comments, err := list(r, `select * from "comments" where "id" = ? limit 1`, id)
	if err != nil || len(comments) != 1 {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Comment conduit.Comment `json:"comment"`
	}{comments[0]})
}

// Destroy is deleteComment: [] whether or not there was one.
func Destroy(r *web.Request) *web.Response {
	if _, err := db.Exec(r, `delete from "comments" where "id" in (?)`, r.PathValue("commentId")); err != nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, []any{})
}

// CanDelete is the canDeleteComment policy: only its author deletes a comment; a comment that
// is not there passes.
var CanDelete = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
	rows, err := db.Select[string](r, `select "author_id" from "comments" where "id" = ? limit 1`, r.PathValue("commentId"))
	if err != nil {
		return conduit.ServerError()
	}
	if len(rows) == 1 && rows[0] != conduit.UserID(r) {
		return conduit.Forbidden()
	}
	return next(r)
})
