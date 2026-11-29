package media

import (
	"bytes"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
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
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		query += " AND extension = ?"
		qargs = append(qargs, e)
	}
	if minSize > 0 {
		query += " AND size >= ?"
		qargs = append(qargs, minSize)
	}

	allowedSort := map[string]string{
		"path":        "path",
		"name":        "name",
		"extension":   "extension",
		"size":        "size",
		"created_at":  "created_at",
		"modified_at": "modified_at",
		"last_seen":   "last_seen",
	}
	sortCol, ok := allowedSort[strings.ToLower(orderBy)]
	if !ok {
		sortCol = "created_at"
	}

	query += fmt.Sprintf(" ORDER BY %s", sortCol)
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
	if err != nil {
		return err
	}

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
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if !recursive && path != absTarget {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}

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
		if err != nil {
			return err
		}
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
				if dryRun {
					status = "[DRY-RUN MATCH]"
				}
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

func ImportPicasaData(db *sql.DB, dir string, info *PicasaInfo) error {
	pathMap := LoadPathMap(db)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Upsert Contacts
	contactStmt, err := tx.Prepare("INSERT INTO picasa_contacts (id, name, email) VALUES (?, ?, ?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, email=excluded.email")
	if err != nil {
		return err
	}
	defer contactStmt.Close()

	for id, c := range info.Contacts {
		if _, err := contactStmt.Exec(id, c.Name, c.Email); err != nil {
			return err
		}
	}

	// 2. Process File Metadata
	metaStmt, err := tx.Prepare(`INSERT INTO picasa_metadata (path, star, backuphash, filters, crop64) 
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET star=excluded.star, backuphash=excluded.backuphash, filters=excluded.filters, crop64=excluded.crop64`)
	if err != nil {
		return err
	}
	defer metaStmt.Close()

	faceStmt, err := tx.Prepare("INSERT INTO picasa_faces (path, rect64, contact_id) VALUES (?, ?, ?)")
	if err != nil {
		return err
	}
	defer faceStmt.Close()

	for filename, meta := range info.FileMetadata {
		if filename == "Picasa" || filename == "Contacts" || filename == "Contacts2" {
			continue
		}

		// Use Smart Resolver
		winPath := filepath.Join(dir, filename)
		fullPath := ResolvePicasaPathOptimized(pathMap, winPath)

		star := meta["star"] == "yes"
		backuphash := meta["backuphash"]
		filters := meta["filters"]
		crop64 := meta["crop64"]

		if _, err := metaStmt.Exec(fullPath, star, backuphash, filters, crop64); err != nil {
			return err
		}

		// Process faces
		if facesVal, ok := meta["faces"]; ok {
			// Clear old faces for this path
			tx.Exec("DELETE FROM picasa_faces WHERE path = ?", fullPath)

			// faces=rect64(rect1),contactid1;rect64(rect2),contactid2...
			faceParts := strings.Split(facesVal, ";")
			for _, fp := range faceParts {
				parts := strings.Split(fp, ",")
				if len(parts) == 2 {
					rect := parts[0]
					contactID := parts[1]
					if _, err := faceStmt.Exec(fullPath, rect, contactID); err != nil {
						return err
					}
				}
			}
		}
	}

	return tx.Commit()
}

func GetPicasaStats(db *sql.DB) (map[string]interface{}, error) {
	stats := make(map[string]interface{})

	var contactCount int
	err := db.QueryRow("SELECT COUNT(*) FROM picasa_contacts").Scan(&contactCount)
	if err != nil {
		return nil, err
	}
	stats["contacts"] = contactCount

	var faceCount int
	err = db.QueryRow("SELECT COUNT(*) FROM picasa_faces").Scan(&faceCount)
	if err != nil {
		return nil, err
	}
	stats["faces"] = faceCount

	var starredCount int
	err = db.QueryRow("SELECT COUNT(*) FROM picasa_metadata WHERE star = 1").Scan(&starredCount)
	if err != nil {
		return nil, err
	}
	stats["starred"] = starredCount

	var rawCount int
	db.QueryRow("SELECT COUNT(*) FROM picasa_raw_metadata").Scan(&rawCount)
	stats["raw_metadata"] = rawCount

	rows, err := db.Query(`
		SELECT c.name, COUNT(f.id) as count 
		FROM picasa_contacts c 
		JOIN picasa_faces f ON c.id = f.contact_id 
		GROUP BY c.id 
		ORDER BY count DESC 
		LIMIT 10`)
	if err == nil {
		defer rows.Close()
		var topPeople []string
		for rows.Next() {
			var name string
			var count int
			rows.Scan(&name, &count)
			topPeople = append(topPeople, fmt.Sprintf("%s (%d)", name, count))
		}
		stats["top_people"] = topPeople
	}

	return stats, nil
}

func GetPicasaContacts(db *sql.DB) ([]PicasaContact, error) {
	rows, err := db.Query("SELECT id, name, email FROM picasa_contacts ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []PicasaContact
	for rows.Next() {
		var c PicasaContact
		rows.Scan(&c.ID, &c.Name, &c.Email)
		results = append(results, c)
	}
	return results, nil
}

// CompareGeo returns true if coordinates are within ~1 meter (approx 0.00001 degrees)
func CompareGeo(lat1, lon1, lat2, lon2 float64) bool {
	const threshold = 0.00001
	return math.Abs(lat1-lat2) < threshold && math.Abs(lon1-lon2) < threshold
}

func SyncPicasaToFile(db *sql.DB, path string, outputDir string, dryRun bool) (string, error) {
	// 1. Fetch metadata from DB
	var star bool
	var filters sql.NullString
	db.QueryRow(`SELECT star, filters FROM picasa_metadata WHERE path = ?`, path).Scan(&star, &filters)

	// Fetch Advanced Metadata
	var rawTags, rawCaption sql.NullString
	db.QueryRow(`SELECT global_tags, picasa_caption FROM picasa_raw_metadata WHERE path = ?`, path).Scan(&rawTags, &rawCaption)

	rows, err := db.Query(`
		SELECT c.name, f.rect64 
		FROM picasa_faces f 
		JOIN picasa_contacts c ON f.contact_id = c.id 
		WHERE f.path = ?`, path)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	type Face struct {
		Name   string
		Rect64 string
	}
	var faces []Face
	for rows.Next() {
		var f Face
		rows.Scan(&f.Name, &f.Rect64)
		faces = append(faces, f)
	}

	if !star && len(faces) == 0 && !rawTags.Valid && !rawCaption.Valid {
		return "No Picasa metadata to sync for this file.", nil
	}

	// 2. Build ExifTool arguments
	// The most reliable way to create or update an XMP sidecar:
	// Use -tagsfromfile @ to pull existing tags from the source file.
	args := []string{"-P", "-tagsfromfile", "@"}

	if star {
		args = append(args, "-Rating=5")
	}
	if rawCaption.Valid && rawCaption.String != "" {
		args = append(args, fmt.Sprintf("-XMP:Description=%s", rawCaption.String))
	}
	if rawTags.Valid && rawTags.String != "" {
		tagParts := strings.Split(rawTags.String, ",")
		for _, t := range tagParts {
			args = append(args, fmt.Sprintf("-XMP:Subject+=%s", strings.TrimSpace(t)))
		}
	}

	for _, f := range faces {
		rect := f.Rect64
		if strings.HasPrefix(rect, "rect64(") && strings.HasSuffix(rect, ")") {
			rect = rect[7 : len(rect)-1]
		}
		if len(rect) < 16 {
			rect = strings.Repeat("0", 16-len(rect)) + rect
		}

		lHex, err1 := hex.DecodeString(rect[0:4])
		tHex, err2 := hex.DecodeString(rect[4:8])
		rHex, err3 := hex.DecodeString(rect[8:12])
		bHex, err4 := hex.DecodeString(rect[12:16])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil ||
			len(lHex) < 2 || len(tHex) < 2 || len(rHex) < 2 || len(bHex) < 2 {
			continue
		}

		left := float64(int(lHex[0])<<8|int(lHex[1])) / 65535.0
		top := float64(int(tHex[0])<<8|int(tHex[1])) / 65535.0
		right := float64(int(rHex[0])<<8|int(rHex[1])) / 65535.0
		bottom := float64(int(bHex[0])<<8|int(bHex[1])) / 65535.0

		width := right - left
		height := bottom - top
		centerX := left + width/2.0
		centerY := top + height/2.0

		// Add name to PersonInImage
		args = append(args, fmt.Sprintf("-XMP:PersonInImage+=%s", f.Name))

		// Use MWG Region tags
		args = append(args, fmt.Sprintf("-XMP-mwg-rs:RegionName+=%s", f.Name))
		args = append(args, "-XMP-mwg-rs:RegionType+=Face")
		args = append(args, fmt.Sprintf("-XMP-mwg-rs:RegionArea+={X=%f,Y=%f,W=%f,H=%f,Unit=normalized}",
			centerX, centerY, width, height))
	}

	xmpPath := path + ".xmp"
	if outputDir != "" {
		if !dryRun {
			os.MkdirAll(outputDir, 0755)
		}
		destXmp := filepath.Join(outputDir, filepath.Base(path)+".xmp")
		// If sidecar already exists in outputDir, we want to enrich it, not overwrite.
		// However, for testing purposes, we create it from source tags.
		args = append(args, "-o", destXmp)
	} else {
		// In-place on the .xmp sidecar
		// If sidecar exists, update it. If not, create it.
		if _, err := os.Stat(xmpPath); err == nil {
			// Exists: use -srcfile to target it
			args = append([]string{"-P", "-tagsfromfile", "@", "-srcfile", xmpPath, "-overwrite_original"}, args[3:]...)
		} else {
			// Doesn't exist: use -o to create it
			args = append(args, "-o", xmpPath)
		}
	}

	args = append(args, path)

	fullCmd := "exiftool " + strings.Join(args, " ")
	if dryRun {
		return fullCmd, nil
	}

	// 3. Execute
	cmd := exec.Command("exiftool", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("exiftool error: %v (stderr: %s)", err, stderr.String())
	}

	return "Successfully synced metadata.", nil
}

func SyncPicasaGeoToFile(db *sql.DB, path string, dryRun bool) (string, error) {
	var lat, lon float64
	var invalidated bool
	err := db.QueryRow("SELECT lat, long, geo_invalidated FROM picasa_raw_metadata WHERE path = ?", path).Scan(&lat, &lon, &invalidated)
	if err != nil {
		return "", err
	}

	if invalidated {
		return "Skipping: record is marked as invalidated.", nil
	}

	if lat == 0 && lon == 0 {
		return "Skipping: no GPS data in Picasa for this file.", nil
	}

	// Check existing file GPS (idempotency check)
	out, err := exec.Command("exiftool", "-gpslatitude", "-gpslongitude", "-n", "-s", "-s", "-srcfile", "%d%f.xmp", "-srcfile", "@", path).Output()
	if err == nil {
		var fLat, fLong float64
		lines := strings.Split(string(out), "\n")
		for _, l := range lines {
			if strings.HasPrefix(l, "GPSLatitude: ") {
				fmt.Sscanf(l, "GPSLatitude: %f", &fLat)
			}
			if strings.HasPrefix(l, "GPSLongitude: ") {
				fmt.Sscanf(l, "GPSLongitude: %f", &fLong)
			}
		}
		if CompareGeo(lat, lon, fLat, fLong) {
			return "Already in sync (within 1m threshold).", nil
		}
	}

	args := []string{"-P", "-overwrite_original",
		fmt.Sprintf("-GPSLatitude=%f", lat),
		fmt.Sprintf("-GPSLongitude=%f", lon),
		"-srcfile", "%d%f.xmp", path}

	fullCmd := "exiftool " + strings.Join(args, " ")
	if dryRun {
		return "[DRY-RUN] " + fullCmd, nil
	}

	cmd := exec.Command("exiftool", args...)
	if err := cmd.Run(); err != nil {
		return "", err
	}

	return "Successfully synced GPS to XMP sidecar.", nil
}

func GetMD5(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
