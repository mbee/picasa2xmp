# Personal Media Database

A CLI utility for managing and searching metadata from multimedia files in a local SQLite database. It provides tools to search through your collection and identify duplicates in local directories by comparing them against the indexed database.

## Features

- **Blazing Fast Search**: Query your media by name, extension, size, and more.
- **Smart Scanning**: Index new files and automatically detect moved files using size and MD5 hash verification.
- **Duplicate Detection**: Compare any local directory against the database.
- **Metadata Management**: Stores detailed metadata including dimensions, timestamps, camera make/model, and GPS data (where available).
- **Fuzzy Search Support**: Includes normalized name and directory fields for accent-insensitive and case-insensitive searching.

## Installation

Ensure you have [Go](https://golang.org/doc/install) installed.

```bash
go build -o media-db ./cmd/media-db
```

## Usage

The main utility is `media-db`, which supports several commands.

### Scan

Scan a directory to index new files and update moved ones.

```bash
./media-db scan [directory] [flags]
```

**Arguments:**
- `directory`: Optional. The path to scan. If omitted, uses the last scanned directory stored in the database.

**Flags:**
- `-d, --dry-run`: Preview changes without modifying the database.
- `--detect-remove`: Identify and list files in the database that are no longer present on disk.
- `-v, --verbose`: Show detailed output for each file being checked.

### Duplicates

List all identical files across your entire database (grouped by MD5 hash).

```bash
./media-db duplicates
```

### Search

Search for records in the database.

```bash
./media-db search [flags]
```

**Flags:**
- `-n, --name string`: Filter by name or directory (normalized search)
- `-e, --ext string`: Filter by extension (e.g., .jpg, .mp4)
- `-s, --sort string`: Field to sort by (default "created_at")
- `-l, --limit int`: Number of results to display (default 20)
- `-f, --full-path`: Display full file paths without truncation

### Compare

Compare a local directory against the database to find identical files.

```bash
./media-db compare [directory] [flags]
```

**Arguments:**
- `directory`: The path to the local directory you want to check.

**Flags:**
- `-d, --dry-run`: Preview changes without modifying disk or database.
- `-m, --move`: Move duplicates found in the local directory to a `duplicates_found` folder.
- `--delete`: DELETE duplicates from the source directory (use with caution).
- `-r, --recursive`: Recursively walk the directory (default true).
- `-v, --verbose`: Show detailed output for each file being checked.

## Database Schema

The tool uses a SQLite database (`media.db`) with the following structure:

- `path`: Full path to the file (Primary Key).
- `name`, `extension`, `size`: Basic file information.
- `mime_type`, `width`, `height`, `duration`: Media-specific metadata.
- `created_at`, `modified_at`: Timestamps.
- `make`, `model`: Camera information.
- `gps_latitude`, `gps_longitude`: Location data.
- `md5`: File hash for integrity and duplicate checks.
- `name_normalized`, `dir_normalized`: Fields for optimized searching.
- `last_seen`: Timestamp of the last time the file was confirmed on disk.

## Internal Tools

### Migration / Normalization

The `migrate` tool is used to populate normalization fields for existing database entries to improve search performance.

```bash
go run ./cmd/migrate/main.go
```
