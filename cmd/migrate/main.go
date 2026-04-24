package main

import (
	"log"
	"path/filepath"
	"personal-media-database/internal/database"
	"personal-media-database/internal/media"
)

func main() {
	db, err := database.Connect("media.db")
	if err != nil { log.Fatal(err) }
	defer db.Close()

	rows, err := db.Query("SELECT path, name FROM media")
	if err != nil { log.Fatal(err) }
	defer rows.Close()

	tx, _ := db.Begin()
	stmt, _ := tx.Prepare("UPDATE media SET name_normalized = ?, dir_normalized = ? WHERE path = ?")
	
	count := 0
	for rows.Next() {
		var path, name string
		rows.Scan(&path, &name)
		
		dir := filepath.Dir(path)
		stmt.Exec(media.Normalize(name), media.Normalize(dir), path)
		
		count++
		if count % 10000 == 0 {
			log.Printf("Normalized %d files...", count)
		}
	}
	tx.Commit()
	log.Printf("Done. Normalized %d files.", count)
}
