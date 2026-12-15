package mysql

import (
	"database/sql"
	"testing"
)

func TestConfigurePool(t *testing.T) {
	db, err := sql.Open("mysql", "root@tcp(localhost:3306)/test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cap, idle := 8, 2
	cfg := Config{MaxOpenConns: &cap, MaxIdleConns: &idle}
	if err := cfg.configurePool(db); err != nil || db.Stats().MaxOpenConnections != 8 {
		t.Fatalf("pool limit not applied: %v", err)
	}
	idle = 9
	if err := cfg.configurePool(db); err == nil {
		t.Error("accepted idle > open")
	}
}
