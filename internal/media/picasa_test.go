package media

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCompareGeo(t *testing.T) {
	if !CompareGeo(48.856600, 2.352200, 48.856605, 2.352204) {
		t.Error("expected coordinates within ~1m threshold to match")
	}
	if CompareGeo(48.856600, 2.352200, 48.857600, 2.352200) {
		t.Error("expected coordinates ~100m apart not to match")
	}
}

func TestResolvePicasaPathOptimized(t *testing.T) {
	pathMap := map[string]string{
		"/mnt/d/photos/2024/img_0001.jpg": "img_0001.jpg",
	}

	got := ResolvePicasaPathOptimized(pathMap, `D:\photos\2024\img_0001.jpg`)
	want := "/mnt/d/photos/2024/img_0001.jpg"
	if got != want {
		t.Errorf("ResolvePicasaPathOptimized() = %q, want %q", got, want)
	}
}

func TestParsePicasaIni(t *testing.T) {
	dir := t.TempDir()
	iniPath := filepath.Join(dir, ".picasa.ini")
	content := `; sample picasa ini
[Contacts2]
abc123=Alice Example;alice@example.com
def456=Bob Example

[IMG_0001.JPG]
star=yes
backuphash=12345
faces=rect64(1000200030004000),abc123;rect64(5000600070008000),def456
`
	if err := os.WriteFile(iniPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	info, err := ParsePicasaIni(iniPath)
	if err != nil {
		t.Fatalf("ParsePicasaIni() error = %v", err)
	}

	if len(info.Contacts) != 2 {
		t.Fatalf("got %d contacts, want 2", len(info.Contacts))
	}
	if info.Contacts["abc123"].Name != "Alice Example" || info.Contacts["abc123"].Email != "alice@example.com" {
		t.Errorf("unexpected contact abc123: %+v", info.Contacts["abc123"])
	}
	meta, ok := info.FileMetadata["IMG_0001.JPG"]
	if !ok {
		t.Fatal("missing IMG_0001.JPG metadata")
	}
	if meta["star"] != "yes" {
		t.Errorf("star = %q, want yes", meta["star"])
	}
}

func TestParseContactsXml(t *testing.T) {
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "contacts.xml")
	content := `<?xml version="1.0" encoding="utf-8"?>
<contacts>
  <contact id="c1" name="Alice Example" email0="alice@example.com" />
  <contact id="c2" name="Bob Example" />
</contacts>
`
	if err := os.WriteFile(xmlPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	contacts, err := ParseContactsXml(xmlPath)
	if err != nil {
		t.Fatalf("ParseContactsXml() error = %v", err)
	}
	if len(contacts) != 2 {
		t.Fatalf("got %d contacts, want 2", len(contacts))
	}
	if contacts[0].ID != "c1" || contacts[0].Name != "Alice Example" || contacts[0].Email != "alice@example.com" {
		t.Errorf("unexpected first contact: %+v", contacts[0])
	}
}
