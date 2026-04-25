package database

import (
	"database/sql"
	_ "github.com/mattn/go-sqlite3"
)

func Connect(path string) (*sql.DB, error) {
	return sql.Open("sqlite3", path)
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
			raw_json TEXT, -- Store all other found columns as JSON for extensibility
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
