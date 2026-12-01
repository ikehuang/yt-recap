package gdrive

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

// ---------- 假的 Drive 伺服器 ----------

type fakeDrive struct {
	mu          sync.Mutex
	folders     map[string]string // id → name
	uploads     []fakeUpload
	rejectMD    bool
	nextID      int
	queries     []string
	fail500once bool
}

type fakeUpload struct {
	Meta      map[string]any
	MediaType string
	Content   string
}

func (f *fakeDrive) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.fail500once {
			f.fail500once = false
			http.Error(w, `{"error":{"message":"backend"}}`, 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/drive/v3/files":
			q := r.URL.Query().Get("q")
			f.queries = append(f.queries, q)
			var files []map[string]string
			for id, name := range f.folders {
				if strings.Contains(q, "name = '"+escapeQuery(name)+"'") {
					files = append(files, map[string]string{"id": id, "name": name})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"files": files})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/drive/v3/files/"):
			id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			if _, ok := f.folders[id]; !ok {
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"File not found"}}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "trashed": false})
		case r.Method == "POST" && r.URL.Path == "/drive/v3/files":
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			f.nextID++
			id := "folder" + string(rune('0'+f.nextID))
			f.folders[id] = m["name"].(string)
			json.NewEncoder(w).Encode(map[string]any{"id": id})
		case r.Method == "POST" && r.URL.Path == "/upload/drive/v3/files":
			if r.URL.Query().Get("uploadType") != "multipart" {
				t.Errorf("uploadType = %q", r.URL.Query().Get("uploadType"))
			}
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			p1, _ := mr.NextPart()
			var meta map[string]any
			json.NewDecoder(p1).Decode(&meta)
			p2, _ := mr.NextPart()
			mt, _, _ := mime.ParseMediaType(p2.Header.Get("Content-Type"))
			b, _ := io.ReadAll(p2)
			if mt == "text/markdown" && f.rejectMD {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"Unsupported"}}`)
				return
			}
			f.uploads = append(f.uploads, fakeUpload{meta, mt, string(b)})
			json.NewEncoder(w).Encode(map[string]any{"id": "doc1", "name": meta["name"], "webViewLink": "https://docs.google.com/document/d/doc1/edit"})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	})
}

func newTestClient(t *testing.T, fd *fakeDrive) *Client {
	srv := httptest.NewServer(fd.handler(t))
	t.Cleanup(srv.Close)
	c := NewClient(srv.Client())
	c.BaseURL = srv.URL + "/drive/v3"
	c.UploadURL = srv.URL + "/upload/drive/v3"
	c.retryDelay = time.Millisecond
	return c
}

func TestEnsureFolder(t *testing.T) {
	fd := &fakeDrive{folders: map[string]string{}}
	c := newTestClient(t, fd)
	ctx := context.Background()

	// 快取的 ID 已不存在 → 搜尋不到 → 建立
	id, err := c.EnsureFolder(ctx, "Study", "gone")
	if err != nil || id == "" {
		t.Fatalf("create: %q %v", id, err)
	}
	if fd.folders[id] != "Study" {
		t.Fatalf("folder not created: %v", fd.folders)
	}
	// 沒有快取 → 搜尋找到同一個
	id2, err := c.EnsureFolder(ctx, "Study", "")
	if err != nil || id2 != id {
		t.Fatalf("search: %q %v", id2, err)
	}
	// 快取有效 → 直接用，不搜尋
	n := len(fd.queries)
	id3, err := c.EnsureFolder(ctx, "Study", id)
	if err != nil || id3 != id || len(fd.queries) != n {
		t.Fatalf("cached: %q %v queries=%d→%d", id3, err, n, len(fd.queries))
	}
	// 名稱有單引號要跳脫
	if _, err := c.EnsureFolder(ctx, "Ike's notes", ""); err != nil {
		t.Fatal(err)
	}
	if q := fd.queries[len(fd.queries)-1]; !strings.Contains(q, `Ike\'s notes`) {
		t.Errorf("query not escaped: %s", q)
	}
}

func TestUploadDoc(t *testing.T) {
	fd := &fakeDrive{folders: map[string]string{"f1": "Study"}}
	c := newTestClient(t, fd)
	md := "# 一句話重點\n繁體中文內容"
	f, err := c.UploadDoc(context.Background(), "f1", `影片: "標題"`, md)
	if err != nil {
		t.Fatal(err)
	}
	if f.WebViewLink == "" || len(fd.uploads) != 1 {
		t.Fatalf("result %+v uploads %d", f, len(fd.uploads))
	}
	u := fd.uploads[0]
	if u.MediaType != "text/markdown" || u.Content != md {
		t.Errorf("media %q content %q", u.MediaType, u.Content)
	}
	if u.Meta["name"] != `影片: "標題"` || u.Meta["mimeType"] != docMime {
		t.Errorf("meta %v", u.Meta)
	}
	if p := u.Meta["parents"].([]any); len(p) != 1 || p[0] != "f1" {
		t.Errorf("parents %v", p)
	}
}

func TestUploadFallbackAndRetry(t *testing.T) {
	fd := &fakeDrive{folders: map[string]string{"f1": "Study"}, rejectMD: true, fail500once: true}
	c := newTestClient(t, fd)
	if _, err := c.UploadDoc(context.Background(), "f1", "t", "body"); err != nil {
		t.Fatal(err)
	}
	if len(fd.uploads) != 1 || fd.uploads[0].MediaType != "text/plain" || fd.uploads[0].Content != "body" {
		t.Fatalf("uploads %+v", fd.uploads)
	}
}

// ---------- OAuth 登入流程 ----------

func TestLogin(t *testing.T) {
	var gotVerifier, gotRedirect string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code") != "the-code" {
			t.Errorf("code = %q", r.Form.Get("code"))
		}
		gotVerifier = r.Form.Get("code_verifier")
		gotRedirect = r.Form.Get("redirect_uri")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"at","refresh_token":"rt","token_type":"Bearer","expires_in":3600}`)
	}))
	defer tokenSrv.Close()
	old := googleEndpoint
	googleEndpoint.TokenURL = tokenSrv.URL
	defer func() { googleEndpoint = old }()

	var authURL *url.URL
	openURL := func(raw string) {
		authURL, _ = url.Parse(raw)
		q := authURL.Query()
		go func() {
			cb := q.Get("redirect_uri") + "?" + url.Values{"code": {"the-code"}, "state": {q.Get("state")}}.Encode()
			resp, err := http.Get(cb)
			if err == nil {
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if !strings.Contains(string(b), "登入成功") {
					t.Errorf("callback page: %s", b)
				}
			}
		}()
	}
	tok, err := Login(context.Background(), Credentials{ClientID: "cid", ClientSecret: "sec"}, openURL)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at" || tok.RefreshToken != "rt" {
		t.Fatalf("token %+v", tok)
	}
	q := authURL.Query()
	for k, want := range map[string]string{
		"client_id": "cid", "access_type": "offline", "prompt": "consent",
		"code_challenge_method": "S256", "scope": ScopeDriveFile, "response_type": "code",
	} {
		if q.Get(k) != want {
			t.Errorf("auth url %s = %q, want %q", k, q.Get(k), want)
		}
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || gotRedirect != q.Get("redirect_uri") {
		t.Errorf("redirect %q / %q", q.Get("redirect_uri"), gotRedirect)
	}
	if gotVerifier == "" || q.Get("code_challenge") == "" {
		t.Error("PKCE missing")
	}
}

func TestLoginBadState(t *testing.T) {
	openURL := func(raw string) {
		u, _ := url.Parse(raw)
		go http.Get(u.Query().Get("redirect_uri") + "?code=x&state=wrong")
	}
	_, err := Login(context.Background(), Credentials{ClientID: "cid"}, openURL)
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	_, err := Login(ctx, Credentials{ClientID: "cid"}, func(string) { cancel() })
	if err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("err = %v", err)
	}
}

// ---------- token 存放 ----------

type memKeyring map[string]string

func (m memKeyring) Get(s, u string) (string, error) {
	v, ok := m[s+"/"+u]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}
func (m memKeyring) Set(s, u, v string) error { m[s+"/"+u] = v; return nil }
func (m memKeyring) Delete(s, u string) error {
	if _, ok := m[s+"/"+u]; !ok {
		return keyring.ErrNotFound
	}
	delete(m, s+"/"+u)
	return nil
}

func TestTokenStore(t *testing.T) {
	old := kr
	kr = memKeyring{}
	defer func() { kr = old }()

	if tok, _, err := LoadToken(); tok != nil || err != nil {
		t.Fatalf("empty: %v %v", tok, err)
	}
	exp := time.Now().Add(time.Hour).Truncate(time.Second)
	if err := SaveToken(&oauth2.Token{AccessToken: "a1", RefreshToken: "r1", Expiry: exp}, "me@example.com"); err != nil {
		t.Fatal(err)
	}
	// 更新 access token 時，refresh token 與 email 要保留
	if err := UpdateToken(&oauth2.Token{AccessToken: "a2", Expiry: exp}); err != nil {
		t.Fatal(err)
	}
	tok, email, err := LoadToken()
	if err != nil || tok.AccessToken != "a2" || tok.RefreshToken != "r1" || email != "me@example.com" || !tok.Expiry.Equal(exp) {
		t.Fatalf("loaded %+v %q %v", tok, email, err)
	}
	if err := DeleteToken(); err != nil {
		t.Fatal(err)
	}
	if err := DeleteToken(); err != nil {
		t.Fatal("second delete should be no-op:", err)
	}
}

func TestParseClientSecretFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(s), 0o600)
		return p
	}
	c, err := ParseClientSecretFile(write("ok.json", `{"installed":{"client_id":"id.apps.googleusercontent.com","client_secret":"GOCSPX-x"}}`))
	if err != nil || c.ClientID != "id.apps.googleusercontent.com" || c.ClientSecret != "GOCSPX-x" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := ParseClientSecretFile(write("web.json", `{"web":{"client_id":"x"}}`)); err == nil || !strings.Contains(err.Error(), "桌面") {
		t.Fatalf("web client should be rejected: %v", err)
	}
}
