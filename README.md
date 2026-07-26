# media-backup

`media-backup` は、個人メディアの6本の `rclone sync` を tmux から一度に実行するための小さなGoプログラムです。

```bash
make build
media-backup                  # Music と Movie の両方
media-backup --dry-run
media-backup -c               # 現在の tmux ウィンドウを使う
media-backup --music          # Music だけ（短縮形 -m）
media-backup --movie          # Movie だけ（短縮形 -v）
```

通常実行では次を同時に開始します。

- Unknown Album -> Backup / NAS / S3 (`unknown-album`)
- Music -> Backup / NAS / S3 (`private-music-archive`)

`-c` (`--current-window`) は、tmuxの現在のウィンドウが1ペインだけのとき、そのウィンドウをバックアップ表示として使います。指定しなければ、従来どおり新しい `media-backup` ウィンドウを作成します。

`--music` と `--movie`（短縮形 `-m` / `-v`）で同期するカテゴリを絞ります。どちらも指定しないか両方指定すると両カテゴリを実行し、どちらか一方だけ指定するとそのカテゴリだけを実行します（Music は `music-*`、Movie は `unknown-*` の3ジョブ）。

`make build` は `~/.local/bin/media-backup` を作成します。`~/.local/bin` が `PATH` に入っていない場合は、フルパスで実行してください。

## Setup

```bash
mkdir -p "$HOME/Library/Application Support/media-backup"
cp config.toml.example "$HOME/Library/Application Support/media-backup/config.toml"
```

`config.toml` はGit管理しません。rcloneの認証情報もこのリポジトリへ保存しません。

tmux内では、既定で7ペインのダッシュボードを作ります。上部は `htop`（未導入時は `top`）、下部は6本の同期ジョブです。`--music` または `--movie` でカテゴリを絞るとジョブは3本になり、ペイン数は4（モニタ1 + ジョブ3）になります。tmux外では専用セッションを作成して接続します。

MusicのローカルディスクとS3では `--local-case-sensitive` を使います。NASのMusicはケース非対応のため、ケースだけが異なるアーティストディレクトリを `conflicts/` へ分離し、対応表を `case-map.json` に保存します。その他のMusicデータは `mirror/` に通常同期します。

## License

[MIT](LICENSE)
