#!/bin/sh
# =============================================================================
# テスト用のDBを作ってよい、という許可をアプリ用ユーザーに出す
#
#   テストは開発用のDBを汚さないよう、「<DB名>_test_router」のような別のDBを自分で作って使う。
#   アプリ用ユーザーは普段、自分のDB1つしか触れないので、その名前の範囲だけ許可を足す。
#
#   ★DBを初めて作るときに1回だけ自動で動く。DBのデータがもうある場合は動かないので、
#     次の1行を1回だけ打つ(データは消えない。docs/SETUP.md の「テストを動かす」):
#         docker compose exec db sh docker-entrypoint-initdb.d/01-allow-test-databases.sh
# =============================================================================

mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
GRANT ALL PRIVILEGES ON \`${MYSQL_DATABASE}_test%\`.* TO '${MYSQL_USER}'@'%';
FLUSH PRIVILEGES;
SQL

echo "[db] テスト用DB(${MYSQL_DATABASE}_test...)を作る許可を ${MYSQL_USER} に出しました"
