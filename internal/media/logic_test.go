package media

import (
	"os"
	"path/filepath"
	"personal-media-database/internal/database"
	"testing"
)

func TestScanSearchAndDuplicates(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	mediaDir := filepath.Join(tmpDir, "library")
	subDir := filepath.Join(mediaDir, "Été 2025")

	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	fileA := filepath.Join(mediaDir, "photo_a.jpg")
	fileB := filepath.Join(subDir, "photo_b.jpg")
	fileDup := filepath.Join(subDir, "photo_a_copy.jpg")

	if err := os.WriteFile(fileA, []byte("identical-image-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("unique-image-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileDup, []byte("identical-image-payload"), 0644); err != nil {
		t.Fatal(err)
	}

	db, err := database.Connect(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := database.InitSchema(db); err != nil {
		t.Fatal(err)
	}

	// Initial scan
	if err := Scan(db, mediaDir, false, false, false); err != nil {
		t.Fatalf("Scan() error = %v", err)
	}

	// Accent-insensitive directory search
	results, err := Search(db, "ete", ".jpg", 0, "name", false, 10, 0)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results in 'Été 2025', got %d", len(results))
	}

	// Invalid sort field should safely fall back without SQL error
	if _, err := Search(db, "", "", 0, "invalid; DROP TABLE media;", true, 10, 0); err != nil {
		t.Fatalf("Search() with invalid sort field failed: %v", err)
	}

	// Duplicate detection
	dupes, err := FindDuplicates(db)
	if err != nil {
		t.Fatalf("FindDuplicates() error = %v", err)
	}
	if len(dupes) != 1 {
		t.Fatalf("expected 1 duplicate MD5 group, got %d", len(dupes))
	}
	for _, paths := range dupes {
		if len(paths) != 2 {
			t.Fatalf("expected 2 files in duplicate group, got %d", len(paths))
		}
	}

	// Move detection: move fileB to a new folder and re-scan
	movedDir := filepath.Join(mediaDir, "moved")
	if err := os.MkdirAll(movedDir, 0755); err != nil {
		t.Fatal(err)
	}
	movedB := filepath.Join(movedDir, "photo_b.jpg")
	if err := os.Rename(fileB, movedB); err != nil {
		t.Fatal(err)
	}

	if err := Scan(db, mediaDir, true, false, false); err != nil {
		t.Fatalf("rescan error = %v", err)
	}

	movedResults, err := Search(db, "photo_b", "", 0, "name", false, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(movedResults) != 1 || movedResults[0].Path != movedB {
		t.Fatalf("expected photo_b to be updated to %q, got %+v", movedB, movedResults)
	}
}
