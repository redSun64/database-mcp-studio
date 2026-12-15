package postgres

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPoolParams(t *testing.T) {
	max, life, idle := 7, 600, 30
	c := Config{MaxOpenConns: &max, MaxIdleSeconds: &idle, MaxLifetimeSeconds: &life, QueryParams: map[string]string{"pool_max_conns": "10"}}
	p, err := pgxpool.ParseConfig(BuildPostgresURL("localhost", "5432", "test", "test", "test", c.poolParams()))
	if err != nil {
		t.Fatal(err)
	}
	if c.QueryParams["pool_max_conns"] != "10" || p.MaxConns != 7 || p.MaxConnLifetime != 600*time.Second || p.MaxConnIdleTime != 30*time.Second {
		t.Error("invalid pool settings")
	}
}
