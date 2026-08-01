# Media Backup

Media Backupは、Mac上のローカルWeb UIから6本の`rclone sync`を監視・実行するアプリケーションです。ブラウザは開始操作、進捗、ログ、履歴、設定を表示し、rcloneはLocal Web App Serverが起動したGoバックエンド上でのみ動作します。

通常構成では次の6ジョブを並行実行します。

- Unknown Album → Backup / NAS / S3
- Music → Backup / NAS / S3

Musicだけ、Movie（Unknown Album）だけ、または両方を選べます。Dry runも正式な実行モードです。

## 重要な同期特性

すべての保存先は`rclone sync --size-only`による完全ミラーです。通常同期では、ソース側の削除・上書きが同期先へ伝播します。S3への転送・削除・一覧取得には利用料金が発生する場合があります。

既存の`.DS_Store`と`.tmp.driveupload/`除外を維持します。ローカルとS3のMusicはケース対応、NASのMusicはケース非対応として扱います。NASではケースだけが異なるアーティストを`Music/conflicts/`へ分離し、その他を`Music/mirror/`へ同期して`case-map.json`を保持します。

## 必要環境

- macOS
- Go 1.26系
- Node.js（Web資産のテストのみ）
- rclone 1.68系以降
- Google ChromeまたはMicrosoft Edge
- 同じ親ディレクトリの`local-web-app-server`リポジトリ

## 設定

```sh
mkdir -p "$HOME/Library/Application Support/media-backup"
cp config.toml.example "$HOME/Library/Application Support/media-backup/config.toml"
```

設定ファイルにはソース、保存先、rclone remote/path、S3 storage classだけを保存します。rclone認証情報はrclone自身の設定に置き、Media Backupの設定、APIレスポンス、ログ、Gitへ複製しません。

## インストールと起動

```sh
make
```

`make`はバックエンドとWeb資産を`~/Library/Application Support/LocalWebAppServer/apps/media-backup`へ登録し、Local Web App Serverを`0.0.0.0:8766`で再起動してブラウザを開きます。

ローカルURL:

```text
http://127.0.0.1:8766/apps/media-backup/
```

信頼済みLAN内のChrome/Edgeからは`http://<サーバーMacのLAN IP>:8766/apps/media-backup/`を使用します。TLSとHTTP認証はないため、インターネット公開やルーターのポート転送は行わないでください。ループバック限定にする場合は`make SERVER_LISTEN=127.0.0.1:8766`を使用します。

開発用ターゲット:

```sh
make build
make test
make check
make install
make doctor
make open
make stop
```

## 実行と停止

ページ表示や再読み込みだけでは同期を開始しません。カテゴリ単位または6ジョブ個別のトグルで対象を選択し、開始APIは選択したジョブIDと`dry-run`/`sync`のmode値を受けます。同時に実行できるrunは1回だけです。ブラウザを閉じても実行は継続し、再接続時に状態を復元します。

各ジョブカードまたはジョブ詳細から、そのジョブだけを停止できます。個別停止後もほかのジョブは継続し、全ジョブが終わるまでrun全体は実行中です。「全ジョブを停止」は実行中の全rcloneプロセスグループを対象にします。

停止対象にはSIGINTを送り、最大10秒待って終了しない場合だけSIGKILLへ移行します。停止までに反映された部分状態は同期先に残ります。次回実行は改めて完全ミラーを計算します。

Local Web App Server終了時はバックエンドも終了シグナルを受け、全rcloneジョブを同じ停止手順で終了してから停止します。子プロセスを意図的に孤児化しません。

## 保存場所

- 設定: `~/Library/Application Support/media-backup/config.toml`
- 履歴: `~/Library/Application Support/media-backup/history.json`
- ジョブログ: `~/Library/Logs/media-backup/runs/<run-id>/<job-id>.log`

履歴は直近50回について開始・終了時刻、実行モード、対象カテゴリ、各ジョブ結果、ログ参照を保持します。

## License

[MIT](LICENSE)
