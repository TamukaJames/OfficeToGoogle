# OfficeToGoogle

*Version 1.0.0 · M&J Media · MIT licensed*

![OfficeToGoogle icons](docs/icons.png)

Double-click a Word, Excel or PowerPoint file and it opens in **Google Docs, Sheets or Slides** in your browser.

| You double-click | It opens in |
|---|---|
| .docx .doc .docm .dotx .dot .rtf | Google Docs |
| .xlsx .xls .xlsm .xltx .xlt | Google Sheets |
| .pptx .ppt .pptm .ppsx .pps .potx .pot | Google Slides |

## What happens when you double-click a file

1. Windows starts `OfficeToGoogle.exe` with the file.
2. The program sends the file to Google and asks for it to be converted. Google Docs can only edit files that are stored in Google, so this step is required. The converted copy goes in a Drive folder called **Opened from PC**.
3. Your default browser opens the converted document, signed in to the right Google account.

The whole process takes about 1–3 seconds. No window appears unless something goes wrong. If you open the same file again and it hasn't changed, the program reopens the copy that's already in Google instead of creating a duplicate.

---

## One-time setup (about 10 minutes)

### 1. Create a Google sign-in key for the app

Google requires every app that signs users in to have its own client ID.

1. Go to <https://console.cloud.google.com/> and create a project, for example "OfficeToGoogle".
2. Go to **APIs & Services → Library**, search for **Google Drive API**, and click **Enable**.
3. Go to **Google Auth Platform** (also listed as **OAuth consent screen**):
   - **Branding:** enter the app name and your support email.
   - **Audience:**
     - If you use **Google Workspace** (company email), choose **Internal**. With Internal, there's no warning screen and no expiry.
     - Otherwise, choose **External**, then click **Publish app** so it's **In production**. If you leave it in *Testing*, Google signs you out every 7 days.
   - **Data access:** add the scope `https://www.googleapis.com/auth/drive.file`. With this scope, the app can only see the files it creates. It can't see the rest of your Drive.
4. Go to **Clients → Create client**. Set **Application type** to **Desktop app**, then click **Create**.
5. Copy the **Client ID** and **Client secret**.

### 2. Create config.json

Copy `config.example.json` to `config.json` in the same folder as the `.exe`, and paste in your values:

```json
{
  "client_id": "1234567890-abc.apps.googleusercontent.com",
  "client_secret": "GOCSPX-...",
  "drive_folder": "Opened from PC"
}
```

### 3. Install

Double-click **OfficeToGoogle.exe**. It does the following:

- Copies itself to `%LOCALAPPDATA%\Programs\OfficeToGoogle`. Administrator rights aren't needed.
- Registers itself as an app that can open the file types above.
- Opens Google sign-in once. Your sign-in is stored encrypted with your Windows account, using DPAPI.
- Opens **Settings → Default apps** on the OfficeToGoogle page.

### 4. Make it the default (Windows requires this step)

On the Default apps page, click each file type you want, for example `.docx`, `.xlsx` and `.pptx`, and choose **OfficeToGoogle**.

Windows doesn't let any program set itself as the default. Even Chrome and Edge have to send you to this screen. Alternatively, right-click a file, choose **Open with → Choose another app → OfficeToGoogle**, and select **Always**.

> **SmartScreen warning:** the first time you run the `.exe`, Windows may show "Windows protected your PC" because the program isn't code-signed. Click **More info → Run anyway**. To share the program with other people, buy a code-signing certificate so this warning doesn't appear.

---

## Good to know

- **Your local file is not changed.** Edits are saved in the Google version. To get a Word, Excel or PowerPoint file back, use **File → Download** in Google.
- **Uninstall:** go to **Settings → Apps → Installed apps → OfficeToGoogle → Uninstall**, or run `OfficeToGoogle.exe --uninstall`. This removes the file associations and signs you out.
- **Switch Google account:** run `OfficeToGoogle.exe --signout`, then open any file.
- Google's conversion size limits apply. Very large spreadsheets (over about 100 MB, or over 10 million cells) won't convert.

## Building from source

You need Go 1.22 or later and Node.js. The build runs on Linux, macOS or Windows (with Git Bash):

```
./build.sh
```

The output is `dist/OfficeToGoogle.exe`, with the app icon and version details embedded. To build your own Google client ID in, so `config.json` isn't needed:

```
GOOGLE_CLIENT_ID=... GOOGLE_CLIENT_SECRET=... ./build.sh
```

The source code is dependency-free Go (standard library only):

| File | What it does |
|---|---|
| `main.go` | Entry point and the double-click flow |
| `google.go` | Google sign-in (OAuth with PKCE) and the Drive upload with conversion |
| `windows.go` | File-type registration, encrypted token storage (DPAPI), dialogs |
| `config.go` | Config and local state |
| `stamp.js` | Adds the icon and version details to the `.exe` |

## Contributing

Issues and pull requests are welcome.

## License

MIT, see [LICENSE](LICENSE). Not affiliated with or endorsed by Google or Microsoft. Google Docs, Sheets and Slides are trademarks of Google LLC. Word, Excel and PowerPoint are trademarks of Microsoft Corporation.
