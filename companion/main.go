// Touch POS companion program.
// Serves the app page on 127.0.0.1, keeps the data files in the app folder,
// sends raw ESC/POS bytes to the receipt printer, and opens Chrome as an app window.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	productName = "Touch POS"
	reportsName = "Rapports Touch POS" // folder on the desktop
	logName     = "touchpos.log"
	version     = "1.1.0"
	addr        = "127.0.0.1:8024"
	baseURL     = "http://" + addr + "/"
)

var (
	appDir   string
	dataDir  string
	logMu    sync.Mutex
	nameOK   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	chrome   *exec.Cmd
	quitCh   = make(chan struct{})
	quitOne  sync.Once
	winMu    sync.Mutex
	lastBeat atomic.Int64
	fileOK   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)
)

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(filepath.Join(dataDir, logName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close() // opened and closed per line, so the log is always complete on disk
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// atomicWrite writes to a temporary file, flushes it to disk, then renames it over the target.
func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleData(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/data/"), ".json")
	if !nameOK.MatchString(name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad name"})
		return
	}
	path := filepath.Join(dataDir, name+".json")
	switch r.Method {
	case http.MethodGet:
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "not found"})
			return
		}
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	case http.MethodPut:
		b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil || !json.Valid(b) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid JSON"})
			return
		}
		if err := atomicWrite(path, b); err != nil {
			logf("write %s failed: %v", name, err)
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "bytes": len(b)})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// Printing runs in its own goroutine with a deadline: a stuck printer can never freeze the page.
func handlePrint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	printer := r.URL.Query().Get("printer")
	if printer == "" {
		printer = defaultPrinter() // no printer chosen yet: use the Windows default
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || len(b) == 0 || printer == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "missing printer or data"})
		return
	}
	done := make(chan error, 1)
	go func() { done <- rawPrint(printer, productName, b) }()
	select {
	case err := <-done:
		if err != nil {
			logf("print to %q failed: %v", printer, err)
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "bytes": len(b)})
	case <-time.After(10 * time.Second):
		logf("print to %q timed out", printer)
		writeJSON(w, 200, map[string]any{"ok": false, "error": "timeout"})
	}
}

func handlePrinters(w http.ResponseWriter, r *http.Request) {
	list, err := listPrinters()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "printers": list, "default": defaultPrinter()})
}

func quit() {
	quitOne.Do(func() {
		logf("quit")
		winMu.Lock()
		c := chrome
		chrome = nil
		winMu.Unlock()
		if c != nil && c.Process != nil {
			_ = c.Process.Kill()
		}
		close(quitCh)
	})
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		fatal("Impossible de trouver le dossier de l'application.")
	}
	appDir = filepath.Dir(exe)
	dataDir = filepath.Join(appDir, "Data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		fatal("Impossible de créer le dossier Data : " + err.Error())
	}

	seed()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Already running: just bring up a window on the running instance.
		_ = openWindow(false)
		return
	}
	logf("start %s in %s", version, appDir)

	mux := http.NewServeMux()
	static := http.FileServer(http.Dir(filepath.Join(appDir, "app")))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache") // an updated app is picked up at once
		static.ServeHTTP(w, r)
	}))
	mux.Handle("/data/images/", http.StripPrefix("/data/images/", http.FileServer(http.Dir(filepath.Join(dataDir, "images")))))
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastBeat.Store(time.Now().Unix())
		writeJSON(w, 200, map[string]any{"ok": true, "version": version, "appDir": appDir, "dataDir": dataDir, "reportsDir": reportsDir()})
	})
	mux.HandleFunc("/api/file/", handleFile)
	mux.HandleFunc("/api/drives", handleDrives)
	mux.HandleFunc("/api/backup", handleBackup)
	mux.HandleFunc("/api/open", handleOpen)
	mux.HandleFunc("/api/data/", handleData)
	mux.HandleFunc("/api/print", handlePrint)
	mux.HandleFunc("/api/printers", handlePrinters)
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		go func() { time.Sleep(300 * time.Millisecond); quit() }()
	})
	srv := &http.Server{Handler: localOnly(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()

	if os.Getenv("TOUCHPOS_NO_WINDOW") != "" { // development: serve only
		<-quitCh
		_ = srv.Close()
		return
	}
	if err := openWindow(true); err != nil {
		logf("window: %v", err)
		fatal("Google Chrome est introuvable sur ce PC.\nInstallez Chrome puis relancez " + productName + ".")
	}
	go watchdog()
	<-quitCh
	_ = srv.Close()
}

// openWindow starts Chrome as a borderless app window with its own profile in the app folder.
func openWindow(track bool) error {
	path := findChrome()
	if path == "" {
		return errors.New("chrome not found")
	}
	args := []string{
		"--app=" + baseURL,
		"--user-data-dir=" + filepath.Join(appDir, "ChromeProfile"),
		"--no-first-run", "--no-default-browser-check", "--disable-features=Translate",
		"--overscroll-history-navigation=0", "--disable-pinch",
		"--hide-crash-restore-bubble", "--disable-session-crashed-bubble", "--noerrdialogs",
	}
	if _, err := os.Stat(filepath.Join(appDir, "fullscreen.on")); err == nil {
		args = append(args, "--kiosk")
	} else {
		args = append(args, "--start-maximized")
	}
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	if track {
		winMu.Lock()
		chrome = cmd
		winMu.Unlock()
		started := time.Now()
		go func() {
			_ = cmd.Wait()
			winMu.Lock()
			current := chrome == cmd
			if current {
				chrome = nil
			}
			winMu.Unlock()
			if !current { // replaced by the watchdog
				return
			}
			if time.Since(started) < 5*time.Second {
				// Chrome passed the window to an instance that was already open: keep serving.
				logf("window handed to an open Chrome")
				return
			}
			logf("window closed")
			quit()
		}()
	}
	return nil
}

func findChrome() string {
	cands := []string{}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		if base := os.Getenv(env); base != "" {
			cands = append(cands, filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
		}
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if base := os.Getenv(env); base != "" {
			cands = append(cands, filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"))
		}
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("google-chrome"); err == nil {
		return p
	}
	return ""
}

// seed copies the initial menu, settings and pictures on the very first start only.
func seed() {
	if _, err := os.Stat(filepath.Join(dataDir, "menu.json")); err == nil {
		return
	}
	src := filepath.Join(appDir, "Seed")
	if _, err := os.Stat(src); err != nil {
		return
	}
	if err := copyTree(src, dataDir, nil); err != nil {
		logf("seed failed: %v", err)
		return
	}
	logf("seeded data from %s", src)
}

func copyTree(src, dst string, skip map[string]bool) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if skip != nil && skip[strings.Split(filepath.ToSlash(rel), "/")[0]] {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return atomicWrite(target, b)
	})
}

// handleFile stores binary files (pictures, PDF reports) in two known sub-folders of Data.
func handleFile(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/file/"), "/")
	if r.Method != http.MethodPut || len(parts) != 2 || (parts[0] != "images" && parts[0] != "Reports") || !fileOK.MatchString(parts[1]) || strings.HasPrefix(parts[1], ".") {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad request"})
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil || len(b) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "empty"})
		return
	}
	dir := filepath.Join(dataDir, parts[0])
	if parts[0] == "Reports" {
		dir = reportsDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	if err := atomicWrite(filepath.Join(dir, parts[1]), b); err != nil {
		logf("file %s failed: %v", parts[1], err)
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": filepath.Join(dir, parts[1])})
}

func handleDrives(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "drives": removableDrives()})
}

// handleBackup copies Data (without old backups) to Data/Backups or to a USB drive, with a deadline.
func handleBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	stamp := time.Now().Format("2006-01-02-1504")
	var dest string
	if drive := r.URL.Query().Get("drive"); drive != "" {
		ok := false
		for _, d := range removableDrives() {
			if d["root"] == drive {
				ok = true
			}
		}
		if !ok {
			writeJSON(w, 200, map[string]any{"ok": false, "error": "clé USB introuvable"})
			return
		}
		dest = filepath.Join(drive, "Touch-POS-Backup", stamp)
	} else {
		dest = filepath.Join(dataDir, "Backups", stamp)
	}
	done := make(chan error, 1)
	go func() {
		err := copyTree(dataDir, dest, map[string]bool{"Backups": true, logName: true})
		if rd := reportsDir(); err == nil && rd != filepath.Join(dataDir, "Reports") {
			if _, statErr := os.Stat(rd); statErr == nil {
				err = copyTree(rd, filepath.Join(dest, "Reports"), nil)
			}
		}
		if err == nil && r.URL.Query().Get("drive") == "" {
			pruneBackups(filepath.Join(dataDir, "Backups"), 60)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			logf("backup to %s failed: %v", dest, err)
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		logf("backup to %s", dest)
		writeJSON(w, 200, map[string]any{"ok": true, "path": dest})
	case <-time.After(90 * time.Second):
		logf("backup to %s timed out", dest)
		writeJSON(w, 200, map[string]any{"ok": false, "error": "timeout"})
	}
}

// pruneBackups keeps the newest automatic backups, inside the app's own Backups folder only.
func pruneBackups(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := []string{}
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for i := 0; i < len(names)-keep; i++ {
		_ = os.RemoveAll(filepath.Join(dir, names[i]))
	}
}

func handleOpen(w http.ResponseWriter, r *http.Request) {
	dir := dataDir
	if r.URL.Query().Get("what") == "reports" {
		dir = reportsDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	if err := openFolder(dir); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// watchdog reopens the window if the page stops answering for 3 minutes.
// A long gap between its own ticks means Windows was asleep: that is not a freeze.
func watchdog() {
	const tick = 10 * time.Second
	last := time.Now()
	restarts := []time.Time{}
	for {
		select {
		case <-quitCh:
			return
		case <-time.After(tick):
		}
		now := time.Now()
		if now.Sub(last) > 6*tick {
			lastBeat.Store(now.Unix())
		}
		last = now
		beat := lastBeat.Load()
		if beat == 0 || now.Unix()-beat < 180 {
			continue
		}
		recent := restarts[:0]
		for _, t := range restarts {
			if now.Sub(t) < time.Hour {
				recent = append(recent, t)
			}
		}
		restarts = recent
		if len(restarts) >= 5 {
			continue
		}
		logf("page silent for %ds: reopening the window", now.Unix()-beat)
		winMu.Lock()
		old := chrome
		chrome = nil
		winMu.Unlock()
		if old != nil && old.Process != nil {
			_ = old.Process.Kill()
			time.Sleep(2 * time.Second)
		}
		lastBeat.Store(now.Unix())
		restarts = append(restarts, now)
		if err := openWindow(true); err != nil {
			logf("reopen failed: %v", err)
		}
	}
}

// reportsDir is a reports folder on the desktop, easy to find for anyone.
func reportsDir() string {
	if d := os.Getenv("TOUCHPOS_DESKTOP"); d != "" {
		return filepath.Join(d, reportsName)
	}
	if d := desktopDir(); d != "" {
		return filepath.Join(d, reportsName)
	}
	return filepath.Join(dataDir, "Reports")
}
