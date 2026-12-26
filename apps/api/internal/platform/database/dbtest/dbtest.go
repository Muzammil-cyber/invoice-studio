// Package dbtest gives each test its own migrated PostgreSQL database.
//
// One PostgreSQL server is started per test binary (with testcontainers, so Docker
// must be running) and migrated once into a template database. Each call to New
// clones the template, which takes a few milliseconds, and drops it when the test ends.
// Set TEST_DATABASE_URL to an existing server's admin URL to skip the container.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"invoice-studio/api/internal/platform/database"
)

// Image is the PostgreSQL version tests run against (same as deploy/docker-compose.yml).
const Image = "postgres:19-alpine"

var (
	once     sync.Once
	adminURL string
	template string
	setupErr error
)

// New returns a pool connected to a fresh, fully migrated database.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	once.Do(setup)
	if setupErr != nil {
		t.Fatalf("test database: %v", setupErr)
	}
	ctx := context.Background()
	name := "t_" + randomHex(8)

	admin, err := database.Open(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, template)); err != nil {
		t.Fatalf("create test database: %v", err)
	}

	pool, err := database.Open(ctx, withDB(adminURL, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin, err := database.Open(context.Background(), adminURL)
		if err != nil {
			return
		}
		defer admin.Close()
		_, _ = admin.Exec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
	})
	return pool
}

func setup() {
	ctx := context.Background()
	adminURL = os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		c, err := tcpostgres.Run(ctx, Image,
			tcpostgres.WithDatabase("postgres"),
			tcpostgres.WithUsername("postgres"),
			tcpostgres.WithPassword("postgres"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
			// Tests don't need durability; this makes them much faster.
			testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off"),
		)
		if err != nil {
			setupErr = fmt.Errorf("start postgres container (is Docker running?): %w", err)
			return
		}
		// The container is removed by testcontainers' reaper when the test binary exits.
		if adminURL, err = c.ConnectionString(ctx, "sslmode=disable"); err != nil {
			setupErr = err
			return
		}
	}

	template = "tmpl_" + randomHex(6)
	admin, err := database.Open(ctx, adminURL)
	if err != nil {
		setupErr = err
		return
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+template); err != nil {
		setupErr = err
		return
	}
	pool, err := database.Open(ctx, withDB(adminURL, template))
	if err != nil {
		setupErr = err
		return
	}
	err = database.Migrate(ctx, pool, nil)
	pool.Close()
	if err != nil {
		setupErr = fmt.Errorf("migrate: %w", err)
	}
}

func withDB(raw, name string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Path = "/" + name
	return u.String()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
