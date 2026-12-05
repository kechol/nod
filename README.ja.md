# nod

[English](README.md)

nod は [Claude Code](https://claude.com/claude-code) の PermissionRequest hook です。どうせ許可するはずの確認画面に、**あなたがすでに判断した範囲の中でだけ**、代わりに答えます。

扱うのは、`permissions.allow` と Auto Mode を通り抜けてあなたに届く確認だけです。コマンドごとに、あなたの過去の判断から育てた規則（カード）を持ちます。呼び出しがカードにはっきり合うときだけ、判定役の LLM が許可します。それ以外は、エラーのときも含めて、いつもの確認画面がそのまま出ます。

- 対象は Claude Code だけで、macOS と Linux で動く 1 つの Go のバイナリです。
- セキュリティの境界ではありません。nod が壊れたときに起こる最悪のことは、確認画面が出ることです。

## 仕組み

1. **記録する**：あなたに届いた確認と、その答え（許可・拒否・理由つきの拒否）を記録します。
2. **学ぶ**：`nod learn` が、答えをもとに、コマンドのキー（`git push`、`gh pr create`、`WebFetch:example.com` など）ごとのカードの変更案を作ります。allow の規則は、あなたが許可したものを説明できる、いちばん狭い言い方にとどめます。
3. **レビューする**：`nod review` が、変更案を根拠の例と一緒に見せます。allow を広げる変更は、あなたが承認するまで反映されません。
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

進め方の例：

1. 1〜2 週間 `record` で使う。どのキーで確認が多いかは、`nod log` と `nod stats` で分かる。
2. `nod review` で答えからカードを作る。`nod card edit '<key>'` で自分で書いてもよい。
3. `shadow` に切り替える。判定役があなたとどれだけ一致したかは `nod stats` で分かる。判定役が許可したのにあなたが拒否したものがあれば、カードが広すぎるしるし。
4. `enforce` に切り替える。nod が許可すべきでないものを許可したときは、`nod flag <request_id>` を実行する（ID は `nod log` に出る）。そのカードに ask の例がすぐ足される。

plan モードのときは、nod は必ず確認画面を出します。

## コマンド

| コマンド | すること |
|---|---|
| `nod init` | データのディレクトリと `config.yaml` を作り、設定の断片を表示する |
| `nod log [--key K] [--decision D] [-n N]` | 最近のリクエストと結果を一覧する |
| `nod stats [--since 7d]` | キーと理由ごとの件数、自動化率、shadow での一致率を出す |
| `nod explain '<command>'` | コマンドの単位とキー、当てはまるハードルールとカードを表示する（モデルは呼ばない） |
| `nod learn` | 新しい結果と flag からカードの変更案を作る |
| `nod review [--no-learn]` | 変更案を承認・編集・保留・却下する |
| `nod card edit <key>` | カードを `$EDITOR` で開く |
| `nod flag [-m note] <request_id>` | 自動の許可が誤りだったと報告する |
| `nod gc` | `retention_days` より古いイベントのファイルを消す |
| `nod version` | 版を表示する |

## 安全の考え方と限界

- **カードのないキーは必ず確認画面を出す。** 判定役が一般的な知識だけでコマンドを許可することはない。
- **判定役が返せるのは、許可するか、確認画面を出すかだけ。** 最悪の誤りでも、カードがすでに認めている範囲の中での許可にとどまる。nod は、許可のたびにカードの allow の規則を実際に指しているかを確かめる。
- **ハードルールが最初に動く。** ハードルールは Go のコードで、カード・学習・判定役からは変えられない。
- **広げるにはあなたの承認が要る。** 学習は案を出すだけで、allow の規則はあなたが承認したときに変わる。理由つきの拒否と `nod flag` は、カードをすぐに狭める。
- **モデルに渡すのは、コマンド・あなた自身の最近の発言・カードだけ。** ツールの出力・ファイルの中身・アシスタントの発言は送らないので、それらを通したプロンプトインジェクションは起きにくい。あなた自身が貼り付けた文章に隠れた指示は、モデルに届きうる。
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

`backend: claude` では、判定と学習のために、コマンド・カード・最近の発言を、あなた自身のプランを通して Claude に送ります。`backend: api` では、あなたのキーで Messages API に送ります。どちらも、Claude Code 自身がすでに送っている以上のものは送りません。

## 設定ファイル

```yaml
mode: record                 # record | shadow | enforce
backend: claude              # claude (your own claude -p) | api (API key)
judge:
  model: claude-haiku-5-5
  timeout_ms: 20000
learn:
  model: claude-sonnet-5-5
context:
  user_messages: 3           # 0 disables
  max_chars: 500
examples_per_card: 8
pending_ttl_hours: 24
retention_days: 180          # 0 keeps events forever
keys: {}                     # add to or override the subcommand table
hard:
  ask: []
  deny: []
```

設計は [docs/spec.md](docs/spec.md)（英語）にあります。

## ライセンス

[MIT](LICENSE)
