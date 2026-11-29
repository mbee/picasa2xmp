# picasa2xmp

[![CI](https://github.com/mbee/picasa2xmp/actions/workflows/ci.yml/badge.svg)](https://github.com/mbee/picasa2xmp/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A Go CLI utility to migrate legacy **Google Picasa** photo metadata (stars, face tags, contacts, captions, tags, and GPS coordinates) to standard **XMP sidecar** files — backed by a fast local SQLite index for searching, reconciling moved files, and deduplicating large media libraries.

## Features

- **Legacy Picasa Extraction & XMP Migration**:
  - Import `.picasa.ini` metadata (stars, face regions, filters, crops) and `contacts.xml`.
  - Decode binary Picasa `db3` files (`thumbindex.db` and `*.pmp` columnar stores) for tags, captions, face quality, and GPS coordinates.
  - Sync ratings, captions, tags, and MWG face regions (`XMP-mwg-rs`) to `.xmp` sidecars via `exiftool` with dry-run and output-directory support.
  - Compare Picasa GPS coordinates against existing file/sidecar EXIF/XMP data, with an optional local HTTP review server (`picasa-geo-check --server`) and batch GPS sync (`picasa-geo-sync`).
- **Smart Library Indexing**: Scans your media library into SQLite, tracks moved files via size + name + MD5 verification, and detects removed files (`--detect-remove`).
- **Accent-Insensitive Search**: Queries indexed files by normalized filename, directory, or extension.
- **Duplicate Detection & Cleanup**:
  - Find identical files across your library (`duplicates`), verify them on disk (`--check`), or generate a reviewable removal script (`--generate-script`).
  - Compare any local folder against your indexed archive (`compare`) with `--dry-run`, `--move`, or `--delete`.

## Requirements

- [Go](https://go.dev/doc/install) 1.25+
- A C compiler (required by [`github.com/mattn/go-sqlite3`](https://github.com/mattn/go-sqlite3) via CGO)
- [ExifTool](https://exiftool.org/) *(required for `picasa-sync`, `picasa-geo-check`, and `picasa-geo-sync`)*

## Installation

```bash
git clone https://github.com/mbee/picasa2xmp.git
cd picasa2xmp
make build
```

Or build directly with Go:

```bash
go build -o picasa2xmp ./cmd/picasa2xmp
```

## Quick Start (Migrating from Picasa)

```bash
# 1. Index your local photo library (automatically initializes media.db)
./picasa2xmp scan /path/to/photos

# 2. Import Picasa contacts, .picasa.ini files, and binary db3 metadata
./picasa2xmp picasa-import-contacts /path/to/contacts.xml
./picasa2xmp picasa-import /path/to/photos
./picasa2xmp picasa-import-db /path/to/Picasa2/db3

# 3. Inspect imported stats
./picasa2xmp picasa-stats

# 4. Preview XMP sync commands (dry-run) and sync to .xmp sidecars
./picasa2xmp picasa-sync /path/to/photos --dry-run
./picasa2xmp picasa-sync /path/to/photos

# 5. Review and sync GPS data
./picasa2xmp picasa-geo-check /path/to/photos --server
./picasa2xmp picasa-geo-sync /path/to/photos --dry-run
```

## CLI Reference

All commands accept the global `--db <path>` flag (default: `media.db`).

### Picasa to XMP Commands

See [GUIDELINES_METADATA.md](GUIDELINES_METADATA.md) for metadata mapping and idempotency rules.

| Command | Description |
| --- | --- |
| `picasa-import <dir>` | Recursively parse `.picasa.ini` files and import stars, faces, and contacts |
| `picasa-import-contacts <contacts.xml>` | Import contact IDs, names, and emails from Picasa `contacts.xml` |
| `picasa-import-db <db3_dir>` | Decode Picasa binary `thumbindex.db` and `*.pmp` files (tags, captions, face quality, GPS) |
| `picasa-stats` | Show summary counts of imported Picasa contacts, faces, stars, and top people |
| `picasa-contacts` | List all imported Picasa contacts |
| `picasa-faces [name]` | List files containing faces matching a contact name |
| `picasa-sync [dir] [-f file] [-o outdir] [-d]` | Sync stars, captions, tags, and MWG face regions to XMP sidecars via `exiftool` |
| `picasa-geo-check <dir> [-S] [--port 8080]` | Compare Picasa GPS coordinates against file/sidecar GPS; `-S` launches a local `127.0.0.1` review server with Google Maps links, apply, and invalidate actions |
| `picasa-geo-sync <dir> [-d]` | Batch-sync non-invalidated Picasa GPS coordinates to XMP sidecars |

---

### Library & Deduplication Commands

#### `scan [directory]`
Scan a directory to index new files, update moved files, and optionally detect removed files. If `directory` is omitted, uses the last scanned `root_dir` saved in the database.

```bash
./picasa2xmp scan /path/to/photos [flags]
```

| Flag | Description |
| --- | --- |
| `-d, --dry-run` | Preview changes without modifying the database |
| `--detect-remove` | Report indexed files that are no longer present on disk |
| `-v, --verbose` | Print every file checked |

#### `search`
Search indexed media using normalized (lowercase, accent-stripped) filenames and directory names.

```bash
./picasa2xmp search [flags]
```

| Flag | Description |
| --- | --- |
| `-n, --name string` | Filter by filename or directory |
| `-e, --ext string` | Filter by file extension (e.g., `.jpg`, `.mp4`) |
| `-s, --sort string` | Sort column: `created_at`, `modified_at`, `name`, `size`, `path`, `extension`, `last_seen` (default: `created_at`) |
| `-l, --limit int` | Maximum results to return (default: `20`) |
| `-f, --full-path` | Print full paths without truncation |

#### `duplicates`
Find identical files across the entire database (grouped by MD5 hash).

```bash
./picasa2xmp duplicates [flags]
```

| Flag | Description |
| --- | --- |
| `--check` | Verify each duplicate on disk and remove missing entries from DB |
| `-d, --dry-run` | Preview `--check` actions without modifying the database |
| `--generate-script` | Output a bash removal script grouped by directory (keeps the first copy per hash commented out) |

#### `compare [directory]`
Compare a local directory against the indexed database to identify already-archived files.

```bash
./picasa2xmp compare /path/to/folder [flags]
```

| Flag | Description |
| --- | --- |
| `-d, --dry-run` | Preview matches without modifying disk or database |
| `-m, --move` | Move matched duplicates to `--move-dir` |
| `--move-dir string` | Destination folder for `--move` (default: `duplicates_found`) |
| `--delete` | Delete matched duplicates from the source directory (mutually exclusive with `--move`) |
| `-r, --recursive` | Walk directory recursively (default: `true`) |
| `-v, --verbose` | Print every file checked, including unique files |

---

### Internal Tools

#### `migrate`
Backfills `name_normalized` and `dir_normalized` for pre-existing databases:

```bash
go run ./cmd/migrate -db media.db
```

## Database Schema

The SQLite database is automatically initialized on first run with the following tables:

- **`media`**: Core file index (`path`, `name`, `extension`, `size`, `mime_type`, `width`, `height`, `created_at`, `modified_at`, `make`, `model`, `gps_latitude`, `gps_longitude`, `duration`, `md5`, `name_normalized`, `dir_normalized`, `last_seen`).
- **`config`**: Key-value store (e.g., `root_dir`).
- **`picasa_contacts`**, **`picasa_metadata`**, **`picasa_faces`**, **`picasa_raw_metadata`**: Imported Picasa records linked to `media(path)`.

## Development

```bash
make fmt    # Format Go code
make vet    # Run go vet
make test   # Run unit and integration tests
make build  # Compile ./picasa2xmp binary
```

## License

This project is licensed under the MIT License — see [LICENSE](LICENSE) for details.
