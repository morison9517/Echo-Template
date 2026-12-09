// =============================================================================
// auth_test.go = ログイン後の戻り先と、待ち時間の表示を確かめる(DBは使わない)
//
//	ログイン・登録を実際に通す確認は internal/router/router_test.go にある。
//
// =============================================================================
package handlers

import (
	"testing"
	"time"
)

// ★ここが壊れると、?next=https://偽サイト というリンクを配られ、
//
//	ログイン直後に偽サイトへ飛ばされる(オープンリダイレクト)。
func TestSafeRedirect(t *testing.T) {
	cases := map[string]string{
		"":                       "/",
		"/":                      "/",
		"/mypage":                "/mypage",
		"/mypage?tab=1":          "/mypage?tab=1",
		"https://evil.example":   "/",
		"http://evil.example/x":  "/",
		"//evil.example":         "/",
		`/\evil.example`:         "/",
		`\\evil.example`:         "/",
		"javascript:alert(1)":    "/",
		"mypage":                 "/",
		"https:/evil.example":    "/",
		"/%2F%2Fevil.example":    "/%2F%2Fevil.example", // 自サイト内のパスとして扱われるので安全
		"http://localhost/admin": "/",
	}
	for target, want := range cases {
		if got := safeRedirect(target); got != want {
			t.Errorf("safeRedirect(%q) = %q, want %q", target, got, want)
		}
	}
}

// ★切り捨てると残り30秒で「あと約0分」と出て、壊れているように見える。
func TestMinutesToWait(t *testing.T) {
	cases := map[time.Duration]int{
		0:                               1,
		30 * time.Second:                1,
		time.Minute:                     1,
		time.Minute + time.Second:       2,
		14*time.Minute + 59*time.Second: 15,
		15 * time.Minute:                15,
	}
	for remaining, want := range cases {
		if got := minutesToWait(remaining); got != want {
			t.Errorf("minutesToWait(%v) = %d, want %d", remaining, got, want)
		}
	}
}
