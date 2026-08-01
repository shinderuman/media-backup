# Web API

すべてのレスポンスは機密情報を含まない。設定APIはrclone remote/pathを扱うが、rclone認証情報やrclone設定内容を返さない。

## Routes

- `GET /api/status`: 現在のrun、常に6件のジョブ状態、直近50件の履歴
- `GET /api/events`: `snapshot`イベントを送るSSE。接続直後と状態変更時、実行中は1秒ごとに送る
- `POST /api/runs`: `{"jobs":["unknown-backup","music-nas"],"mode":"dry-run"}`または`mode:"sync"`。1件以上の定義済みジョブIDを受ける
- `POST /api/runs/stop`: 実行中の全ジョブを停止し、終了まで待つ
- `POST /api/runs/{run}/jobs/{job}/stop`: 指定した実行中ジョブだけを停止し、そのジョブの終了まで待つ
- `GET /api/runs/{run}/jobs/{job}/log`: 既知run/jobのログ。パスは受け取らない
- `GET /api/settings`: 安全な設定項目を返す
- `PUT /api/settings`: 安全な設定項目を検証して原子的に保存する。実行中は拒否する

開始済みのrunがある場合は`409 Conflict`を返す。JSONは未知フィールド、複数値、1 MiBを超えるbodyを拒否する。
