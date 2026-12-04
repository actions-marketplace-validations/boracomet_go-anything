package modules

import "testing"

type parityRow struct {
	name, goes string
	fit        Fit
}

func checkRows(t *testing.T, lang string, rows []parityRow) {
	t.Helper()
	for _, r := range rows {
		m, ok := Find(lang, r.name)
		if !ok {
			t.Errorf("%s: %q is not in the table", lang, r.name)
			continue
		}
		if m.Go != r.goes || m.Fit != r.fit {
			t.Errorf("%s: %q maps to %q (%s), want %q (%s)", lang, r.name, m.Go, m.Fit, r.goes, r.fit)
		}
	}
}

// The reference's `ffmpeg_bindings_map_in_every_language`: the same binding wherever FFmpeg is
// imported from (its Go row has no table here: Go is the target).
func TestParityFfmpegBindingsMapInEveryLanguage(t *testing.T) {
	for lang, name := range map[string]string{"ts": "fluent-ffmpeg", "python": "av", "c": "<libavcodec/avcodec.h>", "java": "org.bytedeco.ffmpeg.global.avcodec"} {
		m, ok := Find(lang, name)
		if !ok || m.Go != "github.com/asticode/go-astiav" || m.Fit != Partial {
			t.Errorf("%s %s: %+v %v", lang, name, m, ok)
		}
	}
	if _, ok := Find("c", "<libavcodecx.h>"); ok {
		t.Error("a header that only starts like FFmpeg's matched")
	}
}

// The reference's `ruby_require_names_map_to_the_gem_that_serves_them`: `require
// "active_support/..."` names `active_support`, the gem is `activesupport`, and the Rails
// components are separate gems again.
func TestParityRubyRequireNamesMapToTheGemThatServesThem(t *testing.T) {
	checkRows(t, "ruby", []parityRow{
		{"active_support", "time, strings, golang.org/x/text", Partial},
		{"active_record", "database/sql, gorm.io/gorm", Partial},
		{"action_controller", "net/http", None},
		{"action_view", "net/http", None},
		{"action_mailer", "net/http", None},
		{"active_job", "net/http", None},
		{"active_storage", "net/http", None},
		{"railties", "net/http", None},
		// The gem names themselves answer the same way.
		{"activesupport", "time, strings, golang.org/x/text", Partial},
		{"sequel", "database/sql, gorm.io/gorm", Partial},
	})
	if _, ok := Find("ruby", "railsx"); ok {
		t.Error("an unknown gem was guessed")
	}
}

// The reference's `ts_libraries_a_node_service_imports_map_or_are_kept`, with this table's Go
// answers.
func TestParityTSLibrariesANodeServiceImportsMapOrAreKept(t *testing.T) {
	checkRows(t, "ts", []parityRow{
		{"joi", "github.com/go-playground/validator/v10", Partial},
		{"graphql", "github.com/99designs/gqlgen", Partial},
		{"mongoose", "go.mongodb.org/mongo-driver/v2/mongo", Partial},
		{"ioredis", "github.com/redis/go-redis/v9", Good},
		{"rxjs", "iter, context, golang.org/x/sync/errgroup", Partial},
		{"socket.io", "", None},
		{"playwright", "github.com/chromedp/chromedp", Partial},
		{"sharp", "image, golang.org/x/image", Partial},
		{"bcrypt", "golang.org/x/crypto/bcrypt, golang.org/x/crypto/argon2", Good},
		{"jsonwebtoken", "github.com/golang-jwt/jwt/v5, github.com/go-jose/go-jose/v4", Good},
		{"execa", "os/exec", Good},
		{"pg", "github.com/jackc/pgx/v5", Good},
		{"mysql2", "github.com/go-sql-driver/mysql, database/sql", Good},
		{"better-sqlite3", "modernc.org/sqlite, database/sql", Good},
		{"papaparse", "encoding/csv", Partial},
		{"cheerio", "github.com/PuerkitoBio/goquery", Partial},
		{"marked", "github.com/yuin/goldmark", Partial},
		{"helmet", "net/http, github.com/rs/cors", Good},
		{"multer", "mime/multipart", Partial},
		{"inquirer", "github.com/charmbracelet/huh", Good},
		{"@prisma/client", "database/sql, github.com/jmoiron/sqlx, gorm.io/gorm, entgo.io/ent", Partial},
		// Neighbours that already answered keep answering.
		{"zod", "github.com/go-playground/validator/v10", Partial},
		{"express", "net/http, github.com/go-chi/chi/v5", Partial},
		{"ws", "github.com/coder/websocket", Good},
	})
	if _, ok := Find("ts", "left-pad-but-new"); ok {
		t.Error("an unknown package was guessed")
	}
}

// The reference's `c_headers_map_by_library_not_by_the_one_header_a_file_includes`.
func TestParityCHeadersMapByLibraryNotByTheOneHeaderAFileIncludes(t *testing.T) {
	checkRows(t, "c", []parityRow{
		{"<openssl/sha.h>", "crypto, crypto/tls", Partial},
		{"<openssl/hmac.h>", "crypto, crypto/tls", Partial},
		{"<json-c/json.h>", "encoding/json", Good},
		{"<libxml/parser.h>", "encoding/xml", Partial},
		{"<png.h>", "image/png, image/jpeg", Good},
		{"<libpq-fe.h>", "github.com/jackc/pgx/v5", Good},
		{"<hiredis/hiredis.h>", "github.com/redis/go-redis/v9", Good},
		{"<uuid/uuid.h>", "github.com/google/uuid", Good},
		// The headers that were already mapped keep answering the same way.
		{"<zlib.h>", "compress/zlib, compress/flate", Good},
		{"<openssl/ssl.h>", "crypto, crypto/tls", Partial},
	})
	if _, ok := Find("c", "<not-a-header.h>"); ok {
		t.Error("an unknown header was guessed")
	}
}

// The reference's `python_service_libraries_map_or_are_kept`, with this table's Go answers.
func TestParityPythonServiceLibrariesMapOrAreKept(t *testing.T) {
	jwt := "github.com/golang-jwt/jwt/v5, github.com/go-jose/go-jose/v4"
	checkRows(t, "python", []parityRow{
		{"redis", "github.com/redis/go-redis/v9", Good},
		{"websockets", "github.com/coder/websocket", Good},
		{"websocket", "github.com/coder/websocket", Good},
		{"pyjwt", jwt, Good},
		{"jwt", jwt, Good},
		{"jose", jwt, Good},
		{"authlib", "", None},
		{"bcrypt", "golang.org/x/crypto/bcrypt, golang.org/x/crypto/argon2", Good},
		{"grpcio", "google.golang.org/grpc", Good},
		{"grpc", "google.golang.org/grpc", Good},
		{"protobuf", "google.golang.org/protobuf", Good},
		{"google.protobuf", "google.golang.org/protobuf", Good},
		{"tenacity", "github.com/cenkalti/backoff/v7", Good},
		{"structlog", "log/slog", Good},
		{"aiofiles", "os, io", Good},
		{"motor", "go.mongodb.org/mongo-driver/v2/mongo", Good},
		{"boto3", "github.com/aws/aws-sdk-go-v2", Partial},
		{"celery", "github.com/hibiken/asynq", Partial},
		{"paramiko", "golang.org/x/crypto/ssh", Partial},
		{"scipy", "gonum.org/v1/gonum", Partial},
		{"scikit-learn", "", None},
		{"matplotlib", "gonum.org/v1/plot", Partial},
		{"uvicorn", "net/http", None},
		// Rows that already answered keep answering.
		{"requests", "net/http", Good},
		{"pillow", "image, golang.org/x/image", Partial},
	})
	if _, ok := Find("python", "left-pad"); ok {
		t.Error("an unknown package was guessed")
	}
}

// The PHP and Swift rows the analyze tests rely on (tests/analyze.rs
// `php_units_resolve_psr4_imports_and_map_composer_packages` and
// `swift_packages_are_detected_with_their_targets_risks_and_packages`).
func TestParityPHPAndSwiftPackagesMap(t *testing.T) {
	checkRows(t, "php", []parityRow{{"nesbot/carbon", "time", Good}, {"monolog/monolog", "log/slog", Good}})
	checkRows(t, "swift", []parityRow{{"swift-algorithms", "slices, iter", Good}, {"Algorithms", "slices, iter", Good}})
	if m, _ := Find("php", "phpunit/phpunit"); !m.Tooling {
		t.Error("phpunit is tooling")
	}
}

// The reference's `csharp_libraries_a_project_references_map_or_are_kept` (src/crates.rs), with
// the Go packages for its crates.
func TestParityCSharpLibrariesAProjectReferencesMapOrAreKept(t *testing.T) {
	checkRows(t, "csharp", []parityRow{
		{"StackExchange.Redis", "github.com/redis/go-redis/v9", Good},
		{"MongoDB.Driver", "go.mongodb.org/mongo-driver/v2/mongo", Good},
		{"RabbitMQ.Client", "github.com/rabbitmq/amqp091-go", Good},
		{"Grpc.Net.Client", "google.golang.org/grpc", Partial},
		{"Google.Protobuf", "google.golang.org/protobuf", Good},
		{"Microsoft.Data.SqlClient", "github.com/microsoft/go-mssqldb", Partial},
		{"FluentValidation", "github.com/go-playground/validator/v10", Good},
		{"Newtonsoft.Json", "encoding/json", Good},
		{"Microsoft.Extensions.Logging", "log/slog", Good},
	})
	if m, ok := Find("csharp", "AutoMapper"); !ok || m.Fit != Good {
		t.Errorf("AutoMapper: %+v %v", m, ok)
	}
	if m, ok := Find("csharp", "Microsoft.Extensions.DependencyInjection"); !ok || m.Fit != None {
		t.Errorf("Microsoft.Extensions.DependencyInjection: %+v %v", m, ok)
	}
}

// The Java half of the reference's `go_and_java_libraries_a_module_imports_map_or_are_kept` (the
// Go half is Go as a source language, which go-anything does not have: Go is the target).
func TestParityJavaLibrariesAModuleImportsMapOrAreKept(t *testing.T) {
	checkRows(t, "java", []parityRow{
		{"io.grpc.ManagedChannel", "google.golang.org/grpc", Good},
		{"com.google.protobuf.Message", "google.golang.org/protobuf", Good},
		{"org.apache.kafka.clients.producer.KafkaProducer", "github.com/twmb/franz-go", Partial},
		{"redis.clients.jedis.Jedis", "github.com/redis/go-redis/v9", Good},
		{"com.squareup.okhttp3:okhttp", "net/http", Good},
	})
}

// The reference's `kotlin_libraries_a_gradle_module_imports_map_or_are_kept`.
func TestParityKotlinLibrariesAGradleModuleImportsMapOrAreKept(t *testing.T) {
	checkRows(t, "kotlin", []parityRow{
		{"kotlinx.datetime.Clock", "time", Good},
		{"com.squareup.moshi.JsonAdapter", "encoding/json", Partial},
		{"retrofit2.Retrofit", "net/http", Partial},
		{"androidx.room.RoomDatabase", "modernc.org/sqlite, database/sql", Partial},
		{"org.jetbrains.exposed.sql.Database", "database/sql, github.com/jmoiron/sqlx", Partial},
		{"com.google.dagger.hilt.android.HiltAndroidApp", "", None},
		{"androidx.compose.runtime.Composable", "", None},
		{"android.telephony.TelephonyManager", "", None},
	})
	// The broad `androidx.` entry is a fallback: the specific ones above it win.
	if m, _ := Find("kotlin", "androidx.room.Room"); m.Go != "modernc.org/sqlite, database/sql" {
		t.Errorf("androidx.room.Room: %+v", m)
	}
	if m, _ := Find("kotlin", "kotlinx.coroutines.flow.Flow"); m.Go != "context, sync, golang.org/x/sync/errgroup" {
		t.Errorf("kotlinx.coroutines.flow.Flow: %+v", m)
	}
	if p, ok := LongestPrefix("kotlin", "androidx.room.Room"); !ok || p != "androidx.room" {
		t.Errorf("LongestPrefix(androidx.room.Room) = %q %v", p, ok)
	}
	if p, ok := LongestPrefix("kotlin", "androidx.core.content.ContextCompat"); ok {
		t.Errorf("LongestPrefix(androidx.core...) = %q, want none: `androidx.` ends with a dot", p)
	}
}
