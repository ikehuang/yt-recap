package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

const (
	folderMime = "application/vnd.google-apps.folder"
	docMime    = "application/vnd.google-apps.document"
)

// Client 是精簡的 Drive v3 REST 用戶端（只用到四個 API，不引入整個 google-api-go-client）。
type Client struct {
	HTTP       *http.Client
	BaseURL    string // https://www.googleapis.com/drive/v3
	UploadURL  string // https://www.googleapis.com/upload/drive/v3
	retryDelay time.Duration
}

func NewClient(h *http.Client) *Client {
	return &Client{
		HTTP:       h,
		BaseURL:    "https://www.googleapis.com/drive/v3",
		UploadURL:  "https://www.googleapis.com/upload/drive/v3",
		retryDelay: 2 * time.Second,
	}
}

// File 是上傳結果。
type File struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	WebViewLink string `json:"webViewLink"`
	Trashed     bool   `json:"trashed"`
}

// APIError 是 Drive 回傳的錯誤。
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Google Drive 錯誤 %d：%s", e.Status, e.Message)
}

// IsNotFound 表示檔案不存在（或 drive.file 範圍看不到）。
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// IsAuthError 表示需要重新登入。
func IsAuthError(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "invalid_grant")
}

// Email 回傳登入帳號（顯示用）。
func (c *Client) Email(ctx context.Context) (string, error) {
	var out struct {
		User struct {
			EmailAddress string `json:"emailAddress"`
		} `json:"user"`
	}
	err := c.do(ctx, http.MethodGet, c.BaseURL+"/about?fields=user(emailAddress)", nil, "", &out)
	return out.User.EmailAddress, err
}

// EnsureFolder 回傳資料夾 ID：快取的 ID 還在就用，否則找 app 建立過的同名資料夾，再沒有就在根目錄建立。
func (c *Client) EnsureFolder(ctx context.Context, name, cachedID string) (string, error) {
	if cachedID != "" {
		var f File
		err := c.do(ctx, http.MethodGet, c.BaseURL+"/files/"+url.PathEscape(cachedID)+"?fields=id,trashed", nil, "", &f)
		if err == nil && !f.Trashed {
			return f.ID, nil
		}
		if err != nil && !IsNotFound(err) {
			return "", err
		}
	}

	q := fmt.Sprintf("name = '%s' and mimeType = '%s' and 'root' in parents and trashed = false",
		escapeQuery(name), folderMime)
	var list struct {
		Files []File `json:"files"`
	}
	if err := c.do(ctx, http.MethodGet, c.BaseURL+"/files?"+url.Values{
		"q": {q}, "fields": {"files(id,name)"}, "pageSize": {"10"}, "orderBy": {"createdTime"},
	}.Encode(), nil, "", &list); err != nil {
		return "", err
	}
	if len(list.Files) > 0 {
		return list.Files[0].ID, nil
	}

	body, _ := json.Marshal(map[string]any{"name": name, "mimeType": folderMime, "parents": []string{"root"}})
	var f File
	if err := c.do(ctx, http.MethodPost, c.BaseURL+"/files?fields=id", bytes.NewReader(body), "application/json", &f); err != nil {
		return "", err
	}
	return f.ID, nil
}

// UploadDoc 把 Markdown 上傳成 Google 文件。先用 text/markdown 讓 Drive 轉換格式，
// 失敗（例如 400 不支援）時改用 text/plain。
func (c *Client) UploadDoc(ctx context.Context, folderID, title, markdown string) (*File, error) {
	f, err := c.upload(ctx, folderID, title, markdown, "text/markdown")
	if err == nil {
		return f, nil
	}
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusBadRequest {
		return c.upload(ctx, folderID, title, markdown, "text/plain")
	}
	return nil, err
}

func (c *Client) upload(ctx context.Context, folderID, title, content, mediaType string) (*File, error) {
	meta, _ := json.Marshal(map[string]any{"name": title, "mimeType": docMime, "parents": []string{folderID}})

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "application/json; charset=UTF-8")
	pw, _ := mw.CreatePart(h)
	pw.Write(meta)
	h = textproto.MIMEHeader{}
	h.Set("Content-Type", mediaType+"; charset=UTF-8")
	pw, _ = mw.CreatePart(h)
	io.WriteString(pw, content)
	mw.Close()

	var f File
	err := c.do(ctx, http.MethodPost,
		c.UploadURL+"/files?uploadType=multipart&fields=id,name,webViewLink",
		bytes.NewReader(buf.Bytes()), "multipart/related; boundary="+mw.Boundary(), &f)
	if err != nil {
		return nil, err
	}
	if f.WebViewLink == "" {
		f.WebViewLink = "https://docs.google.com/document/d/" + f.ID + "/edit"
	}
	return &f, nil
}

// do 送出請求並解析 JSON。429 / 5xx 會重試兩次。
func (c *Client) do(ctx context.Context, method, u string, body *bytes.Reader, contentType string, out any) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.retryDelay * time.Duration(attempt)):
			}
			if body != nil {
				body.Seek(0, io.SeekStart)
			}
		}
		var rd io.Reader
		if body != nil {
			rd = body
		}
		req, err := http.NewRequestWithContext(ctx, method, u, rd)
		if err != nil {
			return err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			if strings.Contains(err.Error(), "invalid_grant") {
				return err // refresh token 失效，不必重試
			}
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out != nil {
				return json.Unmarshal(data, out)
			}
			return nil
		}
		lastErr = &APIError{Status: resp.StatusCode, Message: apiMessage(data)}
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
			return lastErr
		}
	}
	return lastErr
}

func apiMessage(data []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// escapeQuery 跳脫 Drive 查詢字串中的 \ 與 '。
func escapeQuery(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s)
}

func unix(sec int64) time.Time { return time.Unix(sec, 0) }
