// =============================================================================
// testdb.go = テストのときだけ使う、使い捨てのDBを用意する係
//
//	開発用のDB(hack_app)でテストすると、自分で入れたデータが消えたり、
//	残っているデータのせいで結果が変わったりする。そこで「hack_app_test_router」
//	のような別のDBを作り、テストのたびに中身を空にしてから使う。
//
//	★テスト(*_test.go)からしか呼ばない。アプリ本体には入らない。
//
// ▼ 使い方
//
//	func TestXxx(t *testing.T) {
//	    testdb.Open(t, "handlers") // ★パッケージごとに別の名前にする(下の Open を参照)
//	    ...database.DB がテスト用のDBを向いている...
//	}
//
// =============================================================================
package testdb

import (
	"sync"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"case_echo/internal/config"
	"case_echo/internal/database"
)

// Open = テスト用のDBを用意し、中身を空にして database.DB に入れる。
//
// name はDB名の末尾に付ける。★パッケージごとに変えること。
//
//	go test ./... はパッケージを同時に動かすので、同じDBを使うと
//	片方が空にした直後にもう片方が書き込み、結果がたまに狂う。
//
// DBに繋がらないとき(箱の外で go test したとき)は、DBを使うテストだけを飛ばす。
func Open(t testing.TB, name string) {
	t.Helper()

	cfg := config.Load()
	base := connect(t, cfg)

	testName := cfg.DBName + "_test_" + name
	err := base.Exec("CREATE DATABASE IF NOT EXISTS `" + testName + "` CHARACTER SET utf8mb4").Error
	closeDB(base)
	if err != nil {
		t.Fatalf("テスト用のDB %s を作れません: %v\n"+
			"DBを作る許可が無いときは、次の1行を1回だけ打ってください(データは消えません):\n"+
			"    docker compose exec db sh docker-entrypoint-initdb.d/01-allow-test-databases.sh",
			testName, err)
	}

	testCfg := *cfg
	testCfg.DBName = testName
	db := connect(t, &testCfg)
	t.Cleanup(func() { closeDB(db) })

	database.DB = db
	if err := database.Migrate(); err != nil {
		t.Fatalf("テスト用のDBに表を作れません: %v", err)
	}
	empty(t, db)
}

// unreachable = 一度繋がらなかったときの理由。2回目からは繋ぎに行かずにすぐ飛ばす。
//
// ★これが無いと、DBが無い場所ではテスト1つごとに数秒待たされる。
var (
	unreachableMu sync.Mutex
	unreachable   error
)

// connect = 1回だけ繋いでみる。繋がらなければ、そのテストを飛ばす。
//
// ★database.Connect は使わない。あちらは起動直後のDBを待つために
//
//	20秒ほどやり直すので、DBが無い場所ではテストがなかなか終わらない。
func connect(t testing.TB, cfg *config.Config) *gorm.DB {
	t.Helper()

	unreachableMu.Lock()
	defer unreachableMu.Unlock()

	if unreachable == nil {
		db, err := gorm.Open(mysql.Open(cfg.DSN()+"&timeout=3s"), &gorm.Config{
			// テストの出力にSQLが大量に流れて、肝心の失敗が埋もれるのを防ぐ。
			Logger: gormlogger.Discard,
		})
		if err == nil {
			return db
		}
		unreachable = err
	}

	t.Skipf("DBに繋がらないので、DBを使うテストを飛ばします(%v)\n"+
		"DBも含めて試すときは: docker compose exec web go test ./...", unreachable)
	return nil
}

// empty = 全部の表を空にする。前のテストのデータが残っていると結果が変わるため。
//
// ★表を名指しせずに全部消すので、自分で表を増やしてもここは直さなくてよい。
func empty(t testing.TB, db *gorm.DB) {
	t.Helper()

	// Connection = 同じ1本の回線で続けて実行する。
	// ★FOREIGN_KEY_CHECKS は回線ごとの設定なので、別の回線で消すと効かない。
	err := db.Connection(func(conn *gorm.DB) error {
		var tables []string
		if err := conn.Raw("SHOW TABLES").Scan(&tables).Error; err != nil {
			return err
		}

		// 紐付いた表(ユーザーとログインの控えなど)を、順番を気にせず消すため。
		if err := conn.Exec("SET FOREIGN_KEY_CHECKS = 0").Error; err != nil {
			return err
		}
		defer conn.Exec("SET FOREIGN_KEY_CHECKS = 1")

		for _, table := range tables {
			if err := conn.Exec("DELETE FROM `" + table + "`").Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("テスト用のDBを空にできません: %v", err)
	}
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
