// =============================================================================
// middleware_test.go = 成りすまし対策(CSRF)・ブラウザのメモ・ログイン必須のドアを確かめる
//
//	DBは使わない。小さな受付(echo.New)を組み立て、偽のブラウザ(httptest)で叩く。
//	ログインからログアウトまで通しで確かめるのは internal/router/router_test.go。
//
// =============================================================================
package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
)

const testSecret = "test-secret-key-for-unit-tests-only"

// newTestEngine = 本番と同じ順番(セッション → CSRF)で仕掛けを付けた小さな受付。
func newTestEngine() *echo.Echo {
	e := echo.New()
	e.Use(Session(testSecret, false), CSRF(false))

	ok := func(c *echo.Context) error { return c.String(http.StatusOK, "ok") }
	secret := func(c *echo.Context) error { return c.String(http.StatusOK, "secret") }

	e.GET("/token", func(c *echo.Context) error { return c.String(http.StatusOK, CSRFToken(c)) })
	e.POST("/form", ok)
	e.POST("/api/thing", ok)

	e.GET("/mypage", secret, RequireLogin())
	e.GET("/api/me", secret, RequireLoginAPI())
	return e
}

// fetchToken = GET で整理券とメモ(Cookie)を受け取る。フォームの画面を開くのと同じ。
func fetchToken(t *testing.T, e *echo.Echo) (string, []*http.Cookie) {
	t.Helper()

	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/token", nil))
	if w.Code != http.StatusOK || w.Body.String() == "" {
		t.Fatalf("整理券を受け取れません: status %d", w.Code)
	}
	return w.Body.String(), w.Result().Cookies()
}

func send(e *echo.Echo, req *http.Request, cookies []*http.Cookie) *httptest.ResponseRecorder {
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func postForm(path string, values url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

// -----------------------------------------------------------------------------
// CSRF(csrf.go)
// -----------------------------------------------------------------------------

func TestCSRF_AcceptsFormToken(t *testing.T) {
	e := newTestEngine()
	token, cookies := fetchToken(t, e)

	w := send(e, postForm("/form", url.Values{"csrf_token": {token}}), cookies)

	if w.Code != http.StatusOK {
		t.Fatalf("正しい整理券のPOSTは通るはず: status %d", w.Code)
	}
}

func TestCSRF_AcceptsHeaderToken(t *testing.T) {
	e := newTestEngine()
	token, cookies := fetchToken(t, e)

	req := httptest.NewRequest(http.MethodPost, "/api/thing", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", token) // main.js の api.post() はこちらで送る
	w := send(e, req, cookies)

	if w.Code != http.StatusOK {
		t.Fatalf("ヘッダーの整理券でも通るはず: status %d", w.Code)
	}
}

func TestCSRF_Rejects(t *testing.T) {
	e := newTestEngine()
	token, cookies := fetchToken(t, e)
	_, otherCookies := fetchToken(t, e)

	cases := []struct {
		name    string
		token   string
		cookies []*http.Cookie
	}{
		{"整理券なし", "", cookies},
		{"違う整理券", token + "x", cookies},
		// 罠のサイトからの送信:整理券の値を知っていても、本人のメモが付いていない。
		{"メモ(Cookie)なし", token, nil},
		{"他人の整理券", token, otherCookies},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := send(e, postForm("/form", url.Values{"csrf_token": {tc.token}}), tc.cookies)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("400のはず: status %d", w.Code)
			}
		})
	}
}

func TestCSRF_APIRejectionIsJSON(t *testing.T) {
	e := newTestEngine()
	_, cookies := fetchToken(t, e)

	w := send(e, httptest.NewRequest(http.MethodPost, "/api/thing", strings.NewReader(`{}`)), cookies)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("APIへの拒否はJSONのはず(main.js が読めない): %q", ct)
	}
}

func TestCSRF_TokenIsRandomPerBrowser(t *testing.T) {
	e := newTestEngine()
	a, _ := fetchToken(t, e)
	b, _ := fetchToken(t, e)

	if a == b {
		t.Fatal("別のブラウザに同じ整理券が出ています")
	}
	if len(a) < 32 {
		t.Fatalf("整理券が短すぎます(推測されやすい): %d文字", len(a))
	}
}

func TestCSRF_CookieAttributes(t *testing.T) {
	e := echo.New()
	e.Use(Session(testSecret, true), CSRF(true))
	e.GET("/", func(c *echo.Context) error { return c.String(http.StatusOK, CSRFToken(c)) })

	w := send(e, httptest.NewRequest(http.MethodGet, "/", nil), nil)

	ck := findCookie(w, "hackapp_csrf")
	if ck == nil {
		t.Fatal("整理券のCookieが出ていません")
	}
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode {
		t.Errorf("HttpOnly/Secure/SameSite=Lax のはず: %+v", ck)
	}
}

// IsStaticPath の画像やCSSには、整理券の Cookie を出さない(余計な書き込みを省く)。
func TestCSRF_SkipsStaticFiles(t *testing.T) {
	e := newTestEngine()
	e.GET("/static/css/style.css", func(c *echo.Context) error { return c.String(http.StatusOK, "css") })

	w := send(e, httptest.NewRequest(http.MethodGet, "/static/css/style.css", nil), nil)

	if len(w.Result().Cookies()) != 0 {
		t.Fatalf("静的ファイルに Cookie が付いています: %v", w.Result().Cookies())
	}
}

// -----------------------------------------------------------------------------
// ブラウザのメモ(session.go)
// -----------------------------------------------------------------------------

func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, ck := range w.Result().Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

func TestSession_CookieAttributes(t *testing.T) {
	e := echo.New()
	e.Use(Session(testSecret, true))
	e.GET("/", func(c *echo.Context) error {
		Flash(c, "success", "hello")
		return c.NoContent(http.StatusOK)
	})

	w := send(e, httptest.NewRequest(http.MethodGet, "/", nil), nil)

	ck := findCookie(w, sessionName)
	if ck == nil {
		t.Fatal("メモ(Cookie)が出ていません")
	}
	if !ck.HttpOnly {
		t.Error("HttpOnly が無いと、JavaScriptからメモを盗まれる")
	}
	if !ck.Secure {
		t.Error("secure=true なのに Secure が付いていません")
	}
	if ck.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite が Lax ではありません: %v", ck.SameSite)
	}
	if got := time.Duration(ck.MaxAge) * time.Second; got != loginLifetime {
		t.Errorf("メモの期限 %v, want %v(ログインの控えの期限と揃える)", got, loginLifetime)
	}
}

// SECRET_KEY を知らない攻撃者が作ったメモ(別の鍵で署名)は読まれないこと。
func TestSession_RejectsCookieSignedWithAnotherKey(t *testing.T) {
	forger := echo.New()
	forger.Use(Session("attacker-guessed-key", false))
	forger.GET("/", func(c *echo.Context) error {
		if err := saveLoginToken(c, "stolen-token"); err != nil {
			return err
		}
		return c.NoContent(http.StatusOK)
	})
	forged := send(forger, httptest.NewRequest(http.MethodGet, "/", nil), nil)

	e := echo.New()
	e.Use(Session(testSecret, false))
	e.GET("/", func(c *echo.Context) error { return c.String(http.StatusOK, loginToken(c)) })

	w := send(e, httptest.NewRequest(http.MethodGet, "/", nil), forged.Result().Cookies())
	if w.Body.String() != "" {
		t.Fatalf("別の鍵で署名したメモが読まれました: %q", w.Body.String())
	}
}

func TestFlash_ShownOnlyOnce(t *testing.T) {
	e := echo.New()
	e.Use(Session(testSecret, false))
	e.GET("/set", func(c *echo.Context) error {
		Flash(c, "success", "保存しました")
		return c.NoContent(http.StatusOK)
	})
	e.GET("/take", func(c *echo.Context) error {
		var out []string
		for _, m := range TakeFlashes(c) {
			out = append(out, m.Category+":"+m.Message)
		}
		return c.String(http.StatusOK, strings.Join(out, ","))
	})

	set := send(e, httptest.NewRequest(http.MethodGet, "/set", nil), nil)
	first := send(e, httptest.NewRequest(http.MethodGet, "/take", nil), set.Result().Cookies())
	second := send(e, httptest.NewRequest(http.MethodGet, "/take", nil), first.Result().Cookies())

	if first.Body.String() != "success:保存しました" {
		t.Fatalf("1回目に表示されません: %q", first.Body.String())
	}
	if second.Body.String() != "" {
		t.Fatalf("2回目にも表示されています: %q", second.Body.String())
	}
}

// -----------------------------------------------------------------------------
// ログイン必須のドア(auth.go)
// -----------------------------------------------------------------------------

func TestRequireLogin_RedirectsAnonymousWithNext(t *testing.T) {
	e := newTestEngine()

	w := send(e, httptest.NewRequest(http.MethodGet, "/mypage?tab=1", nil), nil)

	if w.Code != http.StatusFound {
		t.Fatalf("未ログインはログイン画面へのはず: status %d", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/auth/login?next=%2Fmypage%3Ftab%3D1" {
		t.Fatalf("戻り先(next)が付いていません: %q", loc)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Fatal("未ログインなのに中身が返っています")
	}
}

func TestRequireLoginAPI_Returns401JSON(t *testing.T) {
	e := newTestEngine()

	w := send(e, httptest.NewRequest(http.MethodGet, "/api/me", nil), nil)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("APIは401のはず(リダイレクトするとJSが読めない): status %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Fatal("未ログインなのに中身が返っています")
	}
}
