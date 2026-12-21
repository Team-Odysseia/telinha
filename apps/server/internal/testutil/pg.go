// Package testutil oferece um Postgres 18 real para os testes.
package testutil

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Team-Odysseia/telinha/apps/server/internal/db"
)

var (
	once     sync.Once
	adminURL string
	startErr error
	dbSeq    atomic.Int64
)

func start() {
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, "postgres:18",
		tcpostgres.WithDatabase("postgres"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		startErr = err
		return
	}
	adminURL, startErr = c.ConnectionString(ctx, "sslmode=disable")
}

// NewPool devolve um pool conectado a um database novo e migrado, exclusivo do teste.
func NewPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	once.Do(start)
	if startErr != nil {
		t.Fatalf("postgres de teste: %v", startErr)
	}
	ctx := context.Background()

	name := fmt.Sprintf("t_%d_%d", time.Now().UnixNano(), dbSeq.Add(1))
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("conectar admin: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("criar database: %v", err)
	}
	_ = admin.Close(ctx)

	url := strings.Replace(adminURL, "/postgres?", "/"+name+"?", 1)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		if a, err := pgx.Connect(context.Background(), adminURL); err == nil {
			_, _ = a.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
			_ = a.Close(context.Background())
		}
	})
	return pool
}
