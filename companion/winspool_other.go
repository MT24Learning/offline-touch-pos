//go:build !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Development stand-in: writes the raw bytes to a file instead of a printer.
func rawPrint(printer, doc string, data []byte) error {
	return os.WriteFile(filepath.Join(dataDir, "last-print-"+printer+".bin"), data, 0o644)
}

func listPrinters() ([]string, error) {
	return []string{"Imprimante tickets 80 mm", "Microsoft Print to PDF"}, nil
}

func defaultPrinter() string { return "Microsoft Print to PDF" }

func fatal(msg string) { fmt.Fprintln(os.Stderr, msg); os.Exit(1) }

func removableDrives() []map[string]string {
	return []map[string]string{{"root": "/tmp/usbstick", "label": "CLE USB"}}
}

func openFolder(dir string) error { return nil }

func desktopDir() string { return "" }
