# Architecture

Media BackupはLocal Web App Serverに登録する独立アプリであり、汎用ホストへアプリ固有ロジックを追加しない。

## 構成

- `cmd/media-backup`: `LOCAL_WEB_SOCKET`を要求するバックエンドエントリーポイント
- `internal/config`: `config.toml`の型、検証、原子的保存
- `internal/backup`: 6ジョブ、rclone引数、進捗解析、NASケースマップ
- `internal/process`: 外部コマンドとプロセスグループ停止
- `internal/runmanager`: 重複起動防止、並列実行、状態、ログ、履歴
- `internal/webapi`: HTTP/SSE APIとUnix socket
- `web`: CSP対応のHTML/CSS/JavaScript単一画面

バックエンドがrclone子プロセスを所有する。HTTPからPID、実行ファイル、任意引数は受け取らない。開始要求は定義済みのジョブIDと`dry-run`/`sync`の列挙値だけを受ける。

## 状態と再接続

アクティブ状態はバックエンドメモリにあり、SSEと`GET /api/status`で同じスナップショットを返す。ブラウザ切断は実行contextへ伝播しない。完了後は履歴を原子的に保存する。

Local Web App Serverが停止すると、同じプロセスグループにあるバックエンドとrcloneがSIGTERMを受ける。バックエンドは保持するcontextをキャンセルし、各rcloneへSIGINTを送り直して待機する。10秒で終了しないジョブだけをSIGKILLする。マニフェスト側の終了待機は30秒である。
