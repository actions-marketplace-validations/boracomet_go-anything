package conduit

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"time"

	"go.laravel.com/db"
)

// Profile, ArticleForList, SingleArticle, Comment and User are the original's read models, their
// fields in its order.
type Profile struct {
	Username  string  `json:"username"`
	Bio       *string `json:"bio"`
	Image     *string `json:"image"`
	Following bool    `json:"following"`
}

type ArticleForList struct {
	Slug           string   `json:"slug"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	TagList        []string `json:"tagList"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	Favorited      bool     `json:"favorited"`
	FavoritesCount int64    `json:"favoritesCount"`
	Author         Profile  `json:"author"`
}

type SingleArticle struct {
	Slug           string   `json:"slug"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	Body           string   `json:"body"`
	TagList        []string `json:"tagList"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	Favorited      bool     `json:"favorited"`
	FavoritesCount int64    `json:"favoritesCount"`
	Author         Profile  `json:"author"`
}

type Comment struct {
	ID        string  `json:"id"`
	Body      string  `json:"body"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	Author    Profile `json:"author"`
}

type User struct {
	Username string  `json:"username"`
	Email    string  `json:"email"`
	Token    string  `json:"token"`
	Bio      *string `json:"bio"`
	Image    *string `json:"image"`
}

// Now is how the original writes "now" (Carbon, UTC, to the second).
func Now() string { return time.Now().UTC().Format("2006-01-02 15:04:05") }

// ISO is a stored time as Carbon serializes it: 2024-09-12T08:00:00.000000Z.
func ISO(stored string) string {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339Nano} {
		if t, err := time.Parse(layout, stored); err == nil {
			return t.UTC().Format("2006-01-02T15:04:05.000000Z")
		}
	}
	return stored
}

// UUID7 is ramsey/uuid's Uuid::uuid7(): the time in milliseconds, then random bits.
func UUID7() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ms := uint64(time.Now().UnixMilli())
	var t [8]byte
	binary.BigEndian.PutUint64(t[:], ms<<16)
	copy(b[:6], t[:6])
	b[6] = 0x70 | b[6]&0x0f
	b[8] = 0x80 | b[8]&0x3f
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// HTMLSpecialChars is PHP's htmlspecialchars with its default flags.
func HTMLSpecialChars(s string) string {
	return strings.NewReplacer("&", "&amp;", `"`, "&quot;", "'", "&#039;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// nullable is a user id bound as the original binds a null current user.
func nullable(id string) any {
	if id == "" {
		return nil
	}
	return id
}

type profileRow struct {
	ID        string  `db:"id"`
	Username  string  `db:"username"`
	Bio       *string `db:"bio"`
	Image     *string `db:"image"`
	Following int64   `db:"following"`
}

const profileSelect = `select "users".*, CASE WHEN follows.followee_id IS NULL THEN FALSE ELSE TRUE END AS following from "users" left join "follows" on "users"."id" = "followee_id" and "follows"."follower_id" = ?`

func (p profileRow) profile() Profile {
	return Profile{Username: p.Username, Bio: p.Bio, Image: p.Image, Following: p.Following != 0}
}

// Profiles is ProfileQueryService::getProfiles, by user id.
func Profiles(ctx context.Context, ids []string, current string) (map[string]Profile, error) {
	out := map[string]Profile{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.Select[profileRow](ctx, profileSelect+` where "users"."id" in (?)`, nullable(current), db.In(ids))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = r.profile()
	}
	return out, nil
}

// ProfileByUsername is ProfileQueryService::getProfileByUsername; nil when there is no such user.
func ProfileByUsername(ctx context.Context, username, current string) (*Profile, error) {
	rows, err := db.Select[profileRow](ctx, profileSelect+` where "users"."username" = ? limit 1`, nullable(current), username)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	p := rows[0].profile()
	return &p, nil
}

type articleRow struct {
	Slug           string `db:"slug"`
	Title          string `db:"title"`
	Description    string `db:"description"`
	Body           string `db:"body"`
	CreatedAt      string `db:"created_at"`
	UpdatedAt      string `db:"updated_at"`
	AuthorID       string `db:"author_id"`
	FavoritesCount int64  `db:"favorites_count"`
	Favorited      int64  `db:"favorited"`
}

type tagRow struct {
	Slug string `db:"slug"`
	Name string `db:"name"`
	Sort int64  `db:"sort"`
}

// SingleArticleOf is ArticleQueryService::getSingleArticle; nil when there is no such article.
func SingleArticleOf(ctx context.Context, slug, current string) (*SingleArticle, error) {
	rows, err := db.Select[articleRow](ctx, `select "vw_articles".*, CASE WHEN favorites.user_id IS NULL THEN FALSE ELSE TRUE END AS favorited from "vw_articles" left join "favorites" on "vw_articles"."slug" = "favorites"."slug" and "favorites"."user_id" = ? where "vw_articles"."slug" = ? limit 1`, nullable(current), slug)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	a := rows[0]
	tags, err := db.Select[tagRow](ctx, `select * from "tags" where "slug" = ? order by "sort" asc`, slug)
	if err != nil {
		return nil, err
	}
	profiles, err := Profiles(ctx, []string{a.AuthorID}, current)
	if err != nil {
		return nil, err
	}
	author, ok := profiles[a.AuthorID]
	if !ok {
		return nil, errMissingProfile
	}
	names := []string{}
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return &SingleArticle{Slug: a.Slug, Title: a.Title, Description: a.Description, Body: a.Body, TagList: names,
		CreatedAt: ISO(a.CreatedAt), UpdatedAt: ISO(a.UpdatedAt), Favorited: a.Favorited != 0, FavoritesCount: a.FavoritesCount, Author: author}, nil
}

var errMissingProfile = errorString("profiles count is different from expected value (expected: 1, actual: 0)")

type errorString string

func (e errorString) Error() string { return string(e) }

// ArticleList is ArticleQueryService::getArticleListBySlugs.
func ArticleList(ctx context.Context, slugs []string, current string, limit, offset int64) ([]ArticleForList, error) {
	out := []ArticleForList{}
	where := `0 = 1`
	args := []any{nullable(current)}
	if len(slugs) > 0 {
		where = `"vw_articles"."slug" in (?)`
		args = append(args, db.In(slugs))
	}
	args = append(args, limit, offset)
	rows, err := db.Select[articleRow](ctx, `select "vw_articles".*, CASE WHEN favorites.user_id IS NULL THEN FALSE ELSE TRUE END AS favorited, users.username AS author_username from "vw_articles" inner join "users" on "users"."id" = "vw_articles"."author_id" left join "favorites" on "vw_articles"."slug" = "favorites"."slug" and "favorites"."user_id" = ? where `+where+` order by "vw_articles"."created_at" desc limit ? offset ?`, args...)
	if err != nil {
		return nil, err
	}
	var tags []tagRow
	if len(slugs) > 0 {
		if tags, err = db.Select[tagRow](ctx, `select * from "tags" where "slug" in (?)`, db.In(slugs)); err != nil {
			return nil, err
		}
	}
	var ids []string
	seen := map[string]bool{}
	for _, r := range rows {
		if !seen[r.AuthorID] {
			seen[r.AuthorID] = true
			ids = append(ids, r.AuthorID)
		}
	}
	profiles, err := Profiles(ctx, ids, current)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		var own []tagRow
		for _, t := range tags {
			if t.Slug == r.Slug {
				own = append(own, t)
			}
		}
		// usort by sort; a stable sort keeps the original's order among equal sorts.
		for i := 1; i < len(own); i++ {
			for j := i; j > 0 && own[j].Sort < own[j-1].Sort; j-- {
				own[j], own[j-1] = own[j-1], own[j]
			}
		}
		names := []string{}
		for _, t := range own {
			names = append(names, t.Name)
		}
		out = append(out, ArticleForList{Slug: r.Slug, Title: r.Title, Description: r.Description, TagList: names,
			CreatedAt: ISO(r.CreatedAt), UpdatedAt: ISO(r.UpdatedAt), Favorited: r.Favorited != 0, FavoritesCount: r.FavoritesCount, Author: profiles[r.AuthorID]})
	}
	return out, nil
}

// UserOf is UserQueryService::getByUserId, with a fresh token; nil when there is no such user.
func UserOf(ctx context.Context, id string) (*User, error) {
	rows, err := db.Select[struct {
		Username string  `db:"username"`
		Email    string  `db:"email"`
		Bio      *string `db:"bio"`
		Image    *string `db:"image"`
	}](ctx, `select * from "users" where "id" = ? limit 1`, id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	u := rows[0]
	return &User{Username: u.Username, Email: u.Email, Token: Token(ctx, id), Bio: u.Bio, Image: u.Image}, nil
}
