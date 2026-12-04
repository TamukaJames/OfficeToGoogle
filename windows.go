//go:build windows

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed icons/docs.ico
var iconDocs []byte

//go:embed icons/sheets.ico
var iconSheets []byte

//go:embed icons/slides.ico
var iconSlides []byte

//go:embed icons/app.ico
var iconApp []byte

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	shell32     = syscall.NewLazyDLL("shell32.dll")
	crypt32     = syscall.NewLazyDLL("crypt32.dll")
	kernel32    = syscall.NewLazyDLL("kernel32.dll")
	pMessageBox = user32.NewProc("MessageBoxW")
	pShellExec  = shell32.NewProc("ShellExecuteW")
	pChangeNtfy = shell32.NewProc("SHChangeNotify")
	pProtect    = crypt32.NewProc("CryptProtectData")
	pUnprotect  = crypt32.NewProc("CryptUnprotectData")
	pLocalFree  = kernel32.NewProc("LocalFree")
)

// ---------- UI ----------

func msgBox(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(appName)
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags|0x00010000 /*MB_SETFOREGROUND*/)
	return int(r)
}

func showError(err error) { msgBox(err.Error(), 0x10 /*MB_ICONERROR*/) }
func showInfo(s string)   { msgBox(s, 0x40 /*MB_ICONINFORMATION*/) }

func openBrowser(u string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(u)
	r, _, _ := pShellExec.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1 /*SW_SHOWNORMAL*/)
	if r <= 32 {
		return fmt.Errorf("couldn't open the browser (code %d)", r)
	}
	return nil
}

// ---------- token encryption (Windows DPAPI, tied to your Windows account) ----------

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func dpapi(proc *syscall.LazyProc, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("empty data")
	}
	inBlob := dataBlob{uint32(len(in)), &in[0]}
	var out dataBlob
	r, _, err := proc.Call(uintptr(unsafe.Pointer(&inBlob)), 0, 0, 0, 0, 0x1 /*UI_FORBIDDEN*/, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return append([]byte(nil), unsafe.Slice(out.pbData, out.cbData)...), nil
}

func protect(b []byte) ([]byte, error)   { return dpapi(pProtect, b) }
func unprotect(b []byte) ([]byte, error) { return dpapi(pUnprotect, b) }

// ---------- install / register ----------

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName)
}

func regAdd(key, name, value string) error {
	args := []string{"add", key, "/f"}
	if name == "" {
		args = append(args, "/ve")
	} else {
		args = append(args, "/v", name)
	}
	args = append(args, "/t", "REG_SZ", "/d", value)
	return hidden("reg", args...)
}

func regDelete(key, name string) {
	args := []string{"delete", key, "/f"}
	if name != "" {
		args = append(args, "/v", name)
	}
	_ = hidden("reg", args...)
}

func hidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 /*CREATE_NO_WINDOW*/}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v %s", name, strings.Join(args, " "), err, out)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func register(exe string) error {
	dir := filepath.Dir(exe)
	icons := map[string]string{
		kindDoc.ProgID:   filepath.Join(dir, "docs.ico"),
		kindSheet.ProgID: filepath.Join(dir, "sheets.ico"),
		kindSlide.ProgID: filepath.Join(dir, "slides.ico"),
	}
	_ = os.WriteFile(icons[kindDoc.ProgID], iconDocs, 0o644)
	_ = os.WriteFile(icons[kindSheet.ProgID], iconSheets, 0o644)
	_ = os.WriteFile(icons[kindSlide.ProgID], iconSlides, 0o644)
	appIcon := filepath.Join(dir, "app.ico")
	_ = os.WriteFile(appIcon, iconApp, 0o644)

	open := fmt.Sprintf(`"%s" "%%1"`, exe)
	const classes = `HKCU\Software\Classes\`
	const caps = `HKCU\Software\` + appName + `\Capabilities`

	steps := [][3]string{}
	add := func(k, n, v string) { steps = append(steps, [3]string{k, n, v}) }

	for _, k := range []kind{kindDoc, kindSheet, kindSlide} {
		add(classes+k.ProgID, "", k.Label)
		add(classes+k.ProgID, "FriendlyTypeName", k.Label)
		add(classes+k.ProgID+`\DefaultIcon`, "", icons[k.ProgID])
		add(classes+k.ProgID+`\shell\open\command`, "", open)
	}

	add(caps, "ApplicationName", appName)
	add(caps, "ApplicationDescription", appDescription)
	add(caps, "ApplicationIcon", appIcon)
	add(`HKCU\Software\RegisteredApplications`, appName, `Software\`+appName+`\Capabilities`)

	app := classes + `Applications\` + filepath.Base(exe)
	add(app, "FriendlyAppName", appName)
	add(app+`\DefaultIcon`, "", appIcon)
	add(app+`\shell\open\command`, "", open)

	exts := make([]string, 0, len(extensions))
	for e := range extensions {
		exts = append(exts, e)
	}
	sort.Strings(exts)
	for _, e := range exts {
		pid := extensions[e].K.ProgID
		add(caps+`\FileAssociations`, e, pid)
		add(classes+e+`\OpenWithProgids`, pid, "")
		add(app+`\SupportedTypes`, e, "")
	}

	un := `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\` + appName
	add(un, "DisplayName", appName)
	add(un, "DisplayIcon", appIcon)
	add(un, "DisplayVersion", appVersion)
	add(un, "Publisher", appPublisher)
	add(un, "Comments", appDescription)
	add(un, "InstallLocation", dir)
	add(un, "UninstallString", fmt.Sprintf(`"%s" --uninstall`, exe))

	for _, s := range steps {
		if err := regAdd(s[0], s[1], s[2]); err != nil {
			return err
		}
	}
	pChangeNtfy.Call(0x08000000 /*SHCNE_ASSOCCHANGED*/, 0, 0, 0)
	return nil
}

func runSetup() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dir := installDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, appName+".exe")
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(target)) {
		if err := copyFile(self, target); err != nil {
			return fmt.Errorf("couldn't install to %s: %w", dir, err)
		}
		if cfg := filepath.Join(filepath.Dir(self), "config.json"); fileExists(cfg) {
			if err := copyFile(cfg, filepath.Join(dir, "config.json")); err != nil {
				return err
			}
		}
	}
	if !fileExists(filepath.Join(dir, "config.json")) && builtinClientID == "" {
		return fmt.Errorf("config.json is missing.\n\nPut config.json next to %s and run it again.", filepath.Base(self))
	}
	if err := register(target); err != nil {
		return err
	}

	// Sign in now, so the first double-click goes straight to the document.
	if _, err := readToken(); err != nil {
		// loadConfig reads config.json next to the running exe, which may not
		// be the installed copy yet; read the installed one explicitly.
		cfg, err := loadConfigFrom(dir)
		if err != nil {
			return err
		}
		if _, err := newGoogleClient(cfg); err != nil {
			return err
		}
	}

	showInfo("Installed.\n\nLast step: Windows will open Default Apps. Set " + appName +
		" as the default for .docx, .xlsx and .pptx (and any other types you want).\n\n" +
		"From then on, double-clicking those files opens them in Google Docs, Sheets and Slides.")
	_ = openBrowser("ms-settings:defaultapps?registeredAppUser=" + appName)
	return nil
}

func runUninstall() error {
	const classes = `HKCU\Software\Classes\`
	for e, v := range extensions {
		regDelete(classes+e+`\OpenWithProgids`, v.K.ProgID)
	}
	for _, k := range []kind{kindDoc, kindSheet, kindSlide} {
		regDelete(classes+k.ProgID, "")
	}
	regDelete(classes+`Applications\`+appName+".exe", "")
	regDelete(`HKCU\Software\RegisteredApplications`, appName)
	regDelete(`HKCU\Software\`+appName, "")
	regDelete(`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\`+appName, "")
	pChangeNtfy.Call(0x08000000, 0, 0, 0)
	_ = signOut()
	os.RemoveAll(dataDir())

	showInfo(appName + " has been removed. Office files will open with your other apps again.")

	// Delete the program folder once this process has exited.
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
		CmdLine:       `cmd.exe /c ping -n 3 127.0.0.1 >nul & rmdir /s /q "` + installDir() + `"`,
	}
	_ = cmd.Start()
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
