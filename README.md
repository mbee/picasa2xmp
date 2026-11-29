# Personal Media Database

[![Go Version](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A Go CLI utility for indexing, searching, deduplicating, and managing metadata for large local photo and media collections in a SQLite database — including tooling to migrate legacy **Google Picasa** metadata (stars, face tags, contacts, captions, and GPS coordinates) to standard XMP sidecars.

## Features

- **Smart Directory Scanning**: Indexes files into SQLite, detects moved files via size + name + MD5 verification, and reports missing files (`--detect-remove`).
- **Fast Accent-Insensitive Search**: Queries media by normalized filename, directory, or extension.
- **Duplicate Management**:
  - Identify identical files across your library (`duplicates`), verify them on disk (`--check`), or generate a reviewable cleanup script (`--generate-script`).
  - Compare any incoming directory against your indexed library (`compare`), with `--dry-run`, `--move`, or `--delete`.
- **Legacy Picasa Migration**:
  - Import `.picasa.ini` metadata (stars, faces, filters, crops), `contacts.xml`, and binary Picasa `db3` files (`thumbindex.db` / `*.pmp`).
  - Sync ratings, captions, tags, and MWG face regions to XMP sidecars via `exiftool`.
  - Compare Picasa GPS coordinates against file/sidecar EXIF/XMP data, with an optional local review HTTP server (`picasa-geo-check --server`) and batch GPS sync (`picasa-geo-sync`).

## Requirements

- [Go](https://go.dev/doc/install) 1.25+
- A C compiler (required by [`github.com/mattn/go-sqlite3`](https://github.com/mattn/go-sqlite3) via CGO)
- [ExifTool](https://exiftool.org/) *(optional — required only for `picasa-sync`, `picasa-geo-check`, and `picasa-geo-sync`)*

## Installation

```bash
git clone <repository-url>
cd personal-media-database
make build
```

Or build directly with Go:

```bash
go build -o media-db ./cmd/media-db
```

## Quick Start

```bash
# Index your media library (automatically initializes media.db)
./media-db scan /path/to/photos

# Search with accent-insensitive matching
./media-db search -n "vacances" -e .jpg

# List duplicates in the database
./media-db duplicates

# Check an incoming folder for files already in your library
./media-db compare /path/to/new-imports --dry-run
```

## CLI Reference

All commands accept the global `--db <path>` flag (default: `media.db`).

### Core Commands

#### `scan [directory]`
Scan a directory to index new files, update moved files, and optionally detect removed files. If `directory` is omitted, uses the last scanned `root_dir` saved in the database.

```bash
./media-db scan /path/to/photos [flags]
```

| Flag | Description |
| --- | --- |
| `-d, --dry-run` | Preview changes without modifying the database |
| `--detect-remove` | Report indexed files that are no longer present on disk |
| `-v, --verbose` | Print every file checked |

#### `search`
Search indexed media using normalized (lowercase, accent-stripped) filenames and directory names.

```bash
./media-db search [flags]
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
./media-db duplicates [flags]
```

| Flag | Description |
| --- | --- |
| `--check` | Verify each duplicate on disk and remove missing entries from DB |
| `-d, --dry-run` | Preview `--check` actions without modifying the database |
| `--generate-script` | Output a bash removal script grouped by directory (keeps the first copy per hash commented out) |

#### `compare [directory]`
Compare a local directory against the indexed database to identify already-archived files.

```bash
./media-db compare /path/to/folder [flags]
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

### Picasa Metadata Commands

See [GUIDELINES_METADATA.md](GUIDELINES_METADATA.md) for the metadata mapping and idempotency rules.

| Command | Description |
| --- | --- |
| `picasa-import <dir>` | Recursively parse `.picasa.ini` files and import stars, faces, and contacts |
| `picasa-import-contacts <contacts.xml>` | Import contact IDs, names, and emails from Picasa `contacts.xml` |
| `picasa-import-db <db3_dir>` | Decode Picasa binary `thumbindex.db` and `*.pmp` files (tags, captions, face quality, GPS) |
| `picasa-stats` | Show summary counts of imported Picasa contacts, faces, stars, and top people |
| `picasa-contacts` | List all imported Picasa contacts |
| `picasa-faces [name]` | List files containing faces matching a contact name |
| `picasa-sync [dir] [-f file] [-o outdir] [-d]` | Sync stars, captions, tags, and MWG face regions to XMP sidecars via `exiftool` |
| `picasa-geo-check <dir> [-S] [--port 8080]` | Compare Picasa GPS coordinates against file/sidecar GPS; `-S` launches a local `127.0.0.1` review server with Google Maps links, one-click apply, and invalidate actions |
| `picasa-geo-sync <dir> [-d]` | Batch-sync non-invalidated Picasa GPS coordinates to XMP sidecars |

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
make build  # Compile ./media-db binary
```

## License

This project is licensed under the MIT License — see [LICENSE](LICENSE) for details.
