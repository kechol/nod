# nod

[English](README.md)

nod は [Claude Code](https://claude.com/claude-code) の PermissionRequest hook です。どうせ許可するはずの確認画面に、**あなたがすでに判断した範囲の中でだけ**、代わりに答えます。

扱うのは、`permissions.allow` と Auto Mode を通り抜けてあなたに届く確認だけです。コマンドごとに、あなたの過去の判断から育てた規則（カード）を持ちます。呼び出しがカードにはっきり合うときだけ、判定役の LLM が許可します。それ以外は、エラーのときも含めて、いつもの確認画面がそのまま出ます。

- 対象は Claude Code だけで、macOS と Linux で動く 1 つの Go のバイナリです。
- セキュリティの境界ではありません。nod が壊れたときに起こる最悪のことは、確認画面が出ることです。

## 仕組み

1. **記録する**：あなたに届いた確認と、その答え（許可・拒否・理由つきの拒否）を記録します。
2. **学ぶ**：`nod review` が、答えをもとに、コマンドのキー（`git push`、`gh pr create`、`WebFetch:example.com` など）ごとのカードの変更案を作ります。allow の規則は、あなたが許可したものを説明できる、いちばん狭い言い方にとどめます。
3. **レビューする**：続けて、変更案を根拠の例と一緒に見せます。allow を広げる変更は、あなたが承認するまで反映されません。
4. **判定する**：allow の規則を持つカードのコマンドで確認が出ると、小さなモデルが、呼び出しをカード・あなたの最近の発言・カードの例と照らし合わせます。そのうえで、許可するか、確認画面を出すかを決めます。

いくつかの部分からなるコマンド（`git add . && git commit -m … && git push`）は単位に分け、すべての単位が許可されたときだけ許可します。決まった形で判断するハードルールが最初に動き、当てはまれば必ず確認画面を出します。ハードルールの例は、`sudo`、シェルへのパイプ、`eval`、プロジェクトの外での再帰的な `rm`、`main` への force push、`~/.ssh` や `~/.claude` に触れる引数などです。カードや判定役がハードルールを覆すことはできません。

## 必要なもの

- Claude Code
- 判定と学習のために、次のどちらか
  - `backend: claude`（既定）：`PATH` 上に `claude` コマンドがあり、あなた自身の Claude のプランでログインしていること。nod は `claude -p` を、ツール・MCP サーバー・設定・CLAUDE.md・hook を切った状態で動かします。プランの認証情報を nod が読んだり保存したりすることはありません。
  - `backend: api`：Claude Code が hook を動かす環境に、Anthropic の API キーが `NOD_ANTHROPIC_API_KEY`（または `ANTHROPIC_API_KEY`）として入っていること。

`record` モードはモデルを呼ばないので、どちらも要りません。

## インストール

Homebrew の場合：

```sh
brew install --cask kechol/tap/nod
```

Go の場合：

```sh
go install github.com/kechol/nod/cmd/nod@latest
```

または、[リリース](https://github.com/kechol/nod/releases)から自分の環境のアーカイブをダウンロードし、`checksums.txt` と照らし合わせてください。

## 設定

```sh
nod init
```

`~/.claude/nod/` を作り、`record` モードの `config.yaml` を置いて、`~/.claude/settings.json` に足す設定を表示します。nod が Claude Code の設定を書き換えることはないので、次の 2 つは自分で足してください。

- `hooks`：PermissionRequest・PostToolUse・PostToolUseFailure・Stop・SessionEnd の 5 つに、`nod hook` を動かす設定を足す。
- `permissions.deny`：`Edit(~/.claude/nod/**)`、`Write(~/.claude/nod/**)`、`Read(~/.claude/nod/**)` を足す。**必ず足してください。** ないと、nod が判定する相手のエージェントが、自分のカードを書き換えられてしまいます。

hook は、設定を変えた後に始めた Claude Code のセッションから有効になります。

## 3 つのモードで段階的に使う

`~/.claude/nod/config.yaml` の `mode` で切り替えます。

| mode | nod がすること |
|---|---|
| `record`（既定） | 確認とあなたの答えを記録する。確認に答えることはなく、モデルも呼ばない |
| `shadow` | 判定役にも聞いて、どう答えたはずかを記録する。確認画面はすべてそのまま出す |
| `enforce` | 判定役が許可した呼び出しを許可する。それ以外はいつもどおり確認画面を出す |

`record` で始め、`nod review` でカードを作り、`shadow` で判定役を確かめてから `enforce` に切り替えます。各段階の進め方は[利用者の手引き](docs/manual.ja.md)にあります。

Claude Code の permission mode が `plan` のときは、nod は必ず確認画面を出します。

## コマンド

`nod init`、`nod log`、`nod stats`、`nod explain`、`nod review`、`nod card edit`、`nod gc`、`nod version` があります。引数と出力は[コマンドリファレンス](docs/commands.md)（英語）にあります。

## 安全の考え方と限界

- **カードのないキーは必ず確認画面を出す。** 判定役が一般的な知識だけでコマンドを許可することはない。
- **判定役が返せるのは、許可するか、確認画面を出すかだけ。** 最悪の誤りでも、カードがすでに認めている範囲の中での許可にとどまる。nod は、許可のたびにカードの allow の規則を実際に指しているかを確かめる。
- **ハードルールが最初に動く。** ハードルールは Go のコードで、カード・学習・判定役からは変えられない。
- **広げるにはあなたの承認が要る。** 学習は案を出すだけで、allow の規則はあなたが承認したときに変わる。理由つきの拒否と、`nod review` で flag を付けた許可は、カードをすぐに狭める。
- **モデルに渡すのは、コマンド・それを実行する場所（ディレクトリ・プロジェクトのルート・ブランチ）・nod がパス・プログラム・オプション・環境変数の名前について調べた事実・あなた自身の最近の発言・カードだけ。** ツールの出力・ファイルの中身・アシスタントの発言は送らないので、それらを通したプロンプトインジェクションは起きにくい。あなた自身が貼り付けた文章に隠れた指示は、モデルに届きうる。
- **失敗したら確認画面に戻る。** エラー、タイムアウト、解析できないコマンド、使えない backend は、どれもいつもの確認画面のままにする。
- **自分自身の書き換えへの備え。** `~/.claude` に触れるコマンドは必ず確認画面を出す。上の `permissions.deny` で、ファイル操作のツールを nod のデータから遠ざける。カードや `config.yaml` が nod の外で変わったときは、`nod stats` と `nod review` が警告する。

限界：

- nod はサンドボックスではない。決して起きてはいけないことには、`permissions.deny`、サンドボックス、管理者向けの設定を使う。
- allow の文言が広すぎるカードは、広すぎる許可につながる。変更案は読んでから承認する。
- nod のシェルの解析（mvdan/sh）は、あなたのシェルと違う読み方をすることがある。`if` や `for` など、nod が対応していない構文は必ず確認画面を出す。
- 判定するのは Bash・WebFetch・MCP のツールだけ。Edit や Write などのファイル操作のツールは、Claude Code 自身の確認に任せる。
- Esc と、理由のない「No」は記録の上で同じに見えるので、どちらも理由なしの拒否として記録する。

## データとプライバシー

すべて `~/.claude/nod/` に置きます。中身は `config.yaml`、`cards/`、`proposals/`、月ごとのイベントの記録 `events/`、`pending/`、`state.json`、`errors.log` です。ファイルは権限 0600 で作ります。

イベントには、コマンドの全文と、最近の発言の短い抜粋が入ります。保存期間は `retention_days`（既定は 180 日、`0` なら消さない）です。`nod gc` を実行したときと、セッションの終わりに、月単位で消します。`context.user_messages: 0` にすると、発言を保存も送信もしなくなります。

`backend: claude` では、判定と学習のために、コマンド・それを実行する場所・カード・最近の発言を、あなた自身のプランを通して Claude に送ります。`backend: api` では、あなたのキーで Messages API に送ります。どちらも、Claude Code 自身がすでに送っている以上のものは送りません。

## ドキュメント

- [利用者の手引き](docs/manual.ja.md)：設定、モード、カード、レビュー、ハードルール、`config.yaml` のすべての項目、困ったとき。
- [コマンドリファレンス](docs/commands.md)（英語）：すべてのコマンドと引数。
- [設計仕様](docs/spec.md)（英語）：nod が何を判定し、何を記録するか、その理由。
- [内部アーキテクチャ](docs/architecture.md)と [CONTRIBUTING.md](CONTRIBUTING.md)（英語）：nod に手を入れる人向け。

## ライセンス

[MIT](LICENSE)
