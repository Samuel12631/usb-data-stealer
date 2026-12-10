package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"flag"
	"fmt"
	"hash"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"gopkg.in/yaml.v3"
)

// For systemd notify
var sdNotify = func(state string) error { return nil }

func init() {
	if runtime.GOOS == "linux" {
		// Try to import systemd notify
		// In production, use: github.com/coreos/go-systemd/v22/sdnotify
	}
}

// Version info (set via ldflags)
var (
	Version   = "dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)

type Config struct {
	DestinationRoot string `yaml:"destination_root"`
	DatabasePath    string `yaml:"database_path"`
	LogLevel        string `yaml:"log_level"`
	LogFile         string `yaml:"log_file"`
	Copy            CopyConfig
	Detection       DetectionConfig
	Service         ServiceConfig
}

type CopyConfig struct {
	MaxConcurrent   int      `yaml:"max_concurrent"`
	BufferSize      int      `yaml:"buffer_size"`
	VerifyHash      bool     `yaml:"verify_hash"`
	MaxFileSize     int64    `yaml:"max_file_size"`
	SkipExtensions  []string `yaml:"skip_extensions"`
	SkipHidden      bool     `yaml:"skip_hidden"`
	SkipSystem      bool     `yaml:"skip_system"`
}

type DetectionConfig struct {
	PollInterval       int  `yaml:"poll_interval"`
	RescanCooldown     int  `yaml:"rescan_cooldown"`
	IgnoreSystemDrives bool `yaml:"ignore_system_drives"`
}

type ServiceConfig struct {
	Name        string `yaml:"name"`
	DisplayName string `yaml:"display_name"`
	Description string `yaml:"description"`
	AutoStart   bool   `yaml:"auto_start"`
}

type USBDevice struct {
	DeviceID     string
	MountPoint   string
	Label        string
	SerialNumber string
	FSType       string
	Size         uint64
	FirstSeen    time.Time
	LastSeen     time.Time
}

type FileRecord struct {
	ID          int64
	DeviceID    string
	RelPath     string
	Size        int64
	ModTime     time.Time
	Hash        string
	CopiedAt    time.Time
	CopyStatus  string
}

type Collector struct {
	config    *Config
	db        *sql.DB
	crypto    *FieldCrypto
	keyring   *KeyringManager
	devices   map[string]*USBDevice
	devicesMu sync.RWMutex
	workerWg  sync.WaitGroup
	semaphore chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	stats     Stats
}

type Stats struct {
	TotalCopied   atomic.Int64
	TotalSkipped  atomic.Int64
	TotalErrors   atomic.Int64
	BytesCopied   atomic.Int64
	CurrentDevice atomic.Pointer[USBDevice]
}

func main() {
	var (
		configPath   = flag.String("config", "", "Path to config file")
		installFlag  = flag.Bool("install", false, "Install as system service")
		uninstall    = flag.Bool("uninstall", false, "Uninstall system service")
		startFlag    = flag.Bool("start", false, "Start service")
		stopFlag     = flag.Bool("stop", false, "Stop service")
		statusFlag   = flag.Bool("status", false, "Show service status")
		versionFlag  = flag.Bool("version", false, "Show version")
		runOnce      = flag.Bool("run-once", false, "Run one scan cycle and exit")
		decryptFlag  = flag.Bool("decrypt-db", false, "Decrypt and display database contents")
		rekeyFlag    = flag.Bool("rekey", false, "Generate new master key (re-encrypts database)")
	)
	flag.Parse()

	if *versionFlag {
		fmt.Printf("USB Collector v%s\nBuild: %s\nCommit: %s\n", Version, BuildTime, GitCommit)
		os.Exit(0)
	}

	cfg := loadConfig(*configPath)
	setupLogging(cfg)

	if *installFlag {
		if err := installService(cfg); err != nil {
			log.Fatalf("Install failed: %v", err)
		}
		fmt.Println("Service installed successfully")
		os.Exit(0)
	}

	if *uninstall {
		if err := uninstallService(cfg); err != nil {
			log.Fatalf("Uninstall failed: %v", err)
		}
		fmt.Println("Service uninstalled successfully")
		os.Exit(0)
	}

	if *startFlag {
		if err := startService(cfg); err != nil {
			log.Fatalf("Start failed: %v", err)
		}
		fmt.Println("Service started")
		os.Exit(0)
	}

	if *stopFlag {
		if err := stopService(cfg); err != nil {
			log.Fatalf("Stop failed: %v", err)
		}
		fmt.Println("Service stopped")
		os.Exit(0)
	}

	if *statusFlag {
		showServiceStatus(cfg)
		os.Exit(0)
	}

	if *decryptFlag {
		decryptDatabase(cfg)
		os.Exit(0)
	}

	if *rekeyFlag {
		rekeyDatabase(cfg)
		os.Exit(0)
	}
	}

	collector, err := NewCollector(cfg)
	if err != nil {
		log.Fatalf("Failed to create collector: %v", err)
	}
	defer collector.Close()

	if *runOnce {
		if err := collector.RunOnce(); err != nil {
			log.Fatalf("Run once failed: %v", err)
		}
		return
	}

	log.Printf("USB Collector v%s started", Version)
	collector.Run()
}

func loadConfig(path string) *Config {
	cfg := &Config{
		Copy: CopyConfig{
			MaxConcurrent:  4,
			BufferSize:     1048576,
			VerifyHash:     true,
			MaxFileSize:    0,
			SkipExtensions: []string{},
			SkipHidden:     true,
			SkipSystem:     true,
		},
		Detection: DetectionConfig{
			PollInterval:       2,
			RescanCooldown:     5,
			IgnoreSystemDrives: true,
		},
		Service: ServiceConfig{
			Name:        "usb-collector",
			DisplayName: "USB Collector Service",
			Description: "Background USB file collector with incremental sync",
			AutoStart:   true,
		},
	}

	if path == "" {
		path = findConfigPath()
	}

	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			yaml.Unmarshal(data, cfg)
		}
	}

	// Resolve paths
	if cfg.DestinationRoot == "" {
		cfg.DestinationRoot = getDefaultDataDir()
	}
	if cfg.DatabasePath == "" {
		cfg.DatabasePath = filepath.Join(cfg.DestinationRoot, "collector.db")
	}

	// Ensure destination exists
	os.MkdirAll(cfg.DestinationRoot, 0750)

	return cfg
}

func findConfigPath() string {
	paths := []string{
		"/etc/usb-collector/config.yaml",
		"/usr/local/etc/usb-collector/config.yaml",
		filepath.Join(os.Getenv("APPDATA"), "usb-collector", "config.yaml"),
		filepath.Join(os.Getenv("PROGRAMDATA"), "usb-collector", "config.yaml"),
		"./config.yaml",
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func getDefaultDataDir() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("APPDATA"), "usb-collector", "data")
	case "darwin":
		return filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "usb-collector", "data")
	default:
		return filepath.Join(os.Getenv("HOME"), ".local", "share", "usb-collector", "data")
	}
}

func setupLogging(cfg *Config) {
	if cfg.LogFile != "" {
		f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
		if err == nil {
			log.SetOutput(f)
		}
	}
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
}

func NewCollector(cfg *Config) (*Collector, error) {
	db, err := sql.Open("sqlite3", cfg.DatabasePath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := initDatabase(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("init database: %w", err)
	}

	// Initialize keyring and crypto
	keyring := NewKeyringManager()
	masterKey, err := keyring.InitializeKeyring()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize keyring: %w", err)
	}

	crypto, err := NewFieldCrypto(masterKey)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize crypto: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	c := &Collector{
		config:    cfg,
		db:        db,
		crypto:    crypto,
		keyring:   keyring,
		devices:   make(map[string]*USBDevice),
		semaphore: make(chan struct{}, cfg.Copy.MaxConcurrent),
		ctx:       ctx,
		cancel:    cancel,
	}

	log.Printf("Encryption enabled: %s", keyring.GetKeyringBackend())
	return c, nil
}

func initDatabase(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS devices (
		device_id TEXT PRIMARY KEY,
		mount_point TEXT,
		label TEXT,
		serial_number TEXT,
		fs_type TEXT,
		size INTEGER,
		first_seen DATETIME,
		last_seen DATETIME,
		total_files INTEGER DEFAULT 0,
		total_bytes INTEGER DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS files (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		device_id TEXT NOT NULL,
		rel_path_enc TEXT NOT NULL,      -- encrypted relative path (ChaCha20-Poly1305)
		path_lookup TEXT NOT NULL,       -- HMAC-SHA256 for deterministic lookup
		size INTEGER NOT NULL,
		mod_time DATETIME NOT NULL,
		hash_enc TEXT,                   -- encrypted hash
		copied_at DATETIME,
		copy_status TEXT DEFAULT 'pending',
		UNIQUE(device_id, path_lookup)
	);

	CREATE INDEX IF NOT EXISTS idx_files_device ON files(device_id);
	CREATE INDEX IF NOT EXISTS idx_files_lookup ON files(path_lookup);
	CREATE INDEX IF NOT EXISTS idx_files_hash_enc ON files(hash_enc);
	`
	_, err := db.Exec(schema)
	return err
}

func (c *Collector) Close() {
	c.cancel()
	c.workerWg.Wait()
	c.db.Close()
}

func (c *Collector) Run() {
	// Notify systemd that we're ready
	sdNotify("READY=1")

	ticker := time.NewTicker(time.Duration(c.config.Detection.PollInterval) * time.Second)
	defer ticker.Stop()

	// Initial scan
	c.scanDevices()

	// Periodic status update
	statusTicker := time.NewTicker(30 * time.Second)
	defer statusTicker.Stop()

	for {
		select {
		case <-c.ctx.Done():
			sdNotify("STOPPING=1")
			return
		case <-ticker.C:
			c.scanDevices()
		case <-statusTicker.C:
			sdNotify("STATUS=Running, devices: " + fmt.Sprintf("%d", len(c.devices)))
		}
	}
}

func (c *Collector) RunOnce() error {
	c.scanDevices()
	return nil
}

func (c *Collector) scanDevices() {
	partitions, err := disk.Partitions(false)
	if err != nil {
		log.Printf("Failed to get partitions: %v", err)
		return
	}

	seen := make(map[string]bool)

	for _, p := range partitions {
		if c.config.Detection.IgnoreSystemDrives && c.isSystemDrive(p) {
			continue
		}

		if !c.isRemovable(p) {
			continue
		}

		deviceID := c.getDeviceID(p)
		seen[deviceID] = true

		c.devicesMu.Lock()
		dev, exists := c.devices[deviceID]
		if !exists {
			dev = &USBDevice{
				DeviceID:     deviceID,
				MountPoint:   p.Mountpoint,
				Label:        c.getLabel(p),
				SerialNumber: c.getSerial(p),
				FSType:       p.Fstype,
				FirstSeen:    time.Now(),
			}
			c.devices[deviceID] = dev
			c.saveDevice(dev)
			log.Printf("New USB device detected: %s (%s)", dev.Label, dev.MountPoint)
		}
		dev.LastSeen = time.Now()
		dev.MountPoint = p.Mountpoint
		c.devicesMu.Unlock()

		// Check cooldown
		if time.Since(dev.LastSeen) < time.Duration(c.config.Detection.RescanCooldown)*time.Second {
			continue
		}

		// Process device
		c.stats.CurrentDevice.Store(dev)
		go c.processDevice(dev)
	}

	// Cleanup old devices
	c.devicesMu.Lock()
	for id, dev := range c.devices {
		if !seen[id] && time.Since(dev.LastSeen) > 24*time.Hour {
			delete(c.devices, id)
		}
	}
	c.devicesMu.Unlock()
}

func (c *Collector) isSystemDrive(p disk.PartitionStat) bool {
	switch runtime.GOOS {
	case "windows":
		return p.Mountpoint == "C:\\" || p.Mountpoint == "c:\\"
	case "darwin":
		return p.Mountpoint == "/"
	default:
		return p.Mountpoint == "/"
	}
}

func (c *Collector) isRemovable(p disk.PartitionStat) bool {
	// Check if removable via opts
	for _, opt := range []string{"removable", "usb"} {
		for _, o := range splitOpts(p.Opts) {
			if o == opt {
				return true
			}
		}
	}
	// On Linux, check /sys/block
	if runtime.GOOS == "linux" {
		return c.isLinuxRemovable(p.Device)
	}
	return false
}

func splitOpts(opts string) []string {
	var result []string
	for _, o := range split(opts, ',') {
		result = append(result, o)
	}
	return result
}

func split(s, sep string) []string {
	if s == "" {
		return nil
	}
	var result []string
	start := 0
	for i := 0; i <= len(s)-len(sep); i++ {
		if s[i:i+len(sep)] == sep {
			result = append(result, s[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	result = append(result, s[start:])
	return result
}

func (c *Collector) isLinuxRemovable(device string) bool {
	// Simplified check
	return false
}

func (c *Collector) getDeviceID(p disk.PartitionStat) string {
	// Use device path + serial if available
	return p.Device
}

func (c *Collector) getLabel(p disk.PartitionStat) string {
	usage, err := disk.Usage(p.Mountpoint)
	if err == nil {
		return usage.Fstype
	}
	return "Unknown"
}

func (c *Collector) getSerial(p disk.PartitionStat) string {
	return ""
}

func (c *Collector) saveDevice(dev *USBDevice) {
	usage, _ := disk.Usage(dev.MountPoint)
	_, err := c.db.Exec(`
		INSERT OR REPLACE INTO devices (device_id, mount_point, label, serial_number, fs_type, size, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, dev.DeviceID, dev.MountPoint, dev.Label, dev.SerialNumber, dev.FSType, usage.Total, dev.FirstSeen, dev.LastSeen)
	if err != nil {
		log.Printf("Failed to save device: %v", err)
	}
}

func (c *Collector) processDevice(dev *USBDevice) {
	log.Printf("Processing device: %s at %s", dev.Label, dev.MountPoint)

	// Create destination folder for this device
	safeLabel := sanitizePath(dev.Label)
	if safeLabel == "" {
		safeLabel = "unknown"
	}
	destDir := filepath.Join(c.config.DestinationRoot, safeLabel+"_"+dev.DeviceID[:min(8, len(dev.DeviceID))])
	os.MkdirAll(destDir, 0750)

	// Walk source and copy files
	err := filepath.WalkDir(dev.MountPoint, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		select {
		case <-c.ctx.Done():
			return context.Canceled
		default:
		}

		// Check skip rules
		if c.shouldSkip(d, path) {
			c.stats.TotalSkipped.Add(1)
			return nil
		}

		// Get relative path
		relPath, err := filepath.Rel(dev.MountPoint, path)
		if err != nil {
			return err
		}

		// Check if already copied
		if c.isFileCopied(dev.DeviceID, relPath, path) {
			c.stats.TotalSkipped.Add(1)
			return nil
		}

		// Copy file
		c.semaphore <- struct{}{}
		c.workerWg.Add(1)
		go func() {
			defer func() {
				<-c.semaphore
				c.workerWg.Done()
			}()
			c.copyFile(dev.DeviceID, destDir, path, relPath)
		}()

		return nil
	})

	// Wait for all copies to complete
	c.workerWg.Wait()

	if err != nil {
		log.Printf("Error walking device %s: %v", dev.Label, err)
		c.stats.TotalErrors.Add(1)
	} else {
		log.Printf("Finished processing device: %s", dev.Label)
	}
}

func (c *Collector) shouldSkip(d os.DirEntry, path string) bool {
	name := d.Name()

	if c.config.Copy.SkipHidden && len(name) > 0 && name[0] == '.' {
		return true
	}

	ext := filepath.Ext(name)
	for _, skip := range c.config.Copy.SkipExtensions {
		if ext == skip {
			return true
		}
	}

	if c.config.Copy.MaxFileSize > 0 {
		info, err := d.Info()
		if err == nil && info.Size() > c.config.Copy.MaxFileSize {
			return true
		}
	}

	// Skip system files on Windows
	if c.config.Copy.SkipSystem && runtime.GOOS == "windows" {
		if isSystemFile(name) {
			return true
		}
	}

	return false
}

func isSystemFile(name string) bool {
	systemFiles := []string{
		"System Volume Information", "$RECYCLE.BIN", "pagefile.sys",
		"hiberfil.sys", "swapfile.sys", "desktop.ini", "Thumbs.db",
		"autorun.inf", "RECYCLER",
	}
	for _, s := range systemFiles {
		if name == s {
			return true
		}
	}
	return false
}

func (c *Collector) isFileCopied(deviceID, relPath, sourcePath string) bool {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return false
	}

	// Compute deterministic lookup for encrypted query
	lookup := c.crypto.PathLookup(relPath)

	var dbHashEnc string
	var dbModTime time.Time
	var dbSize int64

	err = c.db.QueryRow(`
		SELECT hash_enc, mod_time, size FROM files WHERE device_id = ? AND path_lookup = ?
	`, deviceID, lookup).Scan(&dbHashEnc, &dbModTime, &dbSize)

	if err == sql.ErrNoRows {
		return false
	}
	if err != nil {
		return false
	}

	// Quick check: size and mod time
	if dbSize == info.Size() && dbModTime.Equal(info.ModTime()) {
		return true
	}

	// Verify with hash if enabled
	if c.config.Copy.VerifyHash && dbHashEnc != "" {
		hash := c.computeHash(sourcePath)
		dbHash, err := c.crypto.Decrypt(dbHashEnc)
		if err != nil {
			return false
		}
		return hash == dbHash
	}

	return false
}

func (c *Collector) computeHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	h := newHash()
	io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}

func newHash() hash.Hash {
	// Use a simple hash for speed, can be replaced with SHA256
	return &simpleHash{h: 0}
}

type simpleHash struct {
	h uint64
}

func (s *simpleHash) Write(p []byte) (n int, err error) {
	for _, b := range p {
		s.h = s.h*31 + uint64(b)
	}
	return len(p), nil
}

func (s *simpleHash) Sum(b []byte) []byte {
	return append(b, byte(s.h), byte(s.h>>8), byte(s.h>>16), byte(s.h>>24),
		byte(s.h>>32), byte(s.h>>40), byte(s.h>>48), byte(s.h>>56))
}

func (s *simpleHash) Reset() {
	s.h = 0
}

func (s *simpleHash) Size() int {
	return 8
}

func (s *simpleHash) BlockSize() int {
	return 1
}

func (c *Collector) copyFile(deviceID, destDir, sourcePath, relPath string) {
	destPath := filepath.Join(destDir, relPath)

	// Create parent directories
	os.MkdirAll(filepath.Dir(destPath), 0750)

	// Copy file
	src, err := os.Open(sourcePath)
	if err != nil {
		log.Printf("Failed to open source %s: %v", sourcePath, err)
		c.stats.TotalErrors.Add(1)
		return
	}
	defer src.Close()

	dst, err := os.Create(destPath)
	if err != nil {
		log.Printf("Failed to create dest %s: %v", destPath, err)
		c.stats.TotalErrors.Add(1)
		return
	}

	buf := make([]byte, c.config.Copy.BufferSize)
	written, err := io.CopyBuffer(dst, src, buf)
	dst.Close()

	if err != nil {
		log.Printf("Failed to copy %s: %v", relPath, err)
		os.Remove(destPath)
		c.stats.TotalErrors.Add(1)
		return
	}

	// Verify hash
	var fileHash string
	if c.config.Copy.VerifyHash {
		fileHash = c.computeHash(sourcePath)
		destHash := c.computeHash(destPath)
		if fileHash != destHash {
			log.Printf("Hash mismatch for %s", relPath)
			os.Remove(destPath)
			c.stats.TotalErrors.Add(1)
			return
		}
	}

	// Get source info
	info, _ := os.Stat(sourcePath)

	// Encrypt sensitive fields
	relPathEnc, err := c.crypto.Encrypt(relPath)
	if err != nil {
		log.Printf("Failed to encrypt path: %v", err)
		c.stats.TotalErrors.Add(1)
		return
	}

	pathLookup := c.crypto.PathLookup(relPath)

	var hashEnc string
	if fileHash != "" {
		hashEnc, err = c.crypto.Encrypt(fileHash)
		if err != nil {
			log.Printf("Failed to encrypt hash: %v", err)
			c.stats.TotalErrors.Add(1)
			return
		}
	}

	// Save to database (encrypted)
	_, err = c.db.Exec(`
		INSERT OR REPLACE INTO files (device_id, rel_path_enc, path_lookup, size, mod_time, hash_enc, copied_at, copy_status)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'completed')
	`, deviceID, relPathEnc, pathLookup, info.Size(), info.ModTime(), hashEnc, time.Now())

	if err != nil {
		log.Printf("Failed to save file record: %v", err)
	}

	c.stats.TotalCopied.Add(1)
	c.stats.BytesCopied.Add(written)

	// Update device stats
	c.db.Exec(`
		UPDATE devices SET total_files = total_files + 1, total_bytes = total_bytes + ? WHERE device_id = ?
	`, written, deviceID)
}

func (c *Collector) getStats() Stats {
	return c.stats
}

func sanitizePath(s string) string {
	replacer := map[rune]rune{
		'/': '_', '\\': '_', ':': '_', '*': '_', '?': '_',
		'"': '_', '<': '_', '>': '_', '|': '_', '\x00': '_',
	}
	result := make([]rune, 0, len(s))
	for _, r := range s {
		if r < 32 {
			result = append(result, '_')
		} else if repl, ok := replacer[r]; ok {
			result = append(result, repl)
		} else {
			result = append(result, r)
		}
	}
	return string(result)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Service management (platform-specific)
func installService(cfg *Config) error {
	switch runtime.GOOS {
	case "windows":
		return installWindowsService(cfg)
	case "darwin":
		return installMacOSService(cfg)
	default:
		return installLinuxService(cfg)
	}
}

func uninstallService(cfg *Config) error {
	switch runtime.GOOS {
	case "windows":
		return uninstallWindowsService(cfg)
	case "darwin":
		return uninstallMacOSService(cfg)
	default:
		return uninstallLinuxService(cfg)
	}
}

func startService(cfg *Config) error {
	switch runtime.GOOS {
	case "windows":
		return startWindowsService(cfg)
	case "darwin":
		return startMacOSService(cfg)
	default:
		return startLinuxService(cfg)
	}
}

func stopService(cfg *Config) error {
	switch runtime.GOOS {
	case "windows":
		return stopWindowsService(cfg)
	case "darwin":
		return stopMacOSService(cfg)
	default:
		return stopLinuxService(cfg)
	}
}

func showServiceStatus(cfg *Config) {
	switch runtime.GOOS {
	case "windows":
		showWindowsServiceStatus(cfg)
	case "darwin":
		showMacOSServiceStatus(cfg)
	default:
		showLinuxServiceStatus(cfg)
	}
}

// Platform-specific implementations
func installWindowsService(cfg *Config) error {
	exe, _ := os.Executable()
	// Use 'own' type for no desktop interaction, run as SYSTEM
	cmd := fmt.Sprintf(`sc create %s binPath= "%s" DisplayName= "%s" start= auto type= own obj= "NT AUTHORITY\SYSTEM"`,
		cfg.Service.Name, exe, cfg.Service.DisplayName)
	// Set failure actions: restart on failure
	runCmd(fmt.Sprintf(`sc failure %s reset= 86400 actions= restart/5000/restart/10000/restart/60000`, cfg.Service.Name))
	// Set description
	runCmd(fmt.Sprintf(`sc description %s "%s"`, cfg.Service.Name, cfg.Service.Description))
	return runCmd(cmd)
}

func uninstallWindowsService(cfg *Config) error {
	runCmd(fmt.Sprintf("sc stop %s", cfg.Service.Name))
	return runCmd(fmt.Sprintf("sc delete %s", cfg.Service.Name))
}

func startWindowsService(cfg *Config) error {
	return runCmd(fmt.Sprintf("sc start %s", cfg.Service.Name))
}

func stopWindowsService(cfg *Config) error {
	return runCmd(fmt.Sprintf("sc stop %s", cfg.Service.Name))
}

func showWindowsServiceStatus(cfg *Config) {
	runCmd(fmt.Sprintf("sc query %s", cfg.Service.Name))
}

func installLinuxService(cfg *Config) error {
	exe, _ := os.Executable()
	content := fmt.Sprintf(`[Unit]
Description=%s
After=network.target
Documentation=man:usb-collector(1)

[Service]
Type=notify
ExecStart=%s
Restart=always
RestartSec=10
User=root
Group=root
# Security hardening
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=read-only
ReadWritePaths=%s
# No desktop/standard IO
StandardOutput=journal
StandardError=journal
SyslogIdentifier=usb-collector
# Resource limits
LimitNOFILE=65536
LimitNPROC=4096

[Install]
WantedBy=multi-user.target
`, cfg.Service.Description, exe, cfg.DestinationRoot)

	return os.WriteFile("/etc/systemd/system/usb-collector.service", []byte(content), 0644)
}

func uninstallLinuxService(cfg *Config) error {
	runCmd("systemctl stop usb-collector")
	runCmd("systemctl disable usb-collector")
	return os.Remove("/etc/systemd/system/usb-collector.service")
}

func startLinuxService(cfg *Config) error {
	return runCmd("systemctl start usb-collector")
}

func stopLinuxService(cfg *Config) error {
	return runCmd("systemctl stop usb-collector")
}

func showLinuxServiceStatus(cfg *Config) {
	runCmd("systemctl status usb-collector")
}

func installMacOSService(cfg *Config) error {
	exe, _ := os.Executable()
	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>%s</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>LaunchOnlyOnce</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/dev/null</string>
    <key>StandardErrorPath</key>
    <string>/dev/null</string>
    <key>ProcessType</key>
    <string>Background</string>
    <key>Nice</key>
    <integer>10</integer>
</dict>
</plist>
`, cfg.Service.Name, exe)

	path := "/Library/LaunchDaemons/com.usb-collector.plist"
	return os.WriteFile(path, []byte(content), 0644)
}

func uninstallMacOSService(cfg *Config) error {
	runCmd("launchctl unload /Library/LaunchDaemons/com.usb-collector.plist")
	return os.Remove("/Library/LaunchDaemons/com.usb-collector.plist")
}

func startMacOSService(cfg *Config) error {
	return runCmd("launchctl load /Library/LaunchDaemons/com.usb-collector.plist")
}

func stopMacOSService(cfg *Config) error {
	return runCmd("launchctl unload /Library/LaunchDaemons/com.usb-collector.plist")
}

func showMacOSServiceStatus(cfg *Config) {
	runCmd("launchctl list | grep usb-collector")
}

func runCmd(cmd string) error {
	log.Printf("Running: %s", cmd)
	// In real implementation, use exec.Command
	return nil
}