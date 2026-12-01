package gdrive

import (
	"encoding/json"
	"errors"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

// token 存在系統鑰匙圈：macOS Keychain、Windows 認證管理員。
const (
	keyringService = "YouTubeStudy"
	keyringUser    = "google-drive"
)

// 測試時可以換掉。
var kr keyringAPI = sysKeyring{}

type keyringAPI interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

type sysKeyring struct{}

func (sysKeyring) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (sysKeyring) Set(s, u, v string) error        { return keyring.Set(s, u, v) }
func (sysKeyring) Delete(s, u string) error        { return keyring.Delete(s, u) }

// storedToken 只存需要的欄位（Windows 認證管理員單筆上限 2560 位元組）。
type storedToken struct {
	AccessToken  string `json:"a"`
	RefreshToken string `json:"r"`
	Expiry       int64  `json:"e"`
	Email        string `json:"m,omitempty"`
}

// SaveToken 存 token（email 只是顯示用）。
func SaveToken(tok *oauth2.Token, email string) error {
	b, _ := json.Marshal(storedToken{
		AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken,
		Expiry: tok.Expiry.Unix(), Email: email,
	})
	return kr.Set(keyringService, keyringUser, string(b))
}

// LoadToken 回傳已存的 token；沒有登入時回傳 (nil, "", nil)。
func LoadToken() (*oauth2.Token, string, error) {
	s, err := kr.Get(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var st storedToken
	if err := json.Unmarshal([]byte(s), &st); err != nil || st.RefreshToken == "" {
		return nil, "", nil
	}
	tok := &oauth2.Token{AccessToken: st.AccessToken, RefreshToken: st.RefreshToken, TokenType: "Bearer"}
	if st.Expiry > 0 {
		tok.Expiry = unix(st.Expiry)
	}
	return tok, st.Email, nil
}

// UpdateToken 更新 access token，保留 email 與 refresh token。
func UpdateToken(tok *oauth2.Token) error {
	old, email, _ := LoadToken()
	if tok.RefreshToken == "" && old != nil {
		tok.RefreshToken = old.RefreshToken
	}
	return SaveToken(tok, email)
}

// DeleteToken 登出。
func DeleteToken() error {
	err := kr.Delete(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
