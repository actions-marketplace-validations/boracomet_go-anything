// Package articles is the port of ArticleController: list, feed, show, store, update, destroy.
package articles

import (
	"context"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/conduit"
)

var listRules = []conduit.Rule{
	{Key: "tag", Rules: []string{"nullable", "string", "max:20"}},
	{Key: "author", Rules: []string{"nullable", "string", "max:50"}},
	{Key: "favorited", Rules: []string{"nullable", "string", "max:50"}},
	{Key: "limit", Rules: []string{"nullable", "int", "between:0,50"}},
	{Key: "offset", Rules: []string{"nullable", "int", "min:0"}},
}

var feedRules = []conduit.Rule{
	{Key: "limit", Rules: []string{"nullable", "int", "between:0,50"}},
	{Key: "offset", Rules: []string{"nullable", "int", "min:0"}},
}

// intval is PHP's intval of a query value: the leading integer, 0 for none or null.
func intval(v any) int64 {
	s, _ := v.(string)
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || end == 0 && (s[end] == '-' || s[end] == '+')) {
		end++
	}
	n, _ := strconv.ParseInt(s[:end], 10, 64)
	return n
}

func str(data map[string]any, key string) (string, bool) {
	v, ok := data[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// Index is listArticles: the slugs that match the filters, then a page of them.
func Index(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, listRules); bad != nil {
		return bad.Response()
	}
	limit, offset := int64(20), int64(0)
	if _, ok := in["limit"]; ok {
		limit, offset = intval(in["limit"]), intval(in["offset"])
	}
	// The query the original's builder writes, ambiguous `slug` and all: with a tag or a
	// favorited filter SQLite refuses it, and the original answers 500.
	query := `select distinct "vw_articles"."slug" from "vw_articles"`
	var args, whereArgs []any
	where := ""
	if author, ok := str(in, "author"); ok {
		where, whereArgs = ` where "author_username" = ?`, []any{author}
	}
	if favorited, ok := str(in, "favorited"); ok {
		query += ` inner join "vw_favorites" on "vw_articles"."slug" = "vw_favorites"."slug" and "vw_favorites"."username" = ?`
		args = append(args, favorited)
	}
	if tag, ok := str(in, "tag"); ok {
		query += ` inner join "tags" on "vw_articles"."slug" = "tags"."slug" and "tags"."name" = ?`
		args = append(args, tag)
	}
	query += where
	args = append(args, whereArgs...)
	query += ` order by "slug" asc`
	return page(r, query, args, limit, offset)
}

func page(r *web.Request, query string, args []any, limit, offset int64) *web.Response {
	slugs, err := db.Select[string](r, query, args...)
	if err != nil {
		return conduit.ServerError()
	}
	articles, err := conduit.ArticleList(r, slugs, conduit.UserID(r), limit, offset)
	if err != nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Articles      []conduit.ArticleForList `json:"articles"`
		ArticlesCount int                      `json:"articlesCount"`
	}{articles, len(slugs)})
}

// Feed is feedArticles: the articles of the authors the user follows.
func Feed(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, feedRules); bad != nil {
		return bad.Response()
	}
	limit, offset := int64(20), int64(0)
	if _, ok := in["limit"]; ok {
		limit = intval(in["limit"])
	}
	if _, ok := in["offset"]; ok {
		offset = intval(in["offset"])
	}
	return page(r, `select distinct "vw_articles"."slug" from "vw_articles" inner join "follows" on "vw_articles"."author_id" = "follows"."followee_id" and "follows"."follower_id" = ? order by "slug" asc`, []any{conduit.UserID(r)}, limit, offset)
}

// Show is getSingleArticle.
func Show(r *web.Request) *web.Response {
	a, err := conduit.SingleArticleOf(r, r.PathValue("slug"), conduit.UserID(r))
	switch {
	case err != nil:
		return conduit.ServerError()
	case a == nil:
		return conduit.Message(404, "article not found")
	}
	return conduit.JSON(200, struct {
		Article *conduit.SingleArticle `json:"article"`
	}{a})
}

var storeRules = []conduit.Rule{
	{Key: "article.title", Rules: []string{"required", "string", "max:200"}},
	{Key: "article.description", Rules: []string{"required", "string", "max:500"}},
	{Key: "article.body", Rules: []string{"required", "string", "max:2000"}},
	{Key: "article.tagList", Rules: []string{"required", "array"}},
	{Key: "article.tagList.*", Rules: []string{"required", "string", "max:20"}},
}

var updateRules = []conduit.Rule{
	{Key: "article.title", Rules: []string{"sometimes", "required", "string", "max:200"}},
	{Key: "article.description", Rules: []string{"sometimes", "required", "string", "max:500"}},
	{Key: "article.body", Rules: []string{"sometimes", "required", "string", "max:2000"}},
	{Key: "article.tagList", Rules: []string{"sometimes", "required", "array"}},
	{Key: "article.tagList.*", Rules: []string{"sometimes", "required", "string", "max:20"}},
}

type article struct {
	slug, title, description, body, createdAt, updatedAt, authorID string
	tags                                                           []string
}

// tagsOf is the list as the original keeps it: the values of the array, in its order.
func tagsOf(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, t := range x {
			s, _ := t.(string)
			out = append(out, s)
		}
	case map[string]any:
		for _, t := range x {
			s, _ := t.(string)
			out = append(out, s)
		}
	}
	return out
}

// save is ArticleRepositoryImpl::saveArticle: the tags are deleted and written again.
func save(ctx context.Context, a article) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `delete from "tags" where "slug" = ?`, a.slug); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `insert into "articles" ("author_id", "body", "created_at", "description", "slug", "title", "updated_at") values (?, ?, ?, ?, ?, ?, ?) on conflict ("slug") do update set "author_id" = "excluded"."author_id", "body" = "excluded"."body", "created_at" = "excluded"."created_at", "description" = "excluded"."description", "slug" = "excluded"."slug", "title" = "excluded"."title", "updated_at" = "excluded"."updated_at"`,
			a.authorID, a.body, a.createdAt, a.description, a.slug, a.title, a.updatedAt); err != nil {
			return err
		}
		for i, t := range a.tags {
			if _, err := db.Exec(ctx, `insert into "tags" ("name", "slug", "sort") values (?, ?, ?)`, t, a.slug, i); err != nil {
				return err
			}
		}
		return nil
	})
}

func answer(r *web.Request, slug string) *web.Response {
	a, err := conduit.SingleArticleOf(r, slug, conduit.UserID(r))
	if err != nil || a == nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Article *conduit.SingleArticle `json:"article"`
	}{a})
}

// Store is postArticle: the body is stored HTML-escaped, the slug is a UUIDv7.
func Store(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, storeRules); bad != nil {
		return bad.Response()
	}
	user := conduit.UserID(r)
	if n, err := db.SelectOne[int64](r, `select count(*) from "users" where "id" = ?`, user); err != nil || n == 0 {
		return conduit.ServerError()
	}
	title, _ := conduit.Get(in, "article.title")
	description, _ := conduit.Get(in, "article.description")
	body, _ := conduit.Get(in, "article.body")
	tags, _ := conduit.Get(in, "article.tagList")
	now := conduit.Now()
	a := article{slug: conduit.UUID7(), title: title.(string), description: description.(string), body: conduit.HTMLSpecialChars(body.(string)),
		createdAt: now, updatedAt: now, authorID: user, tags: tagsOf(tags)}
	if err := save(r, a); err != nil {
		return conduit.ServerError()
	}
	return answer(r, a.slug)
}

// Update is updateArticle. The original reads an article's tags with `where('slug')` (no value),
// so it always starts from no tags: an update that leaves tagList out deletes them. The port
// keeps that.
func Update(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, updateRules); bad != nil {
		return bad.Response()
	}
	slug := r.PathValue("slug")
	rows, err := db.Select[struct {
		Slug        string `db:"slug"`
		Title       string `db:"title"`
		Description string `db:"description"`
		Body        string `db:"body"`
		CreatedAt   string `db:"created_at"`
		UpdatedAt   string `db:"updated_at"`
		AuthorID    string `db:"author_id"`
	}](r, `select * from "articles" where "slug" = ? limit 1`, slug)
	if err != nil {
		return conduit.ServerError()
	}
	if len(rows) == 0 {
		return conduit.Message(404, "article (slug: "+slug+") does not exist")
	}
	row := rows[0]
	a := article{slug: row.Slug, title: row.Title, description: row.Description, body: row.Body,
		createdAt: dbTime(row.CreatedAt), updatedAt: dbTime(row.UpdatedAt), authorID: row.AuthorID}
	now := conduit.Now()
	if v, ok := conduit.Get(in, "article.title"); ok && v != a.title {
		a.title, a.updatedAt = v.(string), now
	}
	if v, ok := conduit.Get(in, "article.description"); ok && v != a.description {
		a.description, a.updatedAt = v.(string), now
	}
	if v, ok := conduit.Get(in, "article.body"); ok && v != a.body {
		a.body, a.updatedAt = conduit.HTMLSpecialChars(v.(string)), now
	}
	if v, ok := conduit.Get(in, "article.tagList"); ok {
		if tags := tagsOf(v); len(tags) > 0 {
			a.tags, a.updatedAt = tags, now
		}
	}
	if err := save(r, a); err != nil {
		return conduit.ServerError()
	}
	return answer(r, slug)
}

// dbTime is a stored time written back as the original writes it (Carbon to Y-m-d H:i:s).
func dbTime(s string) string {
	iso := conduit.ISO(s)
	if len(iso) >= 19 {
		return iso[:10] + " " + iso[11:19]
	}
	return s
}

// Destroy is deleteArticle: favorites, comments, tags, then the article; [] whether or not there
// was one.
func Destroy(r *web.Request) *web.Response {
	slug := r.PathValue("slug")
	err := db.Transaction(r, func(ctx context.Context) error {
		for _, q := range []string{`delete from "favorites" where "slug" = ?`, `delete from "comments" where "slug" = ?`, `delete from "tags" where "slug" = ?`, `delete from "articles" where "slug" = ?`} {
			if _, err := db.Exec(ctx, q, slug); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, []any{})
}

// Tags is getTags.
func Tags(r *web.Request) *web.Response {
	names, err := db.Select[string](r, `select distinct "name" from "tags" order by "name" asc`)
	if err != nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		Tags []string `json:"tags"`
	}{names})
}

// CanChange is the canUpdateArticle and canDeleteArticle policy: only its author changes an
// article; an article that is not there passes.
var CanChange = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
	rows, err := db.Select[string](r, `select "author_id" from "articles" where "slug" = ? limit 1`, r.PathValue("slug"))
	if err != nil {
		return conduit.ServerError()
	}
	if len(rows) == 1 && rows[0] != conduit.UserID(r) {
		return conduit.Forbidden()
	}
	return next(r)
})
