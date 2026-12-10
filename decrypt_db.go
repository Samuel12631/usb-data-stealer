//go:build ignore
// +build ignore

package main

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"

	_ "github.com/mattn/go-sqlite3"
)

// This tool decrypts and displays the encrypted database
// Run: go run decrypt_db.go -config /path/to/config.yaml

func main() {
	configPath := flag.String("config", "", "Path to config.yaml")
	flag.Parse()

	cfg := loadConfig(*configPath)
	setupLogging(cfg)

	collector, err := NewCollector(cfg)
	if err != nil {
		log.Fatalf("Failed to create collector: %v", err)
	}
	defer collector.Close()

	db := collector.db
	crypto := collector.crypto

	// Show devices
	fmt.Println("=== DEVICES ===")
	rows, err := db.Query(`SELECT device_id, label, first_seen, last_seen, total_files, total_bytes FROM devices`)
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()

	for rows.Next() {
		var deviceID, label string
		var firstSeen, lastSeen string
		var totalFiles, totalBytes int64
		rows.Scan(&deviceID, &label, &firstSeen, &lastSeen, &totalFiles, &totalBytes)
		fmt.Printf("  %s | %s | %s -> %s | %d files | %d bytes\n", deviceID[:16]+"...", label, firstSeen, lastSeen, totalFiles, totalBytes)
	}

	// Show files (decrypted)
	fmt.Println("\n=== FILES (decrypted) ===")
	rows, err = db.Query(`
		SELECT f.device_id, f.rel_path_enc, f.path_lookup, f.size, f.mod_time, f.hash_enc, f.copied_at, f.copy_status, d.label
		FROM files f
		JOIN devices d ON f.device_id = d.device_id
		ORDER BY f.copied_at DESC
	`)
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var deviceID, relPathEnc, pathLookup, hashEnc, copiedAt, copyStatus, label string
		var size int64
		var modTime string

		rows.Scan(&deviceID, &relPathEnc, &pathLookup, &size, &modTime, &hashEnc, &copiedAt, &copyStatus, &label)

		// Decrypt path
		relPath, err := crypto.Decrypt(relPathEnc)
		if err != nil {
			relPath = "[DECRYPT ERROR]"
		}

		// Decrypt hash
		hash := ""
		if hashEnc != "" {
			h, err := crypto.Decrypt(hashEnc)
			if err != nil {
				hash = "[DECRYPT ERROR]"
			} else {
				hash = h[:16] + "..."
			}
		}

		fmt.Printf("  [%s] %s | %d bytes | %s | %s | %s\n", label, relPath, size, modTime, hash, copyStatus)
		count++
		if count >= 50 {
			fmt.Println("  ... (showing first 50)")
			break
		}
	}

	// Stats
	var totalFiles, totalBytes int64
	db.QueryRow("SELECT COUNT(*), SUM(size) FROM files").Scan(&totalFiles, &totalBytes)
	fmt.Printf("\nTotal: %d files, %d bytes (%.2f MB)\n", totalFiles, totalBytes, float64(totalBytes)/1024/1024)
}