// =============================================================================
// loginlimit_test.go = ログインの締め出し(loginlimit.go)を確かめる
//
//	★DBを使う。箱の外で go test すると、このファイルのテストは飛ばされる。
//	  テスト用のDBの用意は internal/testdb。
//
// =============================================================================
package handlers

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"case_echo/internal/database"
	"case_echo/internal/models"
	"case_echo/internal/testdb"
)

// fail = 「照合の前に数える → 照合に失敗」の1回分。auth.go の loginSubmit と同じ順番。
func fail(t *testing.T, ip string) {
	t.Helper()
	if wait := startLoginAttempt(ip); wait != 0 {
		t.Fatalf("締め出し中なので照合まで進めません(あと %v)", wait)
	}
	recordLoginFailure(ip)
}

func TestLoginLimit_LocksOnFifthFailure(t *testing.T) {
	testdb.Open(t, "handlers")
	const ip = "203.0.113.10"

	for i := 1; i < maxLoginAttempts; i++ {
		fail(t, ip)
		if wait := loginLockRemaining(ip); wait != 0 {
			t.Fatalf("%d回目でもう締め出されています", i)
		}
		if got, want := remainingLoginAttempts(ip), maxLoginAttempts-i; got != want {
			t.Fatalf("%d回目: 残り回数 %d, want %d", i, got, want)
		}
	}

	fail(t, ip)

	wait := loginLockRemaining(ip)
	if wait <= 0 || wait > loginLockDuration {
		t.Fatalf("%d回目で締め出されるはず: あと %v", maxLoginAttempts, wait)
	}
	if startLoginAttempt(ip) == 0 {
		t.Fatal("締め出し中なのに、照合に進めてしまいます")
	}
}

func TestLoginLimit_IsPerIP(t *testing.T) {
	testdb.Open(t, "handlers")

	for range maxLoginAttempts {
		fail(t, "203.0.113.1")
	}

	if loginLockRemaining("203.0.113.2") != 0 {
		t.Fatal("別のIPまで締め出されています")
	}
}

// ★成功で失敗の回数を消すと、「他人のパスワードを4回試す → 自分のアカウントで
//
//	1回成功」を繰り返すだけで、何回でも試せてしまう。
func TestLoginLimit_SuccessDoesNotClearFailures(t *testing.T) {
	testdb.Open(t, "handlers")
	const ip = "203.0.113.20"

	for range maxLoginAttempts - 1 {
		fail(t, ip)
	}

	// 自分のアカウントで成功(数えた1回分だけが返される)。
	if wait := startLoginAttempt(ip); wait != 0 {
		t.Fatalf("まだ締め出されないはず: %v", wait)
	}
	cancelLoginAttempt(ip)

	fail(t, ip)

	if loginLockRemaining(ip) == 0 {
		t.Fatal("途中で1回成功しただけで、失敗の回数が消えています")
	}
}

// ★照合の後で数えると、同時にまとめて送られた分が全部「まだ0回」と判定されて通る。
func TestLoginLimit_ConcurrentAttemptsCannotExceedLimit(t *testing.T) {
	testdb.Open(t, "handlers")
	const ip = "203.0.113.30"
	const requests = 50

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			if startLoginAttempt(ip) == 0 {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()

	// ★「ちょうど5回」ではなく「5回を超えない」を確かめる。数えた直後に他の分が割り込むと、
	//   5回目以内の分まで締め出されることがある(通す回数が減る向きなので安全側)。
	if got := allowed.Load(); got > maxLoginAttempts {
		t.Fatalf("同時に%d回送ると %d回が照合まで進みました(%d回までのはず)",
			requests, got, maxLoginAttempts)
	}
	if loginLockRemaining(ip) == 0 {
		t.Fatal("上限を超えたのに締め出されていません")
	}
}

func TestLoginLimit_ExpiredLockIsCleared(t *testing.T) {
	testdb.Open(t, "handlers")
	const ip = "203.0.113.40"

	past := time.Now().Add(-time.Second)
	database.DB.Create(&models.LoginAttempt{
		IP: ip, Count: maxLoginAttempts, LastFailureAt: time.Now().Add(-time.Hour), LockedUntil: &past,
	})

	if loginLockRemaining(ip) != 0 {
		t.Fatal("期限の切れた締め出しが残っています")
	}
	if got := remainingLoginAttempts(ip); got != maxLoginAttempts {
		t.Fatalf("締め出しが明けたら数え直しのはず: 残り %d", got)
	}
}

// ★掃除しないと、IPを変えながら試された分だけ表が大きくなり続ける。
func TestLoginLimit_SweepDropsOldButKeepsLocked(t *testing.T) {
	testdb.Open(t, "handlers")

	old := time.Now().Add(-2 * loginAttemptWindow)
	future := time.Now().Add(time.Minute)
	database.DB.Create(&models.LoginAttempt{IP: "old", Count: 1, LastFailureAt: old})
	database.DB.Create(&models.LoginAttempt{
		IP: "locked", Count: maxLoginAttempts, LastFailureAt: old, LockedUntil: &future,
	})

	fail(t, "new") // 失敗を記録するときに掃除が走る

	if loginAttemptCount("old") != 0 {
		t.Error("古い記録が掃除されていません")
	}
	if loginLockRemaining("locked") == 0 {
		t.Error("締め出し中の記録まで消えています")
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
