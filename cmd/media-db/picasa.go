package main

import (
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"personal-media-database/internal/database"
	"personal-media-database/internal/media"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

func init() {
	picasaImportCmd := &cobra.Command{
		Use:   "picasa-import [directory]",
		Short: "Scan directory for Picasa.ini files and import metadata",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			targetDir := args[0]
			absDir, err := filepath.Abs(targetDir)
			if err != nil {
				log.Fatal(err)
			}

			if err := database.InitPicasaTables(db); err != nil {
				log.Fatalf("Failed to initialize Picasa tables: %v", err)
			}

			fmt.Printf("Scanning %s for Picasa metadata...\n", absDir)

			count := 0
			err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				name := d.Name()
				if !d.IsDir() && (strings.EqualFold(name, ".picasa.ini") || strings.EqualFold(name, "picasa.ini")) {
					fmt.Printf("Processing %s\n", path)
					info, err := media.ParsePicasaIni(path)
					if err != nil {
						fmt.Printf("  Error parsing %s: %v\n", path, err)
						return nil
					}

					err = media.ImportPicasaData(db, filepath.Dir(path), info)
					if err != nil {
						fmt.Printf("  Error importing data from %s: %v\n", path, err)
						return nil
					}
					count++
				}
				return nil
			})

			if err != nil {
				log.Fatal(err)
			}
			fmt.Printf("Done. Processed %d Picasa metadata files.\n", count)
		},
	}

	rootCmd.AddCommand(picasaImportCmd)

	picasaStatsCmd := &cobra.Command{
		Use:   "picasa-stats",
		Short: "Display statistics about imported Picasa metadata",
		Run: func(cmd *cobra.Command, args []string) {
			stats, err := media.GetPicasaStats(db)
			if err != nil {
				log.Fatal(err)
			}

			fmt.Println("Picasa Metadata Statistics:")
			fmt.Printf("  - Total Contacts: %v\n", stats["contacts"])
			fmt.Printf("  - Total Faces:    %v\n", stats["faces"])
			fmt.Printf("  - Starred Photos: %v\n", stats["starred"])
			fmt.Printf("  - Advanced Binary Records: %v\n", stats["raw_metadata"])

			if top, ok := stats["top_people"].([]string); ok && len(top) > 0 {
				fmt.Println("\nTop People by Face Count:")
				for _, p := range top {
					fmt.Printf("  - %s\n", p)
				}
			}
		},
	}

	picasaFacesCmd := &cobra.Command{
		Use:   "picasa-faces [contact-name]",
		Short: "List files containing faces for a specific contact (fuzzy match)",
		Args:  cobra.MaximumNArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			filter := ""
			if len(args) > 0 {
				filter = args[0]
			}

			query := `
				SELECT f.path, c.name, f.rect64 
				FROM picasa_faces f 
				JOIN picasa_contacts c ON f.contact_id = c.id 
				WHERE c.name LIKE ? 
				ORDER BY c.name, f.path`
			
			rows, err := db.Query(query, "%"+filter+"%")
			if err != nil {
				log.Fatal(err)
			}
			defer rows.Close()

			fmt.Printf("%-60s | %-20s | %-16s\n", "File Path", "Person", "Rect64")
			fmt.Println(strings.Repeat("-", 100))
			for rows.Next() {
				var path, name, rect string
				rows.Scan(&path, &name, &rect)
				fmt.Printf("%-60s | %-20s | %-16s\n", truncate(path, 60), name, rect)
			}
		},
	}

	picasaContactsCmd := &cobra.Command{
		Use:   "picasa-contacts",
		Short: "List all Picasa contacts",
		Run: func(cmd *cobra.Command, args []string) {
			contacts, err := media.GetPicasaContacts(db)
			if err != nil {
				log.Fatal(err)
			}

			fmt.Printf("%-20s | %-30s | %-20s\n", "ID", "Name", "Email")
			fmt.Println(strings.Repeat("-", 75))
			for _, c := range contacts {
				fmt.Printf("%-20s | %-30s | %-20s\n", c.ID, c.Name, c.Email)
			}
		},
	}

	rootCmd.AddCommand(picasaStatsCmd, picasaFacesCmd, picasaContactsCmd)

	var syncFile string
	var syncOutputDir string
	var syncDryRun bool

	picasaSyncCmd := &cobra.Command{
		Use:   "picasa-sync [directory]",
		Short: "Sync Picasa metadata from database to physical files or sidecars",
		Run: func(cmd *cobra.Command, args []string) {
			if syncFile != "" {
				res, err := media.SyncPicasaToFile(db, syncFile, syncOutputDir, syncDryRun)
				if err != nil {
					log.Fatal(err)
				}
				fmt.Println(res)
				return
			}

			if len(args) == 0 {
				log.Fatal("Error: Please specify a directory or use --file")
			}

			targetDir := args[0]
			absDir, err := filepath.Abs(targetDir)
			if err != nil {
				log.Fatal(err)
			}

			// Iterate through files in DB that are in this directory
			rows, err := db.Query("SELECT path FROM picasa_metadata WHERE path LIKE ?", absDir+"%")
			if err != nil {
				log.Fatal(err)
			}
			defer rows.Close()

			count := 0
			for rows.Next() {
				var path string
				rows.Scan(&path)
				
				if syncDryRun {
					fmt.Printf("[DRY-RUN] Syncing %s\n", path)
				} else {
					fmt.Printf("Syncing %s...\n", path)
				}

				res, err := media.SyncPicasaToFile(db, path, syncOutputDir, syncDryRun)
				if err != nil {
					fmt.Printf("  Error: %v\n", err)
				} else if syncDryRun {
					fmt.Printf("  Command: %s\n", res)
				}
				count++
			}
			fmt.Printf("Done. Processed %d files.\n", count)
		},
	}

	picasaSyncCmd.Flags().StringVarP(&syncFile, "file", "f", "", "Sync a single file")
	picasaSyncCmd.Flags().StringVarP(&syncOutputDir, "output-dir", "o", "", "Output modified files to this directory (instead of in-place)")
	picasaSyncCmd.Flags().BoolVarP(&syncDryRun, "dry-run", "d", false, "Preview exiftool commands without executing them")

	rootCmd.AddCommand(picasaSyncCmd)

	picasaImportContactsCmd := &cobra.Command{
		Use:   "picasa-import-contacts [contacts.xml]",
		Short: "Import contacts from Picasa contacts.xml file",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			path := args[0]
			contacts, err := media.ParseContactsXml(path)
			if err != nil {
				log.Fatalf("Failed to parse contacts.xml: %v", err)
			}

			if err := database.InitPicasaTables(db); err != nil {
				log.Fatalf("Failed to initialize Picasa tables: %v", err)
			}

			tx, err := db.Begin()
			if err != nil {
				log.Fatal(err)
			}
			defer tx.Rollback()

			stmt, err := tx.Prepare("INSERT INTO picasa_contacts (id, name, email) VALUES (?, ?, ?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, email=excluded.email")
			if err != nil {
				log.Fatal(err)
			}
			defer stmt.Close()

			for _, c := range contacts {
				if _, err := stmt.Exec(c.ID, c.Name, c.Email); err != nil {
					fmt.Printf("Error importing contact %s: %v\n", c.Name, err)
				}
			}

			if err := tx.Commit(); err != nil {
				log.Fatal(err)
			}

			fmt.Printf("Successfully imported %d contacts.\n", len(contacts))
		},
	}

	picasaImportDBCmd := &cobra.Command{
		Use:   "picasa-import-db [db3_directory]",
		Short: "Import advanced binary data from Picasa db3 directory",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			db3Dir := args[0]
			
			// 1. Get Paths from thumbindex.db
			thumbPath := filepath.Join(db3Dir, "thumbindex.db")
			paths, err := media.DecodeThumbIndex(thumbPath)
			if err != nil {
				log.Fatalf("Failed to decode thumbindex.db: %v", err)
			}
			fmt.Printf("Found %d file entries in thumbindex.db\n", len(paths))

			// 2. Load relevant PMP files
			var tagsPMP, faceQualPMP, captionPMP, latPMP, longPMP *media.PMPField
			tagsPMP, _ = media.DecodePMP(filepath.Join(db3Dir, "imagedata_tags.pmp"))
			faceQualPMP, _ = media.DecodePMP(filepath.Join(db3Dir, "imagedata_facequality.pmp"))
			captionPMP, _ = media.DecodePMP(filepath.Join(db3Dir, "imagedata_caption.pmp"))
			latPMP, _ = media.DecodePMP(filepath.Join(db3Dir, "imagedata_lat.pmp"))
			longPMP, _ = media.DecodePMP(filepath.Join(db3Dir, "imagedata_long.pmp"))

			if err := database.InitPicasaTables(db); err != nil {
				log.Fatalf("Failed to initialize Picasa tables: %v", err)
			}

			pathMap := media.LoadPathMap(db)

			tx, err := db.Begin()
			if err != nil { log.Fatal(err) }
			defer tx.Rollback()

			stmt, err := tx.Prepare(`INSERT INTO picasa_raw_metadata (path, face_quality_avg, global_tags, picasa_caption, lat, long) 
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET 
				face_quality_avg=excluded.face_quality_avg, global_tags=excluded.global_tags, picasa_caption=excluded.picasa_caption,
				lat=excluded.lat, long=excluded.long`)
			if err != nil { log.Fatal(err) }
			defer stmt.Close()

			count := 0
			// 1. Process Folder Metadata (AlbumData)
			albumPaths, _ := media.DecodePMP(filepath.Join(db3Dir, "albumdata_filename.pmp"))
			albumLat, _ := media.DecodePMP(filepath.Join(db3Dir, "albumdata_lat.pmp"))
			albumLong, _ := media.DecodePMP(filepath.Join(db3Dir, "albumdata_long.pmp"))

			if albumPaths != nil && albumLat != nil && albumLong != nil {
				pathList := albumPaths.Data.([]string)
				latList := albumLat.Data.([]float64)
				longList := albumLong.Data.([]float64)

				for i, p := range pathList {
					if i >= len(latList) || i >= len(longList) { break }
					if latList[i] == 0 && longList[i] == 0 { continue }

					resolvedPath := media.ResolvePicasaPathOptimized(pathMap, p)
					_, err := stmt.Exec(resolvedPath, 0, "", "", latList[i], longList[i])
					if err == nil { count++ }
				}
				fmt.Printf("Successfully imported geo data for %d folders.\n", count)
			}

			// 2. Process File Metadata (ImageData) - requires accurate index from thumbindex.db
			fileCount := 0
			if tagsPMP != nil || faceQualPMP != nil || captionPMP != nil || latPMP != nil {
				for i, p := range paths {
					resolvedPath := media.ResolvePicasaPathOptimized(pathMap, p)
					var tags, caption string
					var faceQual, lat, long float64

					if tagsPMP != nil && i < len(tagsPMP.Data.([]string)) {
						tags = tagsPMP.Data.([]string)[i]
					}
					if captionPMP != nil && i < len(captionPMP.Data.([]string)) {
						caption = captionPMP.Data.([]string)[i]
					}
					if faceQualPMP != nil && i < len(faceQualPMP.Data.([]uint32)) {
						faceQual = float64(faceQualPMP.Data.([]uint32)[i])
					}
					if latPMP != nil && i < len(latPMP.Data.([]float64)) {
						lat = latPMP.Data.([]float64)[i]
					}
					if longPMP != nil && i < len(longPMP.Data.([]float64)) {
						long = longPMP.Data.([]float64)[i]
					}

					if tags != "" || caption != "" || faceQual > 0 || lat != 0 || long != 0 {
						// Use original path if resolved path is still Windows-style or empty
						targetPath := resolvedPath
						if targetPath == "" || strings.Contains(targetPath, "\\") {
							// Basic normalization at least
							targetPath = strings.ReplaceAll(p, "\\", "/")
							if strings.Contains(targetPath, ":/") {
								targetPath = "/mnt/" + strings.ToLower(targetPath[0:1]) + targetPath[2:]
							}
						}
						// Clean up double slashes
						targetPath = filepath.Clean(targetPath)

						_, err := stmt.Exec(targetPath, faceQual, tags, caption, lat, long)

						if err == nil { fileCount++ }
					}

				}
				fmt.Printf("Successfully imported advanced metadata for %d files.\n", fileCount)
			}

			if err := tx.Commit(); err != nil { log.Fatal(err) }
		},
	}

	var useGeoServer bool

	picasaGeoCheckCmd := &cobra.Command{
		Use:   "picasa-geo-check [directory]",
		Short: "Compare geo metadata from Picasa vs actual files",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			targetDir := args[0]
			absTarget, _ := filepath.Abs(targetDir)
			targetBase := filepath.Base(absTarget)

			// 1. Get all local files in this directory from our media table
			localRows, err := db.Query("SELECT path FROM media WHERE path LIKE ?", absTarget+"%")
			if err != nil { log.Fatal(err) }
			defer localRows.Close()

			localFiles := make(map[string]bool)
			for localRows.Next() {
				var p string
				localRows.Scan(&p)
				localFiles[p] = true
			}

			// 2. Query Picasa metadata
			rows, err := db.Query("SELECT path, lat, long FROM picasa_raw_metadata WHERE lat != 0 OR long != 0")
			if err != nil { log.Fatal(err) }
			defer rows.Close()

			type geoEntry struct { 
				path string
				pLat, pLon float64
				fLat, fLon float64
			}
			geoStore := make(map[int]geoEntry)
			geoCounter := 1

			if useGeoServer {
				http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
					parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
					if len(parts) < 2 {
						http.NotFound(w, r)
						return
					}

					action := parts[0]
					var id int
					fmt.Sscanf(parts[1], "%d", &id)

					entry, ok := geoStore[id]
					if !ok {
						http.NotFound(w, r)
						return
					}

					switch action {
					case "map":
						url := fmt.Sprintf("https://www.google.com/maps/search/?api=1&query=%f,%f", entry.pLat, entry.pLon)
						// If file data exists, use Directions to show both points as pins
						if entry.fLat != 0 || entry.fLon != 0 {
							url = fmt.Sprintf("https://www.google.com/maps/dir/?api=1&origin=%f,%f&destination=%f,%f&travelmode=walking", 
								entry.pLat, entry.pLon, entry.fLat, entry.fLon)
						}
						http.Redirect(w, r, url, http.StatusFound)
					case "apply":
						// Write to XMP sidecar
						out, err := exec.Command("exiftool", "-P", "-overwrite_original",
							fmt.Sprintf("-GPSLatitude=%f", entry.pLat),
							fmt.Sprintf("-GPSLongitude=%f", entry.pLon),
							"-srcfile", "%d%f.xmp", entry.path).CombinedOutput()

						if err != nil {
							fmt.Fprintf(w, "Error applying coordinates: %v\n\nOutput: %s", err, string(out))
						} else {
							fmt.Fprintf(w, "Successfully applied Picasa GPS to sidecar for: %s", entry.path)
						}
					case "invalidate":
						_, err := db.Exec("UPDATE picasa_raw_metadata SET geo_invalidated = 1 WHERE path = ?", entry.path)
						if err != nil {
							fmt.Fprintf(w, "Error invalidating record: %v", err)
						} else {
							fmt.Fprintf(w, "Record marked as invalid. Future syncs will skip this file: %s", entry.path)
						}
					default:
						http.NotFound(w, r)
					}
				})
				go func() {
					http.ListenAndServe(":8080", nil)
				}()
			}

			colWidth := 10
			actionWidth := 10
			if useGeoServer { 
				colWidth = 30 
				actionWidth = 20

				fmt.Printf("%-60s | %-*s | %-*s | %-*s | %s\n", "File Path", colWidth, "google map", actionWidth, "Apply", actionWidth, "Invalidate", "Match")
				fmt.Println(strings.Repeat("-", 170))
			} else {
				fmt.Printf("%-60s | %-10s | %-10s | %s\n", "File Path", "Picasa", "File GPS", "Match")
				fmt.Println(strings.Repeat("-", 120))
			}

			total := 0
			match := 0
			both := 0

			for rows.Next() {
				var pPath string
				var pLat, pLong float64
				rows.Scan(&pPath, &pLat, &pLong)

				if strings.HasSuffix(pPath, "/") { continue }

				// Reconciliation
				var matchedLocalPath string
				cleanPPath := filepath.Clean(pPath)

				if localFiles[cleanPPath] {
				        matchedLocalPath = cleanPPath
				} else {
				        if !strings.Contains(strings.ToLower(pPath), strings.ToLower(targetBase)) {
				                continue
				        }
				        fname := filepath.Base(pPath)

				        var bestMatch string
				        bestScore := 0
				        pParts := strings.Split(cleanPPath, "/")

				        for lp := range localFiles {
				                if strings.EqualFold(filepath.Base(lp), fname) {
				                        lParts := strings.Split(lp, "/")
				                        score := 0
				                        for i := 1; i <= len(pParts) && i <= len(lParts); i++ {
				                                if strings.EqualFold(pParts[len(pParts)-i], lParts[len(lParts)-i]) {
				                                        score++
				                                } else {
				                                        break
				                                }
				                        }

				                        if score > bestScore {
				                                bestScore = score
				                                bestMatch = lp
				                        }
				                }
				        }

				        // Threshold for matching:
				        // 1. If score >= 3 (filename + parent + grandparent), we are fairly confident.
				        // 2. If score == 2 (filename + parent), only match if the parent is NOT a generic folder name.
				        if bestScore >= 3 {
				                matchedLocalPath = bestMatch
				        } else if bestScore == 2 {
				                parent := pParts[len(pParts)-2]
				                if !isGenericFolderName(parent) {
				                        matchedLocalPath = bestMatch
				                }
				        }
				}
				if matchedLocalPath == "" { continue }

				total++

				// Check file metadata (XMP sidecar first, then the file itself)
				out, err := exec.Command("exiftool", "-gpslatitude", "-gpslongitude", "-n", "-s", "-s", "-srcfile", "%d%f.xmp", "-srcfile", "@", matchedLocalPath).Output()
				var fLat, fLong float64
				if err == nil {
					lines := strings.Split(string(out), "\n")
					for _, l := range lines {
						if strings.HasPrefix(l, "GPSLatitude: ") { fmt.Sscanf(l, "GPSLatitude: %f", &fLat) }
						if strings.HasPrefix(l, "GPSLongitude: ") { fmt.Sscanf(l, "GPSLongitude: %f", &fLong) }
					}
				}

				pDisplay := fmt.Sprintf("%.4f,%.4f", pLat, pLong)
				fDisplay := fmt.Sprintf("%.4f,%.4f", fLat, fLong)
				applyUrl := "-"
				invalidUrl := "-"

				if useGeoServer {
					geoStore[geoCounter] = geoEntry{path: matchedLocalPath, pLat: pLat, pLon: pLong, fLat: fLat, fLon: fLong}
					pDisplay = fmt.Sprintf("http://localhost:8080/map/%d", geoCounter)
					applyUrl = fmt.Sprintf("http://localhost:8080/apply/%d", geoCounter)
					invalidUrl = fmt.Sprintf("http://localhost:8080/invalidate/%d", geoCounter)
					geoCounter++
				}

				status := "Only Picasa"
				if fLat != 0 || fLong != 0 {
					both++
					if media.CompareGeo(pLat, pLong, fLat, fLong) {
						status = "MATCH"
						match++
					} else {
						status = fmt.Sprintf("DIFF (%.5f vs %.5f)", pLat, fLat)
					}
				}

				if useGeoServer {
					fmt.Printf("%-60s | %-*s | %-*s | %-*s | %s\n", truncate(matchedLocalPath, 60), colWidth, pDisplay, actionWidth, applyUrl, actionWidth, invalidUrl, status)
				} else {
					fmt.Printf("%-60s | %-10s | %-10s | %s\n", truncate(matchedLocalPath, 60), pDisplay, fDisplay, status)
				}
			}

			fmt.Println(strings.Repeat("-", 120))
			fmt.Printf("Total with Picasa Geo: %d\n", total)
			fmt.Printf("Files with both:      %d\n", both)
			fmt.Printf("Identical matches:    %d\n", match)
			if both > 0 {
				fmt.Printf("Sync Percentage:      %.1f%%\n", float64(match)/float64(both)*100.0)
			}

			if useGeoServer {
				fmt.Println("\nGeo Server is running on http://localhost:8080. Press Ctrl+C to exit.")
				sigChan := make(chan os.Signal, 1)
				signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
				<-sigChan
				fmt.Println("\nShutting down geo server...")
			}
		},
	}

	picasaGeoCheckCmd.Flags().BoolVarP(&useGeoServer, "server", "S", false, "Start a local HTTP server to preview locations in Google Maps")

	picasaGeoSyncCmd := &cobra.Command{
		Use:   "picasa-geo-sync [directory]",
		Short: "Batch sync Picasa GPS data to XMP sidecars (skips invalidated records)",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			targetDir := args[0]
			absTarget, _ := filepath.Abs(targetDir)

			// Get all records in this subtree that are NOT invalidated
			rows, err := db.Query("SELECT path FROM picasa_raw_metadata WHERE path LIKE ? AND geo_invalidated = 0", absTarget+"%")
			if err != nil { log.Fatal(err) }
			defer rows.Close()

			count := 0
			for rows.Next() {
				var path string
				rows.Scan(&path)
				
				res, err := media.SyncPicasaGeoToFile(db, path, syncDryRun)
				if err != nil {
					fmt.Printf("Error syncing %s: %v\n", path, err)
				} else {
					if !syncDryRun || !strings.Contains(res, "Skipping") {
						fmt.Printf("%s: %s\n", path, res)
						count++
					}
				}
			}
			fmt.Printf("Done. Processed %d records.\n", count)
		},
	}

	picasaGeoSyncCmd.Flags().BoolVarP(&syncDryRun, "dry-run", "d", false, "Preview exiftool commands without executing them")

	rootCmd.AddCommand(picasaImportContactsCmd, picasaImportDBCmd, picasaGeoCheckCmd, picasaGeoSyncCmd)
}

func isGenericFolderName(name string) bool {
	name = strings.ToLower(name)
	generics := []string{"eos5d", "eos100d", "raw", "jpg", "jpeg", "dcim", "100canon", "eos1000d", "eos", "canon"}
	for _, g := range generics {
		if name == g || strings.HasPrefix(name, "day") {
			return true
		}
	}
	return false
}
