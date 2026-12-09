// =============================================================================
// config_test.go = 設定の読み方が壊れていないかを確かめる
//
//	★テストのファイルは「_test.go」で終わる名前にする。go test のときだけ読まれ、
//	  アプリ本体(go build)には入らない。
//	★Test で始まる関数が1つのテスト。t.Errorf / t.Fatalf を呼ぶと「失敗」になる。
//
// 動かし方: docker compose exec web go test ./...
// =============================================================================
package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// 表の形で「入れた値 → 期待する答え」を並べ、上から順に確かめる(Goの定番の書き方)。
func TestEnvBool(t *testing.T) {
	cases := []struct {
		value    string
		fallback bool
		want     bool
	}{
		{"", true, true},
		{"", false, false},
		{"true", false, true},
		{" TRUE ", false, true},
		{"1", false, true},
		{"yes", false, true},
		{"on", false, true},
		{"false", true, false},
		{"0", true, false},
		// ★書き間違いは false。SECURE_COOKIES=ture と打つと、true のつもりが外れる。
		{"ture", true, false},
	}
	for _, tc := range cases {
		// t.Setenv = このテストの間だけ環境変数を変える(終われば元に戻る)。
		t.Setenv("TEST_BOOL", tc.value)
		if got := envBool("TEST_BOOL", tc.fallback); got != tc.want {
			t.Errorf("envBool(%q, %v) = %v, want %v", tc.value, tc.fallback, got, tc.want)
		}
	}
}

func TestEnvList(t *testing.T) {
	cases := map[string][]string{
		"":                              nil,
		"   ":                           nil,
		"172.16.0.0/12":                 {"172.16.0.0/12"},
		" 10.0.0.0/8 , ,172.16.0.0/12 ": {"10.0.0.0/8", "172.16.0.0/12"},
	}
	for value, want := range cases {
		t.Setenv("TEST_LIST", value)
		if got := envList("TEST_LIST"); !reflect.DeepEqual(got, want) {
			t.Errorf("envList(%q) = %#v, want %#v", value, got, want)
		}
	}
}

func TestEnv_FallbackWhenEmpty(t *testing.T) {
	t.Setenv("TEST_ENV", "")
	if got := env("TEST_ENV", "fallback"); got != "fallback" {
		t.Fatalf("空のときは初期値のはず: %q", got)
	}

	t.Setenv("TEST_ENV", "value")
	if got := env("TEST_ENV", "fallback"); got != "value" {
		t.Fatalf("書いた値が使われるはず: %q", got)
	}
}

func TestIsProduction(t *testing.T) {
	if (&Config{Env: "development"}).IsProduction() {
		t.Error("development が本番と判定されました")
	}
	if !(&Config{Env: "production"}).IsProduction() {
		t.Error("production が本番と判定されません")
	}
}

// ★loc の %2F が崩れると、保存した時刻が9時間ずれる。
func TestDSN(t *testing.T) {
	c := &Config{DBUser: "u", DBPassword: "p", DBHost: "db", DBPort: "3306", DBName: "app"}

	want := "u:p@tcp(db:3306)/app?charset=utf8mb4&parseTime=true&loc=Asia%2FTokyo"
	if got := c.DSN(); got != want {
		t.Fatalf("DSN = %q, want %q", got, want)
	}
}

func TestIsDefaultSecretKey(t *testing.T) {
	cases := map[string]bool{
		"dev-secret-key-change-me":                   true,
		"please-change-this-to-a-long-random-string": true,
		"x9Qm2-long-random-value-from-token-urlsafe": false,
	}
	for key, want := range cases {
		if got := isDefaultSecretKey(key); got != want {
			t.Errorf("isDefaultSecretKey(%q) = %v, want %v", key, got, want)
		}
	}
}

// .env.example の見本を書き換えたのに、isDefaultSecretKey を直し忘れる事故を防ぐ。
// ★直し忘れると、見本のまま本番に出しても起動してしまう。
func TestIsDefaultSecretKey_KnowsEnvExample(t *testing.T) {
	// テストはパッケージのフォルダ(internal/config)で動くので、入口は2つ上。
	data, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatalf(".env.example を読めません: %v", err)
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "SECRET_KEY=")
		if !ok {
			continue
		}
		if !isDefaultSecretKey(strings.TrimSpace(value)) {
			t.Fatalf(".env.example の SECRET_KEY(%q)が isDefaultSecretKey にありません", value)
		}
		return
	}
	t.Fatal(".env.example に SECRET_KEY の行がありません")
}
