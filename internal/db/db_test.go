package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// A database created by earlier versions (without expires_at or schedules)
// must be migrated without losing data, including active blocks.
func TestMigrateFromV0(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
		CREATE TABLE blocks (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL, created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE sites (id INTEGER PRIMARY KEY AUTOINCREMENT, block_id INTEGER NOT NULL, domain TEXT NOT NULL, FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE);
		CREATE TABLE apps (id INTEGER PRIMARY KEY AUTOINCREMENT, block_id INTEGER NOT NULL, process_name TEXT NOT NULL, FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE);
		CREATE TABLE active_blocks (id INTEGER PRIMARY KEY AUTOINCREMENT, block_id INTEGER UNIQUE NOT NULL, locked BOOLEAN NOT NULL DEFAULT 0, lock_chars INTEGER NOT NULL DEFAULT 0, activated_at DATETIME DEFAULT CURRENT_TIMESTAMP, FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE);
		INSERT INTO blocks (name) VALUES ('social');
		INSERT INTO sites (block_id, domain) VALUES (1, 'reddit.com');
		INSERT INTO active_blocks (block_id, locked, lock_chars) VALUES (1, 1, 300);
	`)
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ { // open twice: the migration is idempotent
		d, err := OpenDB(path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := d.GetBlock("social")
		if err != nil {
			t.Fatal(err)
		}
		if !b.Active || !b.Locked || b.LockChars != 300 || b.ExpiresAt != nil || len(b.Sites) != 1 {
			t.Fatalf("block after migration = %+v", b)
		}
		if _, err := d.CreateSchedule(Schedule{BlockName: "social", Days: 1, StartMin: 0, EndMin: 60}); err != nil {
			t.Fatal(err)
		}
		d.Close()
	}
}

func TestExpiryRoundTrip(t *testing.T) {
	d, err := OpenDB(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.CreateBlock("b")
	d.AddSites("b", []string{"a.com"})
	exp := time.Date(2026, 12, 14, 18, 30, 0, 0, time.Local)
	if err := d.ActivateBlock("b", false, 0, &exp); err != nil {
		t.Fatal(err)
	}
	list, _ := d.ListBlocks()
	if len(list) != 1 || list[0].ExpiresAt == nil || !list[0].ExpiresAt.Equal(exp) {
		t.Fatalf("ListBlocks = %+v", list)
	}
	names, err := d.DeactivateExpired(exp.Add(-time.Second))
	if err != nil || len(names) != 0 {
		t.Fatalf("before deadline: %v %v", names, err)
	}
	names, err = d.DeactivateExpired(exp)
	if err != nil || len(names) != 1 || names[0] != "b" {
		t.Fatalf("at deadline: %v %v", names, err)
	}
}
