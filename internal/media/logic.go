package media

import (
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func Search(db *sql.DB, name, ext string, minSize int64, orderBy string, desc bool, limit, offset int) ([]Media, error) {
	query := "SELECT path, name, extension, size, created_at, make, model FROM media WHERE 1=1"
	var qargs []interface{}

	if name != "" {
		normSearch := "%" + Normalize(name) + "%"
		query += " AND (name_normalized LIKE ? OR dir_normalized LIKE ?)"
		qargs = append(qargs, normSearch, normSearch)
	}
	if ext != "" {
		e := strings.ToLower(ext)
		if !strings.HasPrefix(e, ".") { e = "." + e }
		query += " AND extension = ?"
		qargs = append(qargs, e)
	}
	if minSize > 0 {
		query += " AND size >= ?"
		qargs = append(qargs, minSize)
	}

	query += fmt.Sprintf(" ORDER BY %s", orderBy)
	if desc {
		query += " DESC"
	}
	query += " LIMIT ? OFFSET ?"
	qargs = append(qargs, limit, offset)

	rows, err := db.Query(query, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []Media
	for rows.Next() {
		var m Media
		rows.Scan(&m.Path, &m.Name, &m.Extension, &m.Size, &m.CreatedAt, &m.Make, &m.Model)
		results = append(results, m)
	}
	return results, nil
}

func CompareDirectory(db *sql.DB, targetDir string, moveDir string, doDelete bool, dryRun bool, recursive bool, verbose bool) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil { return err }

	if !dryRun {
		db.Exec("PRAGMA synchronous = NORMAL;")
		db.Exec("PRAGMA journal_mode = WAL;")
	}

	var stmt *sql.Stmt
	if !dryRun {
		stmt, _ = db.Prepare("UPDATE media SET md5 = ? WHERE path = ?")
		defer stmt.Close()
	}

	return filepath.WalkDir(absTarget, func(path string, d fs.DirEntry, err error) error {
		if err != nil { return nil }
		if d.IsDir() {
			if !recursive && path != absTarget { return filepath.SkipDir }
			return nil
		}
		info, err := d.Info()
		if err != nil { return nil }

		if verbose {
			fmt.Printf("[CHECKING] %s\n", path)
		}

		var count int
		db.QueryRow("SELECT COUNT(*) FROM media WHERE size = ?", info.Size()).Scan(&count)
		if count == 0 {
			if verbose {
				fmt.Printf("[UNIQUE] %s (no files with same size)\n", path)
			}
			return nil
		}

		rows, err := db.Query("SELECT path, md5 FROM media WHERE size = ? AND name = ?", info.Size(), info.Name())
		if err != nil { return err }
		defer rows.Close()

		matched := false
		for rows.Next() {
			var dbPath, dbMd5 sql.NullString
			rows.Scan(&dbPath, &dbMd5)

			localMd5 := GetMD5(path)
			var effectiveDbMd5 string
			if !dbMd5.Valid || dbMd5.String == "" {
				effectiveDbMd5 = GetMD5(dbPath.String)
				if !dryRun && stmt != nil {
					stmt.Exec(effectiveDbMd5, dbPath.String)
				}
			} else {
				effectiveDbMd5 = dbMd5.String
			}

			if localMd5 == effectiveDbMd5 {
				matched = true
				status := "[MATCH]"
				if dryRun { status = "[DRY-RUN MATCH]" }
				fmt.Printf("%s %s identical to %s\n", status, path, dbPath.String)
				if !dryRun {
					if doDelete {
						os.Remove(path)
					} else if moveDir != "" {
						os.Rename(path, filepath.Join(moveDir, info.Name()))
					}
				}
				break 
			}
		}
		if verbose && !matched {
			fmt.Printf("[UNIQUE] %s\n", path)
		}
		return nil
	})
}

func GetConfig(db *sql.DB, key string) string {
	var value string
	db.QueryRow("SELECT value FROM config WHERE key = ?", key).Scan(&value)
	return value
}

func SetConfig(db *sql.DB, key, value string) error {
	_, err := db.Exec("INSERT INTO config (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = ?", key, value, value)
	return err
}

func Scan(db *sql.DB, targetDir string, detectRemove bool, dryRun bool, verbose bool) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}

	if !dryRun {
		db.Exec("PRAGMA synchronous = NORMAL;")
		db.Exec("PRAGMA journal_mode = WAL;")
		SetConfig(db, "root_dir", absTarget)
	}

	sessionTime := fmt.Sprintf("%d", time.Now().Unix())
	seenPaths := make(map[string]bool)
	movedSourcePaths := make(map[string]bool)

	err = filepath.WalkDir(absTarget, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}

		ext := filepath.Ext(path)
		name := d.Name()
		seenPaths[path] = true
		var localMd5 string

		// 1. Check if path already exists
		var existingPath string
		err = db.QueryRow("SELECT path FROM media WHERE path = ?", path).Scan(&existingPath)
		if err == nil {
			if verbose {
				fmt.Printf("[OK] %s\n", path)
			}
			if !dryRun {
				db.Exec("UPDATE media SET last_seen = ? WHERE path = ?", sessionTime, path)
			}
			return nil
		}

		// 2. Not in path. Smart update: check if file moved (same size + name, then verify hash)
		// We use name and size as a first filter to be fast
		rows, err := db.Query("SELECT path, md5 FROM media WHERE size = ? AND name = ?", info.Size(), name)
		if err == nil {
			defer rows.Close()

			for rows.Next() {
				var oldPath, dbMd5 sql.NullString
				rows.Scan(&oldPath, &dbMd5)

				// Skip if this database record was already claimed as a move source or still exists on disk
				if movedSourcePaths[oldPath.String] {
					continue
				}
				
				// Lazy-calculate local MD5 only if we have potential candidates
				if localMd5 == "" {
					localMd5 = GetMD5(path)
				}

				isMatch := false
				if dbMd5.Valid && dbMd5.String != "" {
					if dbMd5.String == localMd5 {
						// Only treat as MOVE if the old file is actually gone
						_, err := os.Stat(oldPath.String)
						isMatch = os.IsNotExist(err)
					}
				} else {
					// Fallback: If DB has no MD5, only match if old path is gone from disk
					_, err := os.Stat(oldPath.String)
					isMatch = os.IsNotExist(err)
				}

				if isMatch {
					fmt.Printf("[MOVE] %s -> %s\n", oldPath.String, path)
					movedSourcePaths[oldPath.String] = true
					if !dryRun {
						_, err := db.Exec("UPDATE media SET path = ?, last_seen = ?, md5 = ?, name_normalized = ?, dir_normalized = ? WHERE path = ?", 
							path, sessionTime, localMd5, Normalize(name), Normalize(filepath.Dir(path)), oldPath.String)
						if err != nil {
							fmt.Printf("Error updating moved file: %v\n", err)
						}
					}
					return nil
				}
			}
		}

		// 3. New file
		fmt.Printf("[NEW] %s\n", path)
		if !dryRun {
			md5Val := localMd5
			if md5Val == "" {
				md5Val = GetMD5(path)
			}
			_, err = db.Exec(`INSERT INTO media (path, name, extension, size, last_seen, md5, name_normalized, dir_normalized) 
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				path, name, ext, info.Size(), sessionTime, md5Val, Normalize(name), Normalize(filepath.Dir(path)))
			if err != nil {
				fmt.Printf("Error inserting new file: %v\n", err)
			}
		}

		return nil
	})

	if err != nil {
		return err
	}

	if detectRemove {
		// Find files that weren't seen in this scan but are under the target directory
		rows, err := db.Query("SELECT path FROM media WHERE path LIKE ?", absTarget+"%")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var p string
				rows.Scan(&p)
				if !seenPaths[p] && !movedSourcePaths[p] {
					fmt.Printf("[MISSING] %s\n", p)
				}
			}
		}
	}

	return nil
}

func FindDuplicates(db *sql.DB) (map[string][]string, error) {
	// Find all MD5s that appear more than once
	query := `SELECT md5, path FROM media 
	          WHERE md5 IS NOT NULL AND md5 != "" 
	          AND md5 IN (SELECT md5 FROM media GROUP BY md5 HAVING COUNT(*) > 1)
	          ORDER BY md5`
	
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	duplicates := make(map[string][]string)
	for rows.Next() {
		var md5Val, path string
		if err := rows.Scan(&md5Val, &path); err != nil {
			return nil, err
		}
		duplicates[md5Val] = append(duplicates[md5Val], path)
	}

	return duplicates, nil
}

func VerifyPath(db *sql.DB, path string, dryRun bool) (string, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		if !dryRun {
			_, err := db.Exec("DELETE FROM media WHERE path = ?", path)
			return "", err
		}
		return "", nil // File gone, but dry-run
	}
	if err != nil {
		return "", err
	}

	newMd5 := GetMD5(path)
	if !dryRun {
		// Update DB with fresh info
		_, err = db.Exec("UPDATE media SET md5 = ?, size = ?, last_seen = ? WHERE path = ?", 
			newMd5, info.Size(), fmt.Sprintf("%d", time.Now().Unix()), path)
	}
	return newMd5, err
}

func GetMD5(path string) string {
	f, err := os.Open(path)
	if err != nil { return "" }
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil { return "" }
	return hex.EncodeToString(h.Sum(nil))
}
