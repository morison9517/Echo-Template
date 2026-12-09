// =============================================================================
// loginlimit.go = ログインを何度も失敗した相手を、しばらく締め出す仕掛け
//
//	パスワードは試し放題だといつか当たる(総当たり)。1回ずつは正しい手順なので、
//	パスワードの中身では防げない。「短い時間に何度も失敗している」回数で止める。
//
//	★公開するサイトのログイン画面は必ず機械に試される。
//	  公開した翌日のログに、知らないIPからの試行が並ぶ。
//
// ▼ 決めごと(下の定数で変えられる)
//
//	15分のうちに5回失敗すると、そのアクセス元は15分間ログインできない。
//	最後の失敗から15分経つと記録も消える。
//
// ▼ ★成功しても失敗の回数は消さない
//
//	消すと、攻撃者は自分で作ったアカウントを用意し、
//	「他人のパスワードを4回試す → 自分のアカウントで1回成功」を繰り返すだけで、
//	締め出されずに何回でも試せてしまう。
//
// ▼ ★照合の前に1回分を先に数える(startLoginAttempt)
//
//	パスワードの照合には少し時間がかかる。照合の後で数えると、
//	同時にまとめて送られた分は全部「まだ0回」と判定されて通ってしまう。
//	Go は届いた分を同時にさばくので、まとめて送れば何百回でも試せる。
//	先に数えておき、成功したらその1回分だけ返す(cancelLoginAttempt)。
//
// ▼ 記録の置き場所は models/loginattempt.go(DBの表)
//
//	★アプリの中の変数ではなくDBに置いてある。理由はそちらに書いてある。
//
// ▼ 消したいとき
//
//	このファイルと models/loginattempt.go を消し、database.go の Migrate() と
//	auth.go の loginSubmit から呼び出しを外す。
//
// =============================================================================
package handlers

import (
	"fmt"
	"log"
	"math"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"case_echo/internal/database"
	"case_echo/internal/models"
)

// ★ここを変えれば厳しさが変わる。
const (
	// ★3回まで下げると、打ち間違いで普通の利用者が締め出される。
	maxLoginAttempts = 5

	// ★長くしすぎないこと。総当たりは「1分間に何回試せるか」で成否が決まるので
	//   15分でも十分に割に合わなくなる。長いほど本人が戻れない時間が伸びるだけ。
	loginLockDuration = 15 * time.Minute

	// ★これが無いと、何日も前の1回の失敗が残り続け、
	//   久しぶりに来て4回間違えただけで締め出される。
	loginAttemptWindow = 15 * time.Minute
)

// loginLockRemaining = あと何分締め出されているか。0 なら締め出されていない。
func loginLockRemaining(ip string) time.Duration {
	var attempt models.LoginAttempt

	if err := database.DB.Where("ip = ?", ip).First(&attempt).Error; err != nil {
		// 記録が無い = 一度も失敗していない。
		// ★DBの異常もここに来るが、その場合も通す。DBが不調なときに
		//   全員がログインできなくなるほうが困るため。
		return 0
	}

	// ★まだ締め出していない(失敗を数えている途中)。
	//   ここを飛ばすと、数えている途中の記録まで下で消してしまい、
	//   回数が5に届かず締め出しが一度も働かなくなる。
	if attempt.LockedUntil == nil {
		return 0
	}

	remaining := time.Until(*attempt.LockedUntil)
	if remaining <= 0 {
		database.DB.Delete(&attempt)
		return 0
	}

	return remaining
}

// startLoginAttempt = 照合の前に1回分を数える。
// 締め出し中なら残り時間を返す(0 より大きければ照合してはいけない)。
func startLoginAttempt(ip string) time.Duration {
	if remaining := loginLockRemaining(ip); remaining > 0 {
		return remaining
	}

	if err := countLoginAttempt(ip); err != nil {
		// ★数えられなくてもログインは続けさせる(DBの不調を障害にしない)。
		log.Printf("[login] 試行回数を記録できませんでした: %v", err)
		return 0
	}

	// ★同時にまとめて送られて上限を超えた分は、照合させずにここで締め出す。
	if count := loginAttemptCount(ip); count > maxLoginAttempts {
		return lockLogin(ip, count)
	}

	return 0
}

// recordLoginFailure = 照合に失敗したときに呼ぶ。回数は startLoginAttempt で数え済み。
// 5回目で締め出す。
func recordLoginFailure(ip string) {
	sweepOldLoginAttempts()

	if count := loginAttemptCount(ip); count >= maxLoginAttempts {
		lockLogin(ip, count)
	}
}

// cancelLoginAttempt = ログイン成功時に呼ぶ。startLoginAttempt で数えた1回分だけを返す。
//
// ★記録ごと消してはいけない(理由はこのファイルの先頭)。
func cancelLoginAttempt(ip string) {
	database.DB.Model(&models.LoginAttempt{}).
		Where("ip = ? AND count > 0", ip).
		Update("count", gorm.Expr("count - 1"))
}

// countLoginAttempt = 回数を1増やす。記録が無ければ1回目として作る。
//
// ★「読んで、+1して、書く」をGoで書かない。Count++ と書くと、同時に来た2回が
//
//	両方「今は2回」と読み、両方が3と書いて1回分が消える。DBに足し算させる。
//
// ★「無ければ作る、あれば+1」を1つの命令(ON DUPLICATE KEY UPDATE)にしない。
//
//	MySQL は同じIPで同時に何十回も来ると、この命令どうしでデッドロックを起こして失敗する。
//	失敗した分は数えられず、上限を超えて照合まで進んでしまう。
//	「+1 → 無ければ作る → 作れなければ(先を越されたので)もう一度+1」の順なら起きない。
func countLoginAttempt(ip string) error {
	now := time.Now()

	var err error
	for range 3 {
		result := database.DB.Model(&models.LoginAttempt{}).
			Where("ip = ?", ip).
			Updates(map[string]any{"count": gorm.Expr("count + 1"), "last_failure_at": now})
		if err = result.Error; err == nil && result.RowsAffected > 0 {
			return nil
		}
		if err != nil {
			continue
		}

		// DoNothing = 同じIPの記録が先にできていたら、何もしない(エラーにしない)。
		result = database.DB.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&models.LoginAttempt{IP: ip, Count: 1, LastFailureAt: now})
		if err = result.Error; err == nil && result.RowsAffected > 0 {
			return nil
		}
	}
	return err
}

// lockLogin = 締め出す。もう締め出し中なら、その時刻は変えない。
func lockLogin(ip string, count int) time.Duration {
	// ★Truncate で秒未満を切り捨てる。
	//   DBの時刻の列は秒までしか持てず、秒未満は四捨五入される。
	//   切り上がると残り時間が15分を超え、画面に「あと約16分」と出る。
	until := time.Now().Add(loginLockDuration).Truncate(time.Second)

	result := database.DB.Model(&models.LoginAttempt{}).
		Where("ip = ? AND locked_until IS NULL", ip).
		Update("locked_until", until)

	if result.RowsAffected > 0 {
		// ★締め出したことはログに残す。これが無いと「ログインできない」と
		//   言われたときに、締め出したのか設定が壊れたのか切り分けられない。
		log.Printf("[login] %s を %v 締め出しました(%d回失敗)",
			ip, loginLockDuration, count)
	}

	if remaining := loginLockRemaining(ip); remaining > 0 {
		return remaining
	}
	return loginLockDuration
}

// loginAttemptCount = 今の回数。記録が無ければ 0。
func loginAttemptCount(ip string) int {
	var attempt models.LoginAttempt

	if err := database.DB.Where("ip = ?", ip).First(&attempt).Error; err != nil {
		return 0
	}
	return attempt.Count
}

// remainingLoginAttempts = あと何回間違えたら締め出されるか。画面表示用。
//
// ★回数を教えてよい。機械は表示されなくても総当たりを続けるので隠しても
//
//	効果が無く、普通の利用者には「次で締め出される」と分かるほうが親切。
func remainingLoginAttempts(ip string) int {
	remaining := maxLoginAttempts - loginAttemptCount(ip)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// sweepOldLoginAttempts = 古くなった記録を捨てる。
//
// ★捨てないと、IPを変えながら試された分だけ表が際限なく大きくなる。
//
//	締め出し中のものは明けるまで残す。
func sweepOldLoginAttempts() {
	cutoff := time.Now().Add(-loginAttemptWindow)

	database.DB.
		Where("last_failure_at < ?", cutoff).
		Where("locked_until IS NULL OR locked_until < ?", time.Now()).
		Delete(&models.LoginAttempt{})
}

// minutesToWait = 残り時間を「あと約◯分」に直す。
//
// ★切り上げること。切り捨てると残り30秒で「あと約0分」と出て、
//
//	待っても入れないので壊れているように見える。必ず1分以上を返す。
func minutesToWait(remaining time.Duration) int {
	minutes := int(math.Ceil(remaining.Minutes()))
	if minutes < 1 {
		return 1
	}
	return minutes
}

// ★締め出しの知らせは、ここに1か所だけ書く。文言を変えるときは、この2つを直すだけでよい。

// lockoutMessage = 締め出し中に来た人へ出す知らせ。
func lockoutMessage(remaining time.Duration) string {
	return fmt.Sprintf(
		"ログインの失敗が続いたため、一時的に制限しています。あと約%d分お待ちください。",
		minutesToWait(remaining))
}

// lockedNowMessage = 今の失敗でちょうど締め出しに達した人へ出す知らせ。
//
// ★これが無いと、5回目は普通の「違います」だけが出て、次にもう一度押したときに
//
//	初めて締め出しを知ることになる。利用者からは「急に入れなくなった」としか見えない。
func lockedNowMessage(remaining time.Duration) string {
	return fmt.Sprintf(
		"ログインの失敗が続いたため、一時的に制限しました。あと約%d分お待ちください。",
		minutesToWait(remaining))
}
