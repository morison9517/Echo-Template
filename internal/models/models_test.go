// =============================================================================
// models_test.go = パスワードの扱いと、外に出してはいけない項目を確かめる
// =============================================================================
package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUser_PasswordIsHashed(t *testing.T) {
	u := &User{Username: "alice"}
	if err := u.SetPassword("correct horse"); err != nil {
		t.Fatal(err)
	}

	// ★生のパスワードがそのまま保存されていたら、DBが盗まれた時点で全員分が漏れる。
	if u.PasswordHash == "" || strings.Contains(u.PasswordHash, "correct horse") {
		t.Fatalf("パスワードが変換されずに入っています: %q", u.PasswordHash)
	}

	if !u.CheckPassword("correct horse") {
		t.Error("正しいパスワードが通りません")
	}
	for _, wrong := range []string{"", "correct", "Correct horse", "correct horse "} {
		if u.CheckPassword(wrong) {
			t.Errorf("違うパスワード %q が通りました", wrong)
		}
	}
}

// ★json:"-" を消すと、APIの返事にパスワードや番号札が混ざって画面まで流れる。
func TestJSON_DoesNotExposeSecrets(t *testing.T) {
	u := User{ID: 1, Username: "alice", PasswordHash: "secret-hash"}
	s := LoginSession{ID: 1, UserID: 1, Token: "secret-token", User: &u}

	for name, value := range map[string]any{"User": u, "LoginSession": s} {
		out, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "secret-") {
			t.Errorf("%s のJSONに秘密が入っています: %s", name, out)
		}
	}
}
