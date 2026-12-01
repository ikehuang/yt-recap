package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/oauth2"

	"youtube-study/internal/config"
	"youtube-study/internal/gdrive"
)

// DriveStatus 給設定頁顯示。
type DriveStatus struct {
	Enabled       bool   `json:"enabled"`
	Configured    bool   `json:"configured"`    // 有 OAuth 用戶端（自己的或內建的）
	BuiltinClient bool   `json:"builtinClient"` // 這個版本有內建用戶端
	LoggedIn      bool   `json:"loggedIn"`
	Email         string `json:"email"`
	Folder        string `json:"folder"`
	Error         string `json:"error"`
}

func credsOf(s config.Settings) gdrive.Credentials {
	return gdrive.Credentials{ClientID: s.DriveClientID, ClientSecret: s.DriveClientSecret}
}

func (a *App) GetDriveStatus() DriveStatus {
	s := config.Load()
	st := DriveStatus{
		Enabled:       s.DriveEnabled,
		Configured:    credsOf(s).Configured(),
		BuiltinClient: gdrive.DefaultClientID != "",
		Folder:        s.DriveFolder,
	}
	tok, email, err := gdrive.LoadToken()
	if err != nil {
		st.Error = "無法讀取系統鑰匙圈：" + err.Error()
	}
	st.LoggedIn, st.Email = tok != nil, email
	return st
}

// ImportClientSecret 讓使用者選擇 Google Cloud Console 下載的 client_secret_*.json。
func (a *App) ImportClientSecret() (DriveStatus, error) {
	path, err := wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   "選擇 OAuth 用戶端 JSON（client_secret_….json）",
		Filters: []wruntime.FileFilter{{DisplayName: "JSON", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return a.GetDriveStatus(), err
	}
	c, err := gdrive.ParseClientSecretFile(path)
	if err != nil {
		return a.GetDriveStatus(), err
	}
	_, err = config.Update(func(s *config.Settings) {
		if s.DriveClientID != c.ClientID {
			_ = gdrive.DeleteToken() // 換了用戶端，舊 token 不能用
		}
		s.DriveClientID, s.DriveClientSecret = c.ClientID, c.ClientSecret
	})
	return a.GetDriveStatus(), err
}

var (
	loginMu     sync.Mutex
	loginCancel context.CancelFunc
)

// DriveLogin 開啟瀏覽器登入 Google，最多等 5 分鐘。
func (a *App) DriveLogin() (DriveStatus, error) {
	loginMu.Lock()
	if loginCancel != nil {
		loginMu.Unlock()
		return a.GetDriveStatus(), errors.New("登入進行中，請到瀏覽器完成")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	loginCancel = cancel
	loginMu.Unlock()
	defer func() {
		loginMu.Lock()
		loginCancel = nil
		loginMu.Unlock()
		cancel()
	}()

	s := config.Load()
	creds := credsOf(s)
	tok, err := gdrive.Login(ctx, creds, func(u string) { wruntime.BrowserOpenURL(a.ctx, u) })
	if err != nil {
		return a.GetDriveStatus(), err
	}
	client := gdrive.NewClient(gdrive.HTTPClient(creds, tok, nil))
	email, _ := client.Email(ctx) // 只是顯示用，失敗沒關係
	if err := gdrive.SaveToken(tok, email); err != nil {
		return a.GetDriveStatus(), fmt.Errorf("無法存到系統鑰匙圈：%w", err)
	}
	_, _ = config.Update(func(s *config.Settings) {
		s.DriveEnabled = true
		s.DriveFolderID = "" // 換帳號時重新找資料夾
	})
	return a.GetDriveStatus(), nil
}

func (a *App) DriveCancelLogin() {
	loginMu.Lock()
	defer loginMu.Unlock()
	if loginCancel != nil {
		loginCancel()
	}
}

// DriveLogout 撤銷授權並刪除本機 token。
func (a *App) DriveLogout() (DriveStatus, error) {
	if tok, _, _ := gdrive.LoadToken(); tok != nil {
		gdrive.Revoke(a.ctx, tok)
	}
	err := gdrive.DeleteToken()
	_, _ = config.Update(func(s *config.Settings) { s.DriveFolderID = "" })
	return a.GetDriveStatus(), err
}

// ---------- 上傳 ----------

// driveUploader 實作 pipeline.Uploader；一個佇列共用一個，資料夾只找一次。
type driveUploader struct {
	client   *gdrive.Client
	folder   string
	folderID string
	setupErr error
}

// newDriveUploader 依設定建立上傳器；未啟用時回傳 nil。
func newDriveUploader(s config.Settings) *driveUploader {
	if !s.DriveEnabled {
		return nil
	}
	creds := credsOf(s)
	if !creds.Configured() {
		return &driveUploader{setupErr: errors.New("尚未設定 Google OAuth 用戶端，請到「設定」匯入")}
	}
	tok, _, err := gdrive.LoadToken()
	if err != nil {
		return &driveUploader{setupErr: fmt.Errorf("無法讀取系統鑰匙圈：%w", err)}
	}
	if tok == nil {
		return &driveUploader{setupErr: errors.New("尚未登入 Google，請到「設定」登入")}
	}
	h := gdrive.HTTPClient(creds, tok, func(t *oauth2.Token) { _ = gdrive.UpdateToken(t) })
	return &driveUploader{client: gdrive.NewClient(h), folder: s.DriveFolder, folderID: s.DriveFolderID}
}

func (d *driveUploader) Upload(ctx context.Context, title, markdown string) (string, error) {
	if d.setupErr != nil {
		return "", d.setupErr
	}
	id, err := d.client.EnsureFolder(ctx, d.folder, d.folderID)
	if err != nil {
		return "", friendlyDriveErr(err)
	}
	if id != d.folderID {
		d.folderID = id
		_, _ = config.Update(func(s *config.Settings) { s.DriveFolderID = id })
	}
	f, err := d.client.UploadDoc(ctx, id, title, markdown)
	if err != nil {
		return "", friendlyDriveErr(err)
	}
	return f.WebViewLink, nil
}

func friendlyDriveErr(err error) error {
	if gdrive.IsAuthError(err) {
		return errors.New("Google 登入已失效，請到「設定」重新登入（本機筆記已儲存）")
	}
	if strings.Contains(err.Error(), "has not been used in project") || strings.Contains(err.Error(), "is disabled") {
		return errors.New("Google Cloud 專案尚未啟用 Google Drive API，請到 Cloud Console 啟用後再試")
	}
	return err
}
