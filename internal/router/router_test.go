// =============================================================================
// router_test.go = アプリ全体を組み立てて、ブラウザと同じ手順で通しで確かめる
//
//	router.New で本物と同じ受付を作り、テスト用のサーバーに載せて HTTP で叩く。
//	登録 → ログイン → ログアウト、締め出し、成りすまし対策が「つないだ状態で」
//	効いているかを見る。1つずつの部品の確認は各パッケージの _test.go にある。
//
//	★DBを使う。箱の外で go test すると、DBを使うテストは飛ばされる。
//
// =============================================================================
package router

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"case_echo/internal/config"
	"case_echo/internal/database"
	"case_echo/internal/models"
	"case_echo/internal/testdb"
)

// testConfig = テスト用の設定。.env は読まず、ここに書いた値だけで動かす。
func testConfig() *config.Config {
	return &config.Config{
		Env:           "development",
		SecretKey:     "test-secret-key-for-unit-tests-only",
		AuthEnabled:   true,
		SecureCookies: true,
		UploadDir:     "media",
	}
}

// newApp = テスト用のDBに繋いだアプリを、テスト用のサーバーで立てる。
func newApp(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()

	testdb.Open(t, "router")

	// ★画面の型紙(web/templates)は入口からの位置で書いてあるので、入口に移動する。
	//   テストはパッケージのフォルダ(internal/router)で動くため、2つ上が入口。
	t.Chdir("../..")

	r, err := New(cfg)
	if err != nil {
		t.Fatalf("アプリを組み立てられません: %v", err)
	}

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// browser = Cookie を覚えておく、偽のブラウザ。
type browser struct {
	t      *testing.T
	base   string
	client *http.Client
}

func newBrowser(t *testing.T, srv *httptest.Server) *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{
		t:    t,
		base: srv.URL,
		client: &http.Client{
			Jar: jar,
			// リダイレクトを追わない(302 と行き先をそのまま確かめるため)。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (b *browser) do(req *http.Request) (*http.Response, string) {
	b.t.Helper()

	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res, string(body)
}

func (b *browser) get(path string) (*http.Response, string) {
	b.t.Helper()
	req, err := http.NewRequest(http.MethodGet, b.base+path, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.do(req)
}

func (b *browser) post(path string, form url.Values) (*http.Response, string) {
	b.t.Helper()
	req, err := http.NewRequest(http.MethodPost, b.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.do(req)
}

var csrfInput = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// submit = 画面を開いて整理券を受け取り、それを付けてフォームを送る(人が操作するのと同じ順)。
func (b *browser) submit(pagePath, action string, form url.Values) (*http.Response, string) {
	b.t.Helper()

	_, html := b.get(pagePath)
	m := csrfInput.FindStringSubmatch(html)
	if m == nil {
		b.t.Fatalf("%s に整理券の入力欄がありません", pagePath)
	}
	form.Set("csrf_token", m[1])
	return b.post(action, form)
}

func (b *browser) register(username, password string) *http.Response {
	b.t.Helper()
	res, _ := b.submit("/auth/register", "/auth/register", url.Values{
		"username": {username}, "password": {password}, "password_confirm": {password},
	})
	return res
}

func (b *browser) login(username, password string) *http.Response {
	b.t.Helper()
	res, _ := b.submit("/auth/login", "/auth/login", url.Values{
		"username": {username}, "password": {password},
	})
	return res
}

func (b *browser) logout() {
	b.t.Helper()
	// ログイン中は型紙(base.html)のヘッダーにログアウトのフォームが出る。
	// ★ログイン画面はログイン中だとトップへ返されるので、型紙を使う404の画面から取る。
	if res, _ := b.submit("/no-such-page", "/auth/logout", url.Values{}); res.StatusCode != http.StatusFound {
		b.t.Fatalf("ログアウトできません: status %d", res.StatusCode)
	}
}

// loggedIn = ログイン中か。ログイン中にログイン画面を開くとトップへ返される仕様を使う。
func (b *browser) loggedIn() bool {
	b.t.Helper()
	res, _ := b.get("/auth/login")
	return res.StatusCode == http.StatusFound
}

func countUsers(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := database.DB.Model(&models.User{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// -----------------------------------------------------------------------------
// 基本の受け答え
// -----------------------------------------------------------------------------

func TestHealth(t *testing.T) {
	b := newBrowser(t, newApp(t, testConfig()))

	res, body := b.get("/health")

	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"ok"`) {
		t.Fatalf("status %d body %s", res.StatusCode, body)
	}
}

func TestNotFound_HTMLForPagesJSONForAPI(t *testing.T) {
	b := newBrowser(t, newApp(t, testConfig()))

	res, body := b.get("/no-such-page")
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, "Not Found") {
		t.Errorf("ページは404のエラー画面のはず: status %d", res.StatusCode)
	}

	res, _ = b.get("/api/no-such-api")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("APIの404はJSONのはず(main.js が読めない): %q", ct)
	}
}

// Echo は「URLはあるが操作が違う」(405)と「大きすぎる送信」(413)も
// エラー画面に集める(handlers/error.go)。
func TestEchoErrors_MethodNotAllowedAndTooLarge(t *testing.T) {
	srv := newApp(t, testConfig())
	b := newBrowser(t, srv)

	// 整理券は付けて送る(付けないと、先に成りすまし対策で400になる)。
	res, _ := b.submit("/auth/login", "/health", url.Values{})
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET専用のURLへのPOSTは405のはず: status %d", res.StatusCode)
	}

	big := strings.NewReader(strings.Repeat("a", maxBodySize+1))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/auth/login", big)
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := b.do(req); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("16MBを超える送信は413のはず: status %d", res.StatusCode)
	}
}

func TestPagesRender(t *testing.T) {
	b := newBrowser(t, newApp(t, testConfig()))

	// ★型紙の書き間違いはここで見つかる(起動はしても、開いた瞬間に500になる)。
	for _, path := range []string{"/", "/auth/login", "/auth/register"} {
		if res, _ := b.get(path); res.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status %d", path, res.StatusCode)
		}
	}
}

// -----------------------------------------------------------------------------
// 登録 → ログイン → ログアウト
// -----------------------------------------------------------------------------

func TestAuth_RegisterLoginLogout(t *testing.T) {
	b := newBrowser(t, newApp(t, testConfig()))

	if res := b.register("alice", "correct-horse"); res.Header.Get("Location") != "/" {
		t.Fatalf("登録後はトップへ: Location %q", res.Header.Get("Location"))
	}
	if !b.loggedIn() {
		t.Fatal("登録後はログイン済みのはず")
	}

	b.logout()
	if b.loggedIn() {
		t.Fatal("ログアウトできていません")
	}

	if res := b.login("alice", "correct-horse"); res.Header.Get("Location") != "/" {
		t.Fatalf("ログイン後はトップへ: Location %q", res.Header.Get("Location"))
	}
	if !b.loggedIn() {
		t.Fatal("ログインできていません")
	}
}

func TestRegister_RejectsInvalidInput(t *testing.T) {
	b := newBrowser(t, newApp(t, testConfig()))

	cases := map[string]url.Values{
		"パスワードが短い":  {"username": {"bob"}, "password": {"short"}, "password_confirm": {"short"}},
		"確認が一致しない":  {"username": {"bob"}, "password": {"password-1"}, "password_confirm": {"password-2"}},
		"ユーザー名が空":   {"username": {"  "}, "password": {"password-1"}, "password_confirm": {"password-1"}},
		"ユーザー名が長すぎ": {"username": {strings.Repeat("あ", 81)}, "password": {"password-1"}, "password_confirm": {"password-1"}},
	}
	for name, form := range cases {
		t.Run(name, func(t *testing.T) {
			if res, _ := b.submit("/auth/register", "/auth/register", form); res.StatusCode != http.StatusOK {
				t.Fatalf("入力画面に戻るはず: status %d", res.StatusCode)
			}
		})
	}
	if n := countUsers(t); n != 0 {
		t.Fatalf("間違った入力でユーザーが %d 人作られました", n)
	}
}

func TestRegister_RejectsDuplicateUsername(t *testing.T) {
	srv := newApp(t, testConfig())
	newBrowser(t, srv).register("alice", "correct-horse")

	b := newBrowser(t, srv)
	b.register("alice", "another-pass")

	if n := countUsers(t); n != 1 {
		t.Fatalf("同じ名前で2人目が作られました: %d 人", n)
	}
	if b.loggedIn() {
		t.Fatal("登録に失敗したのにログイン状態になっています")
	}
}

// ★控え(番号札)の仕組みが壊れると、ログアウト後も写したメモでそのまま入れてしまう。
func TestLogout_CopiedCookieNoLongerWorks(t *testing.T) {
	srv := newApp(t, testConfig())
	victim := newBrowser(t, srv)
	victim.register("alice", "correct-horse")

	// 共用PCなどで、ログイン中のメモを写された想定。
	u, _ := url.Parse(srv.URL)
	stolen := victim.client.Jar.Cookies(u)

	victim.logout()

	attacker := newBrowser(t, srv)
	attacker.client.Jar.SetCookies(u, stolen)
	if attacker.loggedIn() {
		t.Fatal("ログアウト後なのに、写したメモでログインできてしまいます")
	}
}

func TestLogin_WrongPasswordDoesNotTellWhichIsWrong(t *testing.T) {
	srv := newApp(t, testConfig())
	newBrowser(t, srv).register("alice", "correct-horse")

	_, wrongPass := newBrowser(t, srv).submit("/auth/login", "/auth/login",
		url.Values{"username": {"alice"}, "password": {"wrong"}})
	_, noUser := newBrowser(t, srv).submit("/auth/login", "/auth/login",
		url.Values{"username": {"nobody"}, "password": {"wrong"}})

	// ★「ユーザー名が違います」と出すと、どの名前が実在するかを教えてしまう。
	const msg = "ユーザー名またはパスワードが正しくありません。"
	if !strings.Contains(wrongPass, msg) || !strings.Contains(noUser, msg) {
		t.Fatal("パスワード違いと、ユーザーがいないときの文言が同じになっていません")
	}
}

// ★?next= をそのまま信じると、ログイン直後に偽サイトへ飛ばされる。
func TestLogin_NextOnlyAllowsOwnSite(t *testing.T) {
	srv := newApp(t, testConfig())
	newBrowser(t, srv).register("alice", "correct-horse")

	cases := map[string]string{
		"/mypage":              "/mypage",
		"https://evil.example": "/",
		"//evil.example":       "/",
	}
	for next, want := range cases {
		b := newBrowser(t, srv)
		res, _ := b.submit("/auth/login", "/auth/login", url.Values{
			"username": {"alice"}, "password": {"correct-horse"}, "next": {next},
		})
		if got := res.Header.Get("Location"); got != want {
			t.Errorf("next=%q: Location %q, want %q", next, got, want)
		}
	}
}

// -----------------------------------------------------------------------------
// 締め出しと成りすまし対策が、つないだ状態で効いているか
// -----------------------------------------------------------------------------

func TestLogin_LockedOutEvenWithCorrectPassword(t *testing.T) {
	srv := newApp(t, testConfig())
	newBrowser(t, srv).register("alice", "correct-horse")

	attacker := newBrowser(t, srv)
	login := func(password string) (*http.Response, string) {
		return attacker.submit("/auth/login", "/auth/login", url.Values{
			"username": {"alice"}, "password": {password},
		})
	}

	// 何回目に、どの知らせが出るか。★残り回数は2回以下になってから出す。
	steps := []struct {
		status int
		want   string
	}{
		{http.StatusOK, "ユーザー名またはパスワードが正しくありません。<"},
		{http.StatusOK, "ユーザー名またはパスワードが正しくありません。<"},
		{http.StatusOK, "(あと2回失敗すると、しばらくログインできなくなります)"},
		{http.StatusOK, "(あと1回失敗すると、しばらくログインできなくなります)"},
		{http.StatusTooManyRequests, "ログインの失敗が続いたため、一時的に制限しました。あと約15分お待ちください。"},
	}
	for i, step := range steps {
		res, html := login("wrong")
		if res.StatusCode != step.status {
			t.Fatalf("%d回目: status %d(%dのはず)", i+1, res.StatusCode, step.status)
		}
		if !strings.Contains(html, step.want) {
			t.Fatalf("%d回目: 「%s」が出ていません", i+1, step.want)
		}
	}

	// 同じアクセス元からは、正しいパスワードでも入れない(照合まで進ませない)。
	res, html := login("correct-horse")
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("締め出し中なのに照合まで進みました: status %d", res.StatusCode)
	}
	if want := "ログインの失敗が続いたため、一時的に制限しています。あと約15分お待ちください。"; !strings.Contains(html, want) {
		t.Fatalf("締め出し中の知らせ「%s」が出ていません", want)
	}
	if attacker.loggedIn() {
		t.Fatal("締め出し中なのにログインできてしまいます")
	}
}

func TestCSRF_LoginFormWithoutTokenIsRejected(t *testing.T) {
	srv := newApp(t, testConfig())
	newBrowser(t, srv).register("alice", "correct-horse")

	// 罠のサイトからの送信を想定:画面を開かずに、いきなり送る。
	b := newBrowser(t, srv)
	res, _ := b.post("/auth/login", url.Values{"username": {"alice"}, "password": {"correct-horse"}})

	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("整理券の無い送信は400のはず: status %d", res.StatusCode)
	}
	if b.loggedIn() {
		t.Fatal("整理券なしでログインできてしまいます")
	}
}

func TestAuthDisabled_RoutesAreNotRegistered(t *testing.T) {
	cfg := testConfig()
	cfg.AuthEnabled = false
	b := newBrowser(t, newApp(t, cfg))

	if res, _ := b.get("/auth/login"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("AUTH_ENABLED=false ならログイン画面は無いはず: status %d", res.StatusCode)
	}
}

// -----------------------------------------------------------------------------
// アクセス元IPの判定(締め出しの「IPごと」が詐称で外せないこと)
// -----------------------------------------------------------------------------

func TestRealIP_TrustedProxies(t *testing.T) {
	testdb.Open(t, "router")
	t.Chdir("../..")

	newEngine := func(trusted []string) *echo.Echo {
		cfg := testConfig()
		cfg.TrustedProxies = trusted
		e, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		e.GET("/__test/ip", func(c *echo.Context) error { return c.String(http.StatusOK, c.RealIP()) })
		return e
	}
	dev := newEngine(nil)
	prod := newEngine([]string{"172.16.0.0/12"}) // compose.prod.yml と同じ値

	cases := []struct {
		name       string
		engine     *echo.Echo
		remoteAddr string
		header     string
		value      string
		want       string
	}{
		// 本番:Nginx(172.x)が X-Forwarded-For を本当の相手で上書きして渡してくる。
		{"本番:Nginx経由なら本当の相手", prod, "172.18.0.5:40000", "X-Forwarded-For", "203.0.113.99", "203.0.113.99"},
		{"本番:Nginxを通らない直接のXFFは無視", prod, "203.0.113.50:40000", "X-Forwarded-For", "1.1.1.1", "203.0.113.50"},
		{"本番:X-Real-IP を名乗っても無視", prod, "203.0.113.50:40000", "X-Real-IP", "1.1.1.1", "203.0.113.50"},
		{"開発:誰も信用しない", dev, "172.18.0.5:40000", "X-Forwarded-For", "1.1.1.1", "172.18.0.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/__test/ip", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set(tc.header, tc.value)
			w := httptest.NewRecorder()
			tc.engine.ServeHTTP(w, req)

			if got := w.Body.String(); got != tc.want {
				t.Fatalf("RealIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIPExtractor_RejectsBadTrustedProxies(t *testing.T) {
	// ★書き間違いを黙って無視すると、本番で全員が同じIP(Nginx)に見え、
	//   1人の失敗で全員が締め出される。起動時に止めて気づかせる。
	if _, err := ipExtractor([]string{"172.16.0.0"}); err == nil {
		t.Fatal("範囲(/12 など)の無い TRUSTED_PROXIES を受け付けてしまいます")
	}
}
