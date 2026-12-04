// =============================================================================
// loginsession.go = ログアウトしたら、古いメモでは入れなくする仕掛け
//
// ▼ なぜ必要か
//
//	ログイン状態はブラウザのメモ(Cookie)に書いて預けている(session.go)。
//	メモには割り印があるので書き換えはできないが、丸ごと写すことはできる。
//	「あなたは3番の人」とだけ書いたメモだと、ログアウトしても写しは有効なまま。
//	共用PCや盗まれたメモで、ログアウト後もその人として入れてしまう。
//
// ▼ 仕組み(クロークの番号札と同じ)
//
//	ログインするたびに推測できない番号札を作り、控えをDBに残す(models/loginsession.go)。
//	メモには札だけを書く。毎回「控えがあるか」を確かめ、ログアウトでは控えを捨てる。
//	札を写されていても、控えが無いので通らない。
//
//	★控えはブラウザ1つにつき1枚。スマホでログアウトしても、PCのログインはそのまま続く。
//
// =============================================================================
package middleware

import (
	"crypto/rand"
	"time"

	"github.com/labstack/echo/v5"

	"case_echo/internal/database"
	"case_echo/internal/models"
)

// loginLifetime = ログインが続く期間。過ぎたらログインし直し。
//
// ★メモの期限(session.go の MaxAge)もこの値から作っている。
//
//	メモの期限は利用者の手元で延ばせるので、控えの側でも期限を確かめる。
const loginLifetime = 7 * 24 * time.Hour

// Login = 番号札を作って控えをDBに残し、札をメモに書き込む。
//
// ★エラーを無視しないこと。控えを作れていないのに「ログインしました」と出すと、
//
//	次のページで未ログインに戻り、利用者からは原因が分からない。
func Login(c *echo.Context, userID uint) error {
	sweepExpiredLoginSessions()

	// ★crypto/rand を使うこと。math/rand は予測できてしまうので札には使えない。
	token := rand.Text()

	session := models.LoginSession{UserID: userID, Token: token}
	if err := database.DB.Create(&session).Error; err != nil {
		return err
	}

	return saveLoginToken(c, token)
}

// Logout = 控えを捨ててから、メモを丸ごと捨てる。
//
// ★控えを先に捨てる。メモを先に消すと、どの控えを捨てるか分からなくなる。
func Logout(c *echo.Context) error {
	if token := loginToken(c); token != "" {
		database.DB.Where("token = ?", token).Delete(&models.LoginSession{})
	}

	return clearSession(c)
}

// findLoginUser = メモの番号札から持ち主を探す。控えが無い・期限切れなら nil。
func findLoginUser(token string) *models.User {
	var session models.LoginSession

	// Preload("User") = 控えと一緒に、持ち主のユーザーもDBから取ってくる。
	err := database.DB.Preload("User").
		Where("token = ? AND created_at > ?", token, time.Now().Add(-loginLifetime)).
		First(&session).Error
	if err != nil {
		return nil
	}

	return session.User
}

// sweepExpiredLoginSessions = 期限切れの控えを捨てる。
//
// ★ログアウトせずに閉じたブラウザの分は残り続けるので、ログインのたびに掃除する。
func sweepExpiredLoginSessions() {
	database.DB.Where("created_at < ?", time.Now().Add(-loginLifetime)).
		Delete(&models.LoginSession{})
}
