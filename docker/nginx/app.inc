# =============================================================================
# app.inc = HTTP版・HTTPS版の両方から読み込む「中身」の設定
#
#   このフォルダには設定が2枚ある(prod.conf / prod-https.conf)。
#   中身は両方で同じなので、この1枚に書いて両方から読み込んでいる。
#   ★中身を直すときは常にここ1か所。2枚に同じことを書くと、
#     片方だけ直して「HTTPSにした途端に画像が出ない」になる。
# =============================================================================

# アップロードの上限。超えると Nginx が 413 で弾く。
# ★router.go の maxBodySize と同じ値にしておくこと。
client_max_body_size 16M;

# --- 圧縮 ---
# CSS・JS・HTMLは文字の塊なので、送る前に圧縮すると 1/4〜1/5 になる。
# ★画像(jpg/png/ico)は既に圧縮済みなので対象にしない。svg は中身が文字なので入れる。
gzip on;
gzip_min_length 1024;
gzip_comp_level 6;

# ★text/html は書かなくても常に対象。書くと重複警告が出る。
gzip_types
    text/css
    text/plain
    application/javascript
    application/json
    image/svg+xml;

gzip_vary on;

# --- セキュリティ用のヘッダー(すべての返事に付ける) ---
# X-Frame-Options        … 他のサイトがこのサイトを iframe で埋め込めないようにする(クリックジャッキング対策)
# X-Content-Type-Options … ブラウザに中身の種類を推測させない(画像のふりをしたスクリプトを動かさない)
# Referrer-Policy        … 他のサイトへ移るとき、URL のパスやクエリ文字列を渡さない
add_header X-Frame-Options "SAMEORIGIN" always;
add_header X-Content-Type-Options "nosniff" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
# Content-Security-Policy … 読み込んでよい場所を「このサイトだけ」に絞る。
#   万一ページにスクリプトを埋め込まれても、ブラウザが動かさない(XSS の被害を止める最後の壁)。
#   ★HTML に <script>…</script> や style="…"、onclick="…" を直接書くと、本番では動かない。
#     JS は web/static/js/ のファイルに、見た目は web/static/css/ の CSS に書く。
#     開発中(Nginx が居ない)は効かないので、本番で初めて気づく。ブラウザの開発者ツールの
#     Console に「Content Security Policy」と出ていたら、これが止めている。
#   ★外部のサービス(Google Fonts・地図・解析など)を使うときは、その住所を足す。例:
#     style-src 'self' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com;
add_header Content-Security-Policy "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'" always;

# --- CSS / JS / 画像(自分たちが用意したファイル) ---
location /static/ {
    alias /var/www/static/;
    expires 30d;
    access_log off;
}

# --- 利用者が上げたファイル ---
# ★こちらは箱の外の保管庫にあるので、箱を作り直しても消えない。
location /media/ {
    alias /var/www/media/;
    # ★利用者が上げた HTML や SVG を直接開かれても、中のスクリプトを動かさない(sandbox)。
    #   location の中で add_header を書くと上の3つが引き継がれないので、ここにも並べている。
    add_header X-Frame-Options "SAMEORIGIN" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Content-Security-Policy "sandbox" always;
    expires 30d;
    access_log off;
}

# --- それ以外は全部 Echo に渡す ---
location / {
    # "web" は compose.prod.yml のサービス名。Dockerが住所に変換する。
    proxy_pass http://web:1323;

    # ★この4行が無いと、Echo から見た相手が全部 Nginx になる。
    #   Echo側でも .env の TRUSTED_PROXIES が必要(詐称を防ぐため)。両方要る。
    # ★X-Forwarded-For は後ろに足す($proxy_add_x_forwarded_for)のではなく、Nginx が見た相手で上書きする。
    #   足す形だと、利用者が自分で書いて送った偽のIPが前に残り、アプリの読み方によってはそれを信じてしまう。
    #   ロードバランサーの後ろに置くときは docs/DEPLOY.md の「4. HTTPSにする」を参照(2か所の書き換えが要る)。
    proxy_set_header Host              $host;
    proxy_set_header X-Real-IP         $remote_addr;
    proxy_set_header X-Forwarded-For   $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;

    proxy_read_timeout 120s;
}
