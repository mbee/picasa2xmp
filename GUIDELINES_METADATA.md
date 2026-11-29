# Metadata Synchronization Guidelines

This project follows strict rules for synchronizing Picasa metadata to image files (JPG/RAW) to ensure data integrity and idempotency.

## 1. Idempotency Principles
- **No Redundant Tags**: Before writing a tag (e.g., `Rating`), check if it already exists and matches the target value.
- **Region Merging**: When syncing faces, check the existing `XMP-mwg-rs:RegionList`. Do not add a face if a region with the same name and approximate coordinates already exists.
- **Geo-Data Precision**: GPS coordinates are considered identical if they are within a 1-meter margin of error (~0.00001 degrees) on all axes. Do not overwrite existing EXIF/XMP GPS data if it already matches the Picasa database within this threshold.
- **Hash Verification**: Use the `backuphash` or file MD5 to ensure we aren't re-processing unchanged files if a "synced" flag is added to the database in the future.

## 2. File Handling
- **Sidecar Preference**: For RAW files (e.g., `.cr2`, `.nef`, `.arw`), always prefer writing to an `.xmp` sidecar. If one exists, enrich it; do not overwrite.
- **JPG/TIFF**: Write directly to the file header unless a sidecar strategy is explicitly requested.
- **Safety First**: 
    - Always support `--dry-run` to output the exact `exiftool` command.
    - Support `--output-dir` to write the modified file to a new location instead of in-place.
    - Support `--single-file` for targeted testing.

## 3. Picasa to XMP Mapping
- **Star** (`star=yes`) -> `XMP:Rating=5`
- **Face** (`rect64`) -> `XMP-mwg-rs:RegionInfo`
    - `RegionType` = "Face"
    - `RegionArea` = Normalized coordinates (0..1)
    - `RegionName` = Contact Name
- **Caption** -> `XMP:Description` and `IPTC:Caption-Abstract`
