package database

import (
	"database/sql"

	_ "github.com/mattn/go-sqlite3"
)

func Connect(path string) (*sql.DB, error) {
	return sql.Open("sqlite3", path)
}

func InitSchema(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS media (
			path TEXT PRIMARY KEY,
			name TEXT,
			extension TEXT,
			size INTEGER,
			mime_type TEXT,
			width INTEGER,
			height INTEGER,
			created_at TEXT,
			modified_at TEXT,
			make TEXT,
			model TEXT,
			gps_latitude REAL,
			gps_longitude REAL,
			duration TEXT,
			md5 TEXT,
			name_normalized TEXT,
			dir_normalized TEXT,
			last_seen DATETIME
		)`,
		`CREATE INDEX IF NOT EXISTS idx_size_name ON media(size, name)`,
		`CREATE INDEX IF NOT EXISTS idx_name_norm ON media(name_normalized)`,
		`CREATE INDEX IF NOT EXISTS idx_dir_norm ON media(dir_normalized)`,
		`CREATE TABLE IF NOT EXISTS config (
			key TEXT PRIMARY KEY,
			value TEXT
		)`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}

	return InitPicasaTables(db)
}

func InitPicasaTables(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS picasa_contacts (
			id TEXT PRIMARY KEY,
			name TEXT,
			email TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS picasa_metadata (
			path TEXT PRIMARY KEY,
			star BOOLEAN,
			backuphash TEXT,
			filters TEXT,
			crop64 TEXT,
			FOREIGN KEY(path) REFERENCES media(path)
		)`,
		`CREATE TABLE IF NOT EXISTS picasa_faces (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT,
			rect64 TEXT,
			contact_id TEXT,
			FOREIGN KEY(path) REFERENCES media(path),
			FOREIGN KEY(contact_id) REFERENCES picasa_contacts(id)
		)`,
		`CREATE TABLE IF NOT EXISTS picasa_raw_metadata (
			path TEXT PRIMARY KEY,
			face_quality_avg REAL,
			global_tags TEXT,
			picasa_album_uids TEXT,
			picasa_caption TEXT,
			lat REAL,
			long REAL,
			geo_invalidated BOOLEAN DEFAULT 0,
			raw_json TEXT,
			FOREIGN KEY(path) REFERENCES media(path)
		)`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}
