// Package users is the port of UserController: register, login, the current user and its
// settings.
package users

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"
	"golang.org/x/crypto/bcrypt"

	"app/conduit"
)

// cost is BCRYPT_ROUNDS of the original's .env.
const cost = 10

// hash is Hash::make: bcrypt, written with PHP's $2y$ prefix.
func hash(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", err
	}
	return "$2y$" + strings.TrimPrefix(string(h), "$2a$"), nil
}

func check(password, hashed string) bool {
	if rest, ok := strings.CutPrefix(hashed, "$2y$"); ok {
		hashed = "$2a$" + rest
	}
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(password)) == nil
}

func answer(r *web.Request, id string) *web.Response {
	u, err := conduit.UserOf(r, id)
	if err != nil || u == nil {
		return conduit.ServerError()
	}
	return conduit.JSON(200, struct {
		User *conduit.User `json:"user"`
	}{u})
}

func text(in map[string]any, key string) string {
	v, _ := conduit.Get(in, key)
	s, _ := v.(string)
	return s
}

var registerRules = []conduit.Rule{
	{Key: "user.username", Rules: []string{"required", "string", "max:200"}},
	{Key: "user.email", Rules: []string{"required", "max:200", "email"}},
	{Key: "user.password", Rules: []string{"required", "string", "between:4,200"}},
}

func exists(r *web.Request, column, value string) (bool, error) {
	n, err := db.SelectOne[int64](r, `select count(*) from "users" where "`+column+`" = ?`, value)
	return n > 0, err
}

type user struct {
	id, username, email, password, createdAt, updatedAt string
	bio, image                                          *string
}

// save is UserRepositoryImpl::saveUser, an upsert by id.
func save(r *web.Request, u user) error {
	_, err := db.Exec(r, `insert into "users" ("bio", "created_at", "email", "id", "image", "password", "updated_at", "username") values (?, ?, ?, ?, ?, ?, ?, ?) on conflict ("id") do update set "bio" = "excluded"."bio", "created_at" = "excluded"."created_at", "email" = "excluded"."email", "id" = "excluded"."id", "image" = "excluded"."image", "password" = "excluded"."password", "updated_at" = "excluded"."updated_at", "username" = "excluded"."username"`,
		u.bio, u.createdAt, u.email, u.id, u.image, u.password, u.updatedAt, u.username)
	return err
}

// Store is registerUser: a taken email, then a taken username, is a validation error.
func Store(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, registerRules); bad != nil {
		return bad.Response()
	}
	username, email := text(in, "user.username"), text(in, "user.email")
	if taken, err := exists(r, "email", email); err != nil {
		return conduit.ServerError()
	} else if taken {
		return conduit.Fail("user.email", "Email "+email+" is already taken.")
	}
	if taken, err := exists(r, "username", username); err != nil {
		return conduit.ServerError()
	} else if taken {
		return conduit.Fail("user.username", "Username "+username+" is already taken.")
	}
	hashed, err := hash(text(in, "user.password"))
	if err != nil {
		return conduit.ServerError()
	}
	now := conduit.Now()
	u := user{id: conduit.UUID7(), username: username, email: email, password: hashed, createdAt: now, updatedAt: now}
	if err := save(r, u); err != nil {
		return conduit.ServerError()
	}
	return answer(r, u.id)
}

var loginRules = []conduit.Rule{
	{Key: "user.email", Rules: []string{"required", "max:200", "email"}},
	{Key: "user.password", Rules: []string{"required", "string", "between:4,200"}},
}

// Login is login: an unknown email and a wrong password are the same 401.
func Login(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, loginRules); bad != nil {
		return bad.Response()
	}
	rows, err := db.Select[struct {
		ID       string `db:"id"`
		Password string `db:"password"`
	}](r, `select * from "users" where "email" = ? limit 1`, text(in, "user.email"))
	if err != nil {
		return conduit.ServerError()
	}
	if len(rows) == 0 || !check(text(in, "user.password"), rows[0].Password) {
		return conduit.Unauthorized("invalid credentials")
	}
	return answer(r, rows[0].ID)
}

// Show is getCurrentUser.
func Show(r *web.Request) *web.Response {
	u, err := conduit.UserOf(r, conduit.UserID(r))
	switch {
	case err != nil:
		return conduit.ServerError()
	case u == nil:
		return conduit.Message(404, "")
	}
	return conduit.JSON(200, struct {
		User *conduit.User `json:"user"`
	}{u})
}

var updateRules = []conduit.Rule{
	{Key: "user.username", Rules: []string{"sometimes", "required", "string", "max:200"}},
	{Key: "user.email", Rules: []string{"sometimes", "required", "max:200", "email"}},
	{Key: "user.password", Rules: []string{"sometimes", "required", "string", "between:4,200"}},
	{Key: "user.bio", Rules: []string{"nullable", "string", "max:200"}},
	{Key: "user.image", Rules: []string{"nullable", "string", "max:200"}},
}

func same(a *string, v any) bool {
	s, ok := v.(string)
	if a == nil {
		return v == nil
	}
	return ok && s == *a
}

func ptr(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// Update is updateSettings: each attribute given and different changes, and moves updated_at;
// a password given is hashed again even when it is the same.
func Update(r *web.Request) *web.Response {
	in := conduit.Input(r)
	if bad := conduit.Validate(in, updateRules); bad != nil {
		return bad.Response()
	}
	rows, err := db.Select[struct {
		ID        string  `db:"id"`
		Username  string  `db:"username"`
		Email     string  `db:"email"`
		Password  string  `db:"password"`
		Bio       *string `db:"bio"`
		Image     *string `db:"image"`
		CreatedAt string  `db:"created_at"`
		UpdatedAt string  `db:"updated_at"`
	}](r, `select * from "users" where "id" = ? limit 1`, conduit.UserID(r))
	if err != nil || len(rows) == 0 {
		return conduit.ServerError()
	}
	row := rows[0]
	u := user{id: row.ID, username: row.Username, email: row.Email, password: row.Password, bio: row.Bio, image: row.Image,
		createdAt: dbTime(row.CreatedAt), updatedAt: dbTime(row.UpdatedAt)}
	now := conduit.Now()
	if v, ok := conduit.Get(in, "user.username"); ok && v != u.username {
		u.username, u.updatedAt = v.(string), now
	}
	if v, ok := conduit.Get(in, "user.email"); ok && v != u.email {
		u.email, u.updatedAt = v.(string), now
	}
	if v, ok := conduit.Get(in, "user.bio"); ok && !same(u.bio, v) {
		u.bio, u.updatedAt = ptr(v), now
	}
	if v, ok := conduit.Get(in, "user.image"); ok && !same(u.image, v) {
		u.image, u.updatedAt = ptr(v), now
	}
	if v, ok := conduit.Get(in, "user.password"); ok {
		hashed, err := hash(v.(string))
		if err != nil {
			return conduit.ServerError()
		}
		u.password, u.updatedAt = hashed, now
	}
	if err := save(r, u); err != nil {
		return conduit.ServerError()
	}
	return answer(r, u.id)
}

func dbTime(s string) string {
	iso := conduit.ISO(s)
	if len(iso) >= 19 {
		return iso[:10] + " " + iso[11:19]
	}
	return s
}
