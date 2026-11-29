package main

import (
	"flag"
	"log"
	"path/filepath"
	"personal-media-database/internal/database"
	"personal-media-database/internal/media"
)

func main() {
	dbPath := flag.String("db", "media.db", "Path to SQLite database file")
	flag.Parse()

	db, err := database.Connect(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := database.InitSchema(db); err != nil {
		log.Fatal(err)
	}

	rows, err := db.Query("SELECT path, name FROM media")
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()

	tx, err := db.Begin()
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("UPDATE media SET name_normalized = ?, dir_normalized = ? WHERE path = ?")
	if err != nil {
		log.Fatal(err)
	}
	defer stmt.Close()

	count := 0
	for rows.Next() {
		var path, name string
		if err := rows.Scan(&path, &name); err != nil {
			log.Fatal(err)
		}

		dir := filepath.Dir(path)
		if _, err := stmt.Exec(media.Normalize(name), media.Normalize(dir), path); err != nil {
			log.Fatal(err)
		}

		count++
		if count%10000 == 0 {
			log.Printf("Normalized %d files...", count)
		}
	}
	if err := tx.Commit(); err != nil {
		log.Fatal(err)
	}
	log.Printf("Done. Normalized %d files.", count)
}
