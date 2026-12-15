//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	winspool          = syscall.NewLazyDLL("winspool.drv")
	pOpenPrinter      = winspool.NewProc("OpenPrinterW")
	pClosePrinter     = winspool.NewProc("ClosePrinter")
	pStartDocPrinter  = winspool.NewProc("StartDocPrinterW")
	pEndDocPrinter    = winspool.NewProc("EndDocPrinter")
	pStartPagePrinter = winspool.NewProc("StartPagePrinter")
	pEndPagePrinter   = winspool.NewProc("EndPagePrinter")
	pWritePrinter     = winspool.NewProc("WritePrinter")
	pEnumPrinters     = winspool.NewProc("EnumPrintersW")
	pGetDefault       = winspool.NewProc("GetDefaultPrinterW")
	user32            = syscall.NewLazyDLL("user32.dll")
	pMessageBox       = user32.NewProc("MessageBoxW")
)

type docInfo1 struct {
	docName    *uint16
	outputFile *uint16
	datatype   *uint16
}

type printerInfo4 struct {
	printerName *uint16
	serverName  *uint16
	attributes  uint32
}

// rawPrint sends bytes untouched (datatype RAW) to a Windows print queue.
func rawPrint(printer, doc string, data []byte) error {
	pn, err := syscall.UTF16PtrFromString(printer)
	if err != nil {
		return err
	}
	var h syscall.Handle
	if r, _, e := pOpenPrinter.Call(uintptr(unsafe.Pointer(pn)), uintptr(unsafe.Pointer(&h)), 0); r == 0 {
		return fmt.Errorf("imprimante %q introuvable (%v)", printer, e)
	}
	defer pClosePrinter.Call(uintptr(h))
	dn, _ := syscall.UTF16PtrFromString(doc)
	dt, _ := syscall.UTF16PtrFromString("RAW")
	di := docInfo1{docName: dn, datatype: dt}
	if r, _, e := pStartDocPrinter.Call(uintptr(h), 1, uintptr(unsafe.Pointer(&di))); r == 0 {
		return fmt.Errorf("StartDocPrinter: %v", e)
	}
	defer pEndDocPrinter.Call(uintptr(h))
	if r, _, e := pStartPagePrinter.Call(uintptr(h)); r == 0 {
		return fmt.Errorf("StartPagePrinter: %v", e)
	}
	defer pEndPagePrinter.Call(uintptr(h))
	var written uint32
	if r, _, e := pWritePrinter.Call(uintptr(h), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written))); r == 0 {
		return fmt.Errorf("WritePrinter: %v", e)
	}
	if int(written) != len(data) {
		return fmt.Errorf("écrit %d octets sur %d", written, len(data))
	}
	return nil
}

func listPrinters() ([]string, error) {
	const flags = 2 | 4 // PRINTER_ENUM_LOCAL | PRINTER_ENUM_CONNECTIONS
	var needed, returned uint32
	pEnumPrinters.Call(flags, 0, 4, 0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned)))
	if needed == 0 {
		return []string{}, nil
	}
	buf := make([]byte, needed)
	if r, _, e := pEnumPrinters.Call(flags, 0, 4, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&returned))); r == 0 {
		return nil, fmt.Errorf("EnumPrinters: %v", e)
	}
	out := make([]string, 0, returned)
	size := unsafe.Sizeof(printerInfo4{})
	for i := uintptr(0); i < uintptr(returned); i++ {
		pi := (*printerInfo4)(unsafe.Pointer(&buf[i*size]))
		out = append(out, utf16ptr(pi.printerName))
	}
	return out, nil
}

func defaultPrinter() string {
	var n uint32 = 512
	buf := make([]uint16, n)
	if r, _, _ := pGetDefault.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func utf16ptr(p *uint16) string {
	if p == nil {
		return ""
	}
	s := make([]uint16, 0, 64)
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 2) {
		c := *(*uint16)(ptr)
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}

func fatal(msg string) {
	t, _ := syscall.UTF16PtrFromString(productName)
	m, _ := syscall.UTF16PtrFromString(msg)
	pMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
	syscall.Exit(1)
}

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	pGetLogicalDrives = kernel32.NewProc("GetLogicalDrives")
	pGetDriveType     = kernel32.NewProc("GetDriveTypeW")
	pGetVolumeInfo    = kernel32.NewProc("GetVolumeInformationW")
)

// removableDrives lists USB sticks (DRIVE_REMOVABLE) with their labels.
func removableDrives() []map[string]string {
	out := []map[string]string{}
	mask, _, _ := pGetLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		rp, _ := syscall.UTF16PtrFromString(root)
		if t, _, _ := pGetDriveType.Call(uintptr(unsafe.Pointer(rp))); t != 2 {
			continue
		}
		label := make([]uint16, 64)
		r, _, _ := pGetVolumeInfo.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&label[0])), 64, 0, 0, 0, 0, 0)
		if r == 0 {
			continue // no medium inserted
		}
		out = append(out, map[string]string{"root": root, "label": syscall.UTF16ToString(label)})
	}
	return out
}

func openFolder(dir string) error {
	return exec.Command("explorer.exe", dir).Start()
}

var (
	shell32               = syscall.NewLazyDLL("shell32.dll")
	ole32                 = syscall.NewLazyDLL("ole32.dll")
	pSHGetKnownFolderPath = shell32.NewProc("SHGetKnownFolderPath")
	pCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")
	folderIDDesktop       = syscall.GUID{Data1: 0xB4BFCC3A, Data2: 0xDB2C, Data3: 0x424C, Data4: [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
)

// desktopDir asks Windows for the real desktop folder (it may be redirected, e.g. to OneDrive).
func desktopDir() string {
	var p *uint16
	if r, _, _ := pSHGetKnownFolderPath.Call(uintptr(unsafe.Pointer(&folderIDDesktop)), 0, 0, uintptr(unsafe.Pointer(&p))); r != 0 || p == nil {
		return ""
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return utf16ptr(p)
}
