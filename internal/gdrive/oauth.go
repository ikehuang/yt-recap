// Package gdrive 負責 Google Drive：OAuth 登入（桌面 loopback + PKCE）、
// token 存放、找／建立資料夾、把 Markdown 上傳成 Google 文件。
//
// 權限範圍只用 drive.file：app 只能看到「自己建立的」檔案與資料夾。
// 這是非敏感範圍，不需要 Google 的安全審查，但代表 app 看不到使用者手動建立的 Study 資料夾，
// 會在雲端硬碟根目錄自己建立一個。
package gdrive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// 發佈時可以用 ldflags 內建自己的 OAuth 用戶端，使用者就不必自己申請：
//
//	wails build -ldflags "-X youtube-study/internal/gdrive.DefaultClientID=xxx -X youtube-study/internal/gdrive.DefaultClientSecret=yyy"
//
// 桌面應用程式的 client secret 依 Google 文件並不被視為機密。
var (
	DefaultClientID     string
	DefaultClientSecret string
)

const ScopeDriveFile = "https://www.googleapis.com/auth/drive.file"

var googleEndpoint = oauth2.Endpoint{
	AuthURL:   "https://accounts.google.com/o/oauth2/auth",
	TokenURL:  "https://oauth2.googleapis.com/token",
	AuthStyle: oauth2.AuthStyleInParams,
}

// Credentials 是 OAuth 用戶端（Google Cloud Console →「桌面應用程式」）。
type Credentials struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// Resolve 使用者有填就用使用者的，否則用內建的。
func (c Credentials) Resolve() Credentials {
	if c.ClientID != "" {
		return c
	}
	return Credentials{ClientID: DefaultClientID, ClientSecret: DefaultClientSecret}
}

func (c Credentials) Configured() bool { return c.Resolve().ClientID != "" }

func (c Credentials) config(redirect string) *oauth2.Config {
	r := c.Resolve()
	return &oauth2.Config{
		ClientID:     r.ClientID,
		ClientSecret: r.ClientSecret,
		Endpoint:     googleEndpoint,
		Scopes:       []string{ScopeDriveFile},
		RedirectURL:  redirect,
	}
}

// ParseClientSecretFile 讀取 Google Cloud Console 下載的 client_secret_xxx.json。
func ParseClientSecretFile(path string) (Credentials, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Credentials{}, err
	}
	var f struct {
		Installed *struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		} `json:"installed"`
		Web *struct{} `json:"web"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return Credentials{}, fmt.Errorf("不是有效的 JSON：%w", err)
	}
	if f.Installed == nil {
		if f.Web != nil {
			return Credentials{}, errors.New("這是「網頁應用程式」的用戶端，請改建立「桌面應用程式」類型")
		}
		return Credentials{}, errors.New("找不到 installed 欄位，請確認是 OAuth 用戶端（桌面應用程式）的 JSON")
	}
	return Credentials{ClientID: f.Installed.ClientID, ClientSecret: f.Installed.ClientSecret}, nil
}

// Login 執行瀏覽器登入：在 127.0.0.1 開一個臨時連接埠接收回呼，用 PKCE 換取 token。
// openURL 負責開啟系統瀏覽器。
func Login(ctx context.Context, creds Credentials, openURL func(string)) (*oauth2.Token, error) {
	if !creds.Configured() {
		return nil, errors.New("尚未設定 Google OAuth 用戶端")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	cfg := creds.config(redirect)

	state := oauth2.GenerateVerifier() // 隨機字串，順便當 state
	verifier := oauth2.GenerateVerifier()
	authURL := cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier))

	type result struct {
		code string
		err  error
	}
	ch := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("state 不符，已中止登入")
		case q.Get("error") != "":
			res.err = fmt.Errorf("Google 拒絕授權：%s", q.Get("error"))
		case q.Get("code") == "":
			res.err = errors.New("沒有收到授權碼")
		default:
			res.code = q.Get("code")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if res.err != nil {
			fmt.Fprintf(w, page, "登入失敗", res.err.Error())
		} else {
			fmt.Fprintf(w, page, "登入成功", "可以關閉這個分頁，回到 YouTube 學習筆記。")
		}
		select {
		case ch <- res:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	openURL(authURL)

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("登入逾時（5 分鐘）")
		}
		return nil, errors.New("已取消登入")
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		tok, err := cfg.Exchange(ctx, res.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return nil, fmt.Errorf("換取 token 失敗：%w", err)
		}
		if tok.RefreshToken == "" {
			return nil, errors.New("Google 沒有回傳 refresh token，請到 Google 帳戶的「第三方存取權」移除本 app 後再登入一次")
		}
		return tok, nil
	}
}

const page = `<!doctype html><meta charset="utf-8"><title>%[1]s</title>
<body style="font-family:-apple-system,'Segoe UI','Microsoft JhengHei',sans-serif;padding:48px;text-align:center">
<h2>%[1]s</h2><p>%[2]s</p></body>`

// HTTPClient 回傳會自動更新 access token 的 http.Client；token 更新時呼叫 onRefresh 存起來。
func HTTPClient(creds Credentials, tok *oauth2.Token, onRefresh func(*oauth2.Token)) *http.Client {
	base := creds.config("").TokenSource(context.Background(), tok)
	return oauth2.NewClient(context.Background(), &savingSource{src: base, last: tok.AccessToken, onRefresh: onRefresh})
}

type savingSource struct {
	mu        sync.Mutex
	src       oauth2.TokenSource
	last      string
	onRefresh func(*oauth2.Token)
}

func (s *savingSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.src.Token()
	if err != nil {
		return nil, err
	}
	if t.AccessToken != s.last {
		s.last = t.AccessToken
		if s.onRefresh != nil {
			s.onRefresh(t)
		}
	}
	return t, nil
}

// Revoke 撤銷授權（登出時呼叫，失敗不影響本機登出）。
func Revoke(ctx context.Context, tok *oauth2.Token) {
	t := tok.RefreshToken
	if t == "" {
		t = tok.AccessToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://oauth2.googleapis.com/revoke", strings.NewReader(url.Values{"token": {t}}.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
}
