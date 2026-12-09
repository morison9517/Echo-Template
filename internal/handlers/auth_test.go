// =============================================================================
// auth_test.go = ログイン後の戻り先と、待ち時間の表示を確かめる(DBは使わない)
//
//	ログイン・登録を実際に通す確認は internal/router/router_test.go にある。
//
// =============================================================================
package handlers

import (
	"testing"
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
