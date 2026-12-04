// OfficeToGoogle: double-click an Office file and it opens in Google Docs,
// Sheets or Slides in your browser.
//
// Usage:
//
//	OfficeToGoogle.exe                 -> install / set up (copy, register, sign in)
//	OfficeToGoogle.exe <file>          -> open the file in Google Docs/Sheets/Slides
//	OfficeToGoogle.exe --uninstall     -> remove file associations and sign out
//	OfficeToGoogle.exe --signout       -> forget the Google account
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	appName        = "OfficeToGoogle"
	appVersion     = "1.0.0"
	appPublisher   = "M&J Media"
	appDescription = "Opens Word, Excel and PowerPoint files in Google Docs, Sheets and Slides."
)

// Kinds of Google editor a file is converted into.
type kind struct {
	ProgID     string // registry ProgID
	Label      string // friendly name
	GoogleMime string // target Google Workspace MIME type
}

var (
	kindDoc   = kind{appName + ".Document", "Document (opens in Google Docs)", "application/vnd.google-apps.document"}
	kindSheet = kind{appName + ".Spreadsheet", "Spreadsheet (opens in Google Sheets)", "application/vnd.google-apps.spreadsheet"}
	kindSlide = kind{appName + ".Presentation", "Presentation (opens in Google Slides)", "application/vnd.google-apps.presentation"}
)

// Supported extensions -> (kind, source MIME type).
var extensions = map[string]struct {
	K    kind
	Mime string
}{
	".docx": {kindDoc, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	".doc":  {kindDoc, "application/msword"},
	".docm": {kindDoc, "application/vnd.ms-word.document.macroEnabled.12"},
	".dotx": {kindDoc, "application/vnd.openxmlformats-officedocument.wordprocessingml.template"},
	".dot":  {kindDoc, "application/msword"},
	".rtf":  {kindDoc, "application/rtf"},

	".xlsx": {kindSheet, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	".xls":  {kindSheet, "application/vnd.ms-excel"},
	".xlsm": {kindSheet, "application/vnd.ms-excel.sheet.macroEnabled.12"},
	".xltx": {kindSheet, "application/vnd.openxmlformats-officedocument.spreadsheetml.template"},
	".xlt":  {kindSheet, "application/vnd.ms-excel"},

	".pptx": {kindSlide, "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
	".ppt":  {kindSlide, "application/vnd.ms-powerpoint"},
	".pptm": {kindSlide, "application/vnd.ms-powerpoint.presentation.macroEnabled.12"},
	".ppsx": {kindSlide, "application/vnd.openxmlformats-officedocument.presentationml.slideshow"},
	".pps":  {kindSlide, "application/vnd.ms-powerpoint"},
	".potx": {kindSlide, "application/vnd.openxmlformats-officedocument.presentationml.template"},
	".pot":  {kindSlide, "application/vnd.ms-powerpoint"},
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			showError(fmt.Errorf("unexpected error: %v", r))
		}
	}()

	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 0 || strings.EqualFold(args[0], "--install"):
		err = runSetup()
	case strings.EqualFold(args[0], "--uninstall"):
		err = runUninstall()
	case strings.EqualFold(args[0], "--signout"):
		err = signOut()
		if err == nil {
			showInfo("Signed out. You'll be asked to sign in next time you open a file.")
		}
	default:
		err = openFile(args[0])
	}
	if err != nil {
		showError(err)
		os.Exit(1)
	}
}

// openFile is the whole double-click flow: sign in if needed, push the file
// to Google with conversion, open the editor URL in the default browser.
func openFile(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(path))
	entry, ok := extensions[ext]
	if !ok {
		return fmt.Errorf("%s files are not supported", ext)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("can't read %s: %w", path, err)
	}

	// The upload takes a few seconds with nothing on screen; if the file is
	// double-clicked again meanwhile, ignore the second click instead of
	// uploading a duplicate.
	key := fmt.Sprintf("%s|%d|%d", strings.ToLower(path), info.Size(), info.ModTime().Unix())
	lock := filepath.Join(dataDir(), fmt.Sprintf("open-%x.lock", sha256.Sum256([]byte(key))))
	if li, err := os.Stat(lock); err == nil && time.Since(li.ModTime()) < 2*time.Minute {
		return nil
	}
	_ = os.WriteFile(lock, nil, 0o600)
	defer os.Remove(lock)

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	g, err := newGoogleClient(cfg)
	if err != nil {
		return err
	}
	st := loadState()

	// Same file, unchanged since last time? Re-open the existing Google copy
	// instead of creating a duplicate.
	if prev, ok := st.Files[key]; ok {
		if link, err := g.existingLink(prev); err == nil && link != "" {
			return openBrowser(withAccount(link, g.email))
		}
	}

	folderID, err := g.ensureFolder(cfg.DriveFolder, st.FolderID)
	if err != nil {
		return err
	}
	if folderID != st.FolderID {
		st.FolderID = folderID
	}

	id, link, err := g.uploadConverted(path, entry.Mime, entry.K.GoogleMime, folderID)
	if err != nil {
		return err
	}
	st.Files[key] = id
	_ = saveState(st)

	return openBrowser(withAccount(link, g.email))
}

// withAccount makes the browser open the doc as the signed-in account even
// if several Google accounts are logged into the browser.
func withAccount(link, email string) string {
	if email == "" {
		return link
	}
	sep := "?"
	if strings.Contains(link, "?") {
		sep = "&"
	}
	return link + sep + "authuser=" + email
}
