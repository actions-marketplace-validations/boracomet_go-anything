# Decisions

## ADR-001: Waive 1 obligation
Status: accepted (2026-12-04)
Context: no recorded case exercises 1 obligation: `command:routes/console.php#inspire`
Decision: waived, because Laravel's skeleton quote command (routes/console.php); it serves no request and the Laravel Go skeleton has its own inspire command
Consequences: `app lift` no longer stops on them, and nothing proves the lifted program reproduces them; delete the entry from the decisions file to make them block again

## ADR-002: Waive 124 obligations
Status: accepted (2026-12-04)
Context: no recorded case exercises 124 obligations: `env:APP_DEBUG`, `env:APP_ENV`, `env:APP_FAKER_LOCALE`, `env:APP_FALLBACK_LOCALE`, `env:APP_KEY`, `env:APP_LOCALE`, `env:APP_MAINTENANCE_DRIVER`, `env:APP_MAINTENANCE_STORE`, `env:APP_NAME`, `env:APP_PREVIOUS_KEYS` and 114 more, listed in go/obligations-decisions.toml
Decision: waived, because config/*.php read these for Laravel's own services; the recorded server ran with the demo's .env, and the Laravel Go app reads only APP_KEY and DATABASE_URL from its own .env
Consequences: `app lift` no longer stops on them, and nothing proves the lifted program reproduces them; delete the entry from the decisions file to make them block again

## ADR-003: Attest 6 families: export, command, flag, route, env, error-path
Status: accepted (2026-12-04)
Context: the ledger cannot prove these families complete (`export`: unknown, 0 listed, 0 not listed; `command`: enumerated, 1 listed, 0 not listed; `flag`: none-found, 0 listed, 0 not listed; `route`: enumerated, 21 listed, 0 not listed; `env`: enumerated, 124 listed, 0 not listed; `error-path`: unknown, 0 listed, 0 not listed)
Decision: attested by a person, because Laravel app: its surface is the 21 routes of routes/api.php and withRouting's /up, each with recorded cases; the one artisan command is the skeleton's inspire; PHP exports and error paths are not read by any detector, and every error the routes answer (401, 403, 404, 422, 500) is a recorded case
Consequences: `app lift` accepts the family as it is listed today; the attestation stops holding as soon as the ledger of the family changes, and a new one is then needed

## ADR-004: Waive 12 obligations
Status: accepted (2026-12-04)
Context: no recorded case exercises 12 obligations: `export:app/Commands/Models/Article/Article.php#createNewArticle`, `export:app/Commands/Models/Article/Article.php#reconstruct`, `export:app/Commands/Models/Comment/Comment.php#createNewComment`, `export:app/Commands/Models/Comment/Comment.php#reconstruct`, `export:app/Commands/Models/Favorite/Favorite.php#makeFavorite`, `export:app/Commands/Models/Follow/Follow.php#checkForDelete`, `export:app/Commands/Models/Follow/Follow.php#makeFollow`, `export:app/Commands/Models/User/User.php#createNewUser`, `export:app/Commands/Models/User/User.php#reconstruct`, `export:app/Http/Auth/articlepolicies.php#canDeleteArticle` and 2 more, listed in go/obligations-decisions.toml
Decision: waived, because the app's own static factories and policy functions, called only by its controllers and route middleware: no caller outside the app reaches them, and what they do is exercised through the routes that use them (register, articles, comments, favorites, follows, the 403 cases), each with recorded cases
Consequences: `app lift` no longer stops on them, and nothing proves the lifted program reproduces them; delete the entry from the decisions file to make them block again

## ADR-005: Attest 1 family: export
Status: accepted (2026-12-04)
Context: the ledger cannot prove these families complete (`export`: partial, 12 listed, 0 not listed)
Decision: attested by a person, because a Laravel server app: no code outside it imports its PHP; the scan lists its functions and static methods, all waived as internal (ADR-004), and its classes are reached only through the recorded routes
Consequences: `app lift` accepts the family as it is listed today; the attestation stops holding as soon as the ledger of the family changes, and a new one is then needed
