package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	authURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	tokenURL = "https://oauth2.googleapis.com/token"
	// drive.file = the app can only see files it created itself. It cannot
	// read the rest of your Drive.
	scopes = "openid email https://www.googleapis.com/auth/drive.file"
)

type token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
	Email        string    `json:"email"`
}

type googleClient struct {
	cfg   config
	tok   *token
	email string
	http  *http.Client
}

func tokenPath() string { return filepath.Join(dataDir(), "token.bin") }

func newGoogleClient(cfg config) (*googleClient, error) {
	g := &googleClient{cfg: cfg, http: &http.Client{Timeout: 10 * time.Minute}}
	if t, err := readToken(); err == nil && t.RefreshToken != "" {
		g.tok = t
	} else {
		t, err := signIn(cfg)
		if err != nil {
			return nil, err
		}
		g.tok = t
	}
	g.email = g.tok.Email
	return g, nil
}

func readToken() (*token, error) {
	enc, err := os.ReadFile(tokenPath())
	if err != nil {
		return nil, err
	}
	raw, err := unprotect(enc)
	if err != nil {
		return nil, err
	}
	var t token
	return &t, json.Unmarshal(raw, &t)
}

func writeToken(t *token) error {
	raw, _ := json.Marshal(t)
	enc, err := protect(raw)
	if err != nil {
		return err
	}
	return os.WriteFile(tokenPath(), enc, 0o600)
}

func signOut() error {
	if t, err := readToken(); err == nil && t.RefreshToken != "" {
		http.PostForm("https://oauth2.googleapis.com/revoke", url.Values{"token": {t.RefreshToken}})
	}
	os.Remove(tokenPath())
	os.Remove(filepath.Join(dataDir(), "state.json"))
	return nil
}

// signIn runs the standard desktop OAuth flow: open the browser, catch the
// redirect on a local port, exchange the code for tokens.
func signIn(cfg config) (*token, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)

	verifier := randString(48)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	stateParam := randString(16)

	q := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {scopes},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {stateParam},
		"access_type":           {"offline"},
		"prompt":                {"consent select_account"},
	}

	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		v := r.URL.Query()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch {
		case v.Get("state") != stateParam:
			io.WriteString(w, page("Sign-in failed", "Please try again."))
			ch <- result{err: errors.New("sign-in failed (state mismatch)")}
		case v.Get("error") != "":
			io.WriteString(w, page("Sign-in cancelled", "You can close this tab."))
			ch <- result{err: fmt.Errorf("sign-in cancelled: %s", v.Get("error"))}
		default:
			io.WriteString(w, page("You're signed in", "Opening your document&hellip; you can close this tab."))
			ch <- result{code: v.Get("code")}
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()

	if err := openBrowser(authURL + "?" + q.Encode()); err != nil {
		return nil, err
	}

	var res result
	select {
	case res = <-ch:
	case <-time.After(5 * time.Minute):
		return nil, errors.New("sign-in timed out")
	}
	if res.err != nil {
		return nil, res.err
	}

	resp, err := http.PostForm(tokenURL, url.Values{
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {res.code},
		"code_verifier": {verifier},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {redirect},
	})
	if err != nil {
		return nil, err
	}
	t, idTok, err := parseTokenResponse(resp)
	if err != nil {
		return nil, err
	}
	t.Email = emailFromIDToken(idTok)
	return t, writeToken(t)
}

func parseTokenResponse(resp *http.Response) (*token, string, error) {
	defer resp.Body.Close()
	var body struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		IDToken      string `json:"id_token"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, "", err
	}
	if body.Error != "" {
		return nil, "", fmt.Errorf("Google sign-in error: %s %s", body.Error, body.ErrorDesc)
	}
	return &token{
		AccessToken:  body.AccessToken,
		RefreshToken: body.RefreshToken,
		Expiry:       time.Now().Add(time.Duration(body.ExpiresIn) * time.Second),
	}, body.IDToken, nil
}

func emailFromIDToken(idt string) string {
	parts := strings.Split(idt, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Email string `json:"email"`
	}
	json.Unmarshal(b, &c)
	return c.Email
}

// accessToken returns a valid access token, refreshing it when it's expired.
func (g *googleClient) accessToken() (string, error) {
	if g.tok.AccessToken != "" && time.Now().Before(g.tok.Expiry.Add(-time.Minute)) {
		return g.tok.AccessToken, nil
	}
	resp, err := http.PostForm(tokenURL, url.Values{
		"client_id":     {g.cfg.ClientID},
		"client_secret": {g.cfg.ClientSecret},
		"refresh_token": {g.tok.RefreshToken},
		"grant_type":    {"refresh_token"},
	})
	if err != nil {
		return "", err
	}
	t, _, err := parseTokenResponse(resp)
	if err != nil {
		// Refresh token revoked or expired: sign in again.
		nt, err2 := signIn(g.cfg)
		if err2 != nil {
			return "", err2
		}
		g.tok, g.email = nt, nt.Email
		return nt.AccessToken, nil
	}
	g.tok.AccessToken, g.tok.Expiry = t.AccessToken, t.Expiry
	_ = writeToken(g.tok)
	return g.tok.AccessToken, nil
}

func (g *googleClient) do(req *http.Request) (*http.Response, error) {
	at, err := g.accessToken()
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+at)
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Google returned %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return resp, nil
}

// existingLink returns the editor link of a file we uploaded before, or an
// error if it was deleted/trashed.
func (g *googleClient) existingLink(id string) (string, error) {
	req, _ := http.NewRequest("GET", "https://www.googleapis.com/drive/v3/files/"+url.PathEscape(id)+"?fields=webViewLink,trashed", nil)
	resp, err := g.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var f struct {
		WebViewLink string `json:"webViewLink"`
		Trashed     bool   `json:"trashed"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
		return "", err
	}
	if f.Trashed {
		return "", errors.New("trashed")
	}
	return f.WebViewLink, nil
}

// ensureFolder makes sure the folder that holds opened files exists.
func (g *googleClient) ensureFolder(name, knownID string) (string, error) {
	if knownID != "" {
		req, _ := http.NewRequest("GET", "https://www.googleapis.com/drive/v3/files/"+url.PathEscape(knownID)+"?fields=id,trashed", nil)
		if resp, err := g.do(req); err == nil {
			var f struct {
				Trashed bool `json:"trashed"`
			}
			json.NewDecoder(resp.Body).Decode(&f)
			resp.Body.Close()
			if !f.Trashed {
				return knownID, nil
			}
		}
	}
	meta, _ := json.Marshal(map[string]string{"name": name, "mimeType": "application/vnd.google-apps.folder"})
	req, _ := http.NewRequest("POST", "https://www.googleapis.com/drive/v3/files?fields=id", bytes.NewReader(meta))
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	resp, err := g.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var f struct {
		ID string `json:"id"`
	}
	return f.ID, json.NewDecoder(resp.Body).Decode(&f)
}

// uploadConverted sends the file to Google and asks for it to be converted
// to a native Docs/Sheets/Slides file. Uses a resumable upload so large
// files work too.
func (g *googleClient) uploadConverted(path, srcMime, googleMime, folderID string) (id, link string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	info, _ := f.Stat()

	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	metaMap := map[string]any{"name": name, "mimeType": googleMime}
	if folderID != "" {
		metaMap["parents"] = []string{folderID}
	}
	meta, _ := json.Marshal(metaMap)

	req, _ := http.NewRequest("POST",
		"https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable&fields=id,webViewLink",
		bytes.NewReader(meta))
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Upload-Content-Type", srcMime)
	req.Header.Set("X-Upload-Content-Length", strconv.FormatInt(info.Size(), 10))
	resp, err := g.do(req)
	if err != nil {
		return "", "", err
	}
	resp.Body.Close()
	session := resp.Header.Get("Location")
	if session == "" {
		return "", "", errors.New("Google did not start the upload")
	}

	put, _ := http.NewRequest("PUT", session, f)
	put.ContentLength = info.Size()
	put.Header.Set("Content-Type", srcMime)
	resp, err = g.do(put)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var out struct {
		ID          string `json:"id"`
		WebViewLink string `json:"webViewLink"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", err
	}
	return out.ID, out.WebViewLink, nil
}

func randString(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)[:n]
}

func page(title, msg string) string {
	return `<!doctype html><meta charset="utf-8"><title>` + title + `</title>
<body style="font-family:Segoe UI,Arial,sans-serif;display:grid;place-items:center;height:90vh;color:#202124">
<div style="text-align:center"><h2>` + title + `</h2><p>` + msg + `</p></div>`
}
