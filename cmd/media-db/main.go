package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"personal-media-database/internal/database"
	"personal-media-database/internal/media"
	"sort"

	"github.com/spf13/cobra"
)

var (
        dbPath    = "media.db"
        db        *sql.DB

        nameFilter string
        extFilter  string
        sortField  string
        limitVal   int
        fullPath   bool
        dryRun     bool
        moveFiles  bool
        deleteFiles bool
        recursive  bool
        verbose    bool
        detectRemove bool
        generateScript bool
        checkDuplicates bool

        rootCmd = &cobra.Command{
                Use:   "media-db",
                Short: "Media Database CLI utility",
        }
)

func init() {
        scanCmd := &cobra.Command{
                Use:   "scan [directory]",
                Short: "Scan a directory and update the database",
                Args:  cobra.MaximumNArgs(1),
                Run: func(cmd *cobra.Command, args []string) {
                        targetDir := ""
                        if len(args) > 0 {
                                targetDir = args[0]
                        } else {
                                targetDir = media.GetConfig(db, "root_dir")
                                if targetDir == "" {
                                        log.Fatal("Error: No directory specified and no root_dir saved in config. Please specify a directory once.")
                                }
                        }

                        err := media.Scan(db, targetDir, detectRemove, dryRun, verbose)
                        if err != nil {
                                log.Fatal(err)
                        }
                },
        }

        scanCmd.Flags().BoolVarP(&dryRun, "dry-run", "d", false, "Preview changes without modifying DB")
        scanCmd.Flags().BoolVar(&detectRemove, "detect-remove", false, "Identify files in DB that are missing from disk")
        scanCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show each file being checked")

        searchCmd := &cobra.Command{
                Use:   "search",
                Short: "Search for files in the database",
                Run: func(cmd *cobra.Command, args []string) {
                        results, err := media.Search(db, nameFilter, extFilter, 0, sortField, true, limitVal, 0)
                        if err != nil {
                                log.Fatal(err)
                        }

                        if fullPath {
                                fmt.Printf("%-100s | %-10s\n", "Full Path", "Size")
                                fmt.Println(os.ExpandEnv(fmt.Sprintf("%0s", ""))) // Spacer logic simplified for monospaced
                        } else {
                                fmt.Printf("%-60s | %-10s\n", "Path", "Size")
                        }

                        for _, m := range results {
                                pathDisplay := m.Path
                                if !fullPath {
                                        pathDisplay = truncate(m.Path, 60)
                                }
                                fmt.Printf("%-60s | %-10d\n", pathDisplay, m.Size)
                        }
                },
        }

        searchCmd.Flags().StringVarP(&nameFilter, "name", "n", "", "Filter by name or directory")
        searchCmd.Flags().StringVarP(&extFilter, "ext", "e", "", "Filter by extension")
        searchCmd.Flags().StringVarP(&sortField, "sort", "s", "created_at", "Field to sort by")
        searchCmd.Flags().IntVarP(&limitVal, "limit", "l", 20, "Number of results")
        searchCmd.Flags().BoolVarP(&fullPath, "full-path", "f", false, "Display full file paths without truncation")

        duplicatesCmd := &cobra.Command{
                Use:   "duplicates",
                Short: "List all identical files in the database",
                Run: func(cmd *cobra.Command, args []string) {
                        dupes, err := media.FindDuplicates(db)
                        if err != nil {
                                log.Fatal(err)
                        }

                        if len(dupes) == 0 {
                                fmt.Println("No duplicate files found.")
                                return
                        }

                        if !generateScript {
                                for md5, paths := range dupes {
                                        fmt.Printf("MD5: %s (%d files)\n", md5, len(paths))
                                        for _, p := range paths {
                                                status := ""
                                                if checkDuplicates {
                                                        actualMd5, err := media.VerifyPath(db, p, dryRun)
                                                        if err != nil {
                                                                fmt.Printf(" [ERROR: %v]", err)
                                                        }
                                                        if actualMd5 == "" {
                                                                status = " [MISSING ON DISK]"
                                                                if !dryRun {
                                                                        status += " (REMOVED FROM DB)"
                                                                }
                                                        } else if actualMd5 != md5 {
                                                                status = " [HASH CHANGED]"
                                                        } else {
                                                                status = " [VERIFIED]"
                                                        }
                                                }
                                                fmt.Printf("  - %s%s\n", p, status)
                                        }
                                        fmt.Println()
                                }
                        } else {
                                // Group by directory for easier manual review
                                dirGroups := make(map[string][]string)
                                for md5, paths := range dupes {
                                        for i, p := range paths {
                                                dir := filepath.Dir(p)
                                                prefix := "rm"
                                                if i == 0 {
                                                        prefix = "# keep"
                                                }
                                                dirGroups[dir] = append(dirGroups[dir], fmt.Sprintf("%s \"%s\" # md5:%s", prefix, p, md5))
                                        }
                                }

                                fmt.Println("#!/bin/bash")
                                fmt.Println("# Duplicate removal script generated by media-db")
                                fmt.Println("# Review carefully! By default, the first file in each group is commented out with '# keep'.")

                                var dirs []string
                                for d := range dirGroups {
                                        dirs = append(dirs, d)
                                }
                                sort.Strings(dirs)

                                for _, d := range dirs {
                                        fmt.Printf("\n# Directory: %s\n", d)
                                        for _, line := range dirGroups[d] {
                                                fmt.Println(line)
                                        }
                                }
                        }
                },
        }

        duplicatesCmd.Flags().BoolVar(&generateScript, "generate-script", false, "Generate a bash script to remove duplicates")
        duplicatesCmd.Flags().BoolVar(&checkDuplicates, "check", false, "Verify duplicates against disk and update DB")

        compareCmd := &cobra.Command{
                Use:   "compare [directory]",
                Short: "Compare a local directory against the database",
                Args:  cobra.ExactArgs(1),
                Run: func(cmd *cobra.Command, args []string) {
                        if moveFiles && deleteFiles {
                                log.Fatal("Error: --move and --delete are mutually exclusive")
                        }

                        dir := args[0]
                        moveDir := ""
                        if moveFiles {
                                moveDir = "/mnt/c/Dev/personal-media-database/duplicates_found"
                                if !dryRun {
                                        os.MkdirAll(moveDir, 0755)
                                }
                        }
                        err := media.CompareDirectory(db, dir, moveDir, deleteFiles, dryRun, recursive, verbose)
                        if err != nil {
                                log.Fatal(err)
                        }
                },
        }

        compareCmd.Flags().BoolVarP(&dryRun, "dry-run", "d", false, "Preview changes without modifying disk or DB")
        compareCmd.Flags().BoolVarP(&moveFiles, "move", "m", false, "Move duplicates to a side folder")
        compareCmd.Flags().BoolVar(&deleteFiles, "delete", false, "DELETE duplicates from the source directory")
        compareCmd.Flags().BoolVarP(&recursive, "recursive", "r", true, "Recursively walk the directory")
        compareCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show each file being checked")

        rootCmd.AddCommand(scanCmd, searchCmd, compareCmd, duplicatesCmd)
}

func main() {
        var err error
        db, err = database.Connect(dbPath)
        if err != nil {
                log.Fatalf("Failed to connect to DB: %v", err)
        }
        defer db.Close()

        if err := rootCmd.Execute(); err != nil {
                os.Exit(1)
        }
}
func truncate(s string, max int) string {
	if len(s) > max { return "..." + s[len(s)-(max-3):] }
	return s
}
