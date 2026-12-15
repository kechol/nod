# 利用者の手引き

[English](manual.md)

nod を入れてから確認画面への答えを任せるまでの進め方、許可の範囲の育て方、日々の確かめ方をまとめます。nod の概要とインストールは [README](../README.ja.md) に、すべてのコマンドと引数は[コマンドリファレンス](commands.md)（英語）にあります。

## 目次

1. [全体像](#全体像)
2. [始める](#始める)
3. [段階的に任せる](#段階的に任せる)
4. [レビュー](#レビュー)
5. [カード](#カード)
6. [nod がコマンドをどう見るか](#nod-がコマンドをどう見るか)
7. [設定ファイル](#設定ファイル)
8. [困ったとき](#困ったとき)

## 全体像

nod は、エージェント（Claude Code か Codex CLI）が「このコマンドを実行してよいですか」という確認画面を出そうとするたびに呼ばれ、あなたの代わりに許可してよいかを調べます。許可してよいと言い切れるときだけ許可し、それ以外は確認画面をそのまま出します。あなたが確認画面にどう答えたかは記録しておき、あとでその記録から、許可してよい範囲を育てます。

この手引きでは、次の言葉を使います。

| 言葉 | 意味 |
|---|---|
| 単位 | nod が判断する最小の区切り。`git add . && git commit -m x` なら、`git add` と `git commit` の 2 つ |
| キー | 単位の種類を表す名前。`git push`、`gh pr create`、`WebFetch:example.com` など |
| カード | キーごとに 1 つある、許可の範囲をまとめたファイル。許可してよいもの（allow）、必ず確認するもの（ask）、過去の判断の例が入る |
| 判定役 | 呼び出しをカードと照らし合わせて、許可するかを決める小さな AI のモデル |
| ハードルール | nod に組み込まれた、決まった規則。当てはまると、カードや判定役にかかわらず必ず確認画面を出す |
| モード | nod にどこまで任せるか。記録だけの `record`、判定役の答えを記録するだけの `shadow`、実際に許可する `enforce` の 3 つ |
| レビュー | `nod review` で、自動の許可を見返し、カードの変更案を承認する作業 |
| flag | レビューで、自動の許可に付ける「誤りだった」という印 |

確認画面が出そうになると、nod は次の順に調べます。

1. 呼び出しを単位に分け、単位ごとにキーを決めます。
2. ハードルールに当てはまる単位があれば、確認画面を出します。
3. どれかのキーにカードがなければ、確認画面を出します。
4. 判定役が、すべての単位がカードの allow の規則にはっきり合うと答えたときだけ、許可します。それ以外は確認画面を出します。

nod が実際に許可するのは、モードが `enforce` のときだけです。`record` と `shadow` では、確認画面はすべてそのまま出ます。

## 始める

インストールは [README のクイックスタート](../README.ja.md#クイックスタート)のとおりです。

1. `nod init` を実行します。`~/.claude/nod/` を作り、`record` モードの `config.yaml` を置いて、Claude Code に渡すセットアッププロンプトを表示します。標準出力にはプロンプトだけが出るので、macOS では `nod init | pbcopy` でそのままコピーできます。
2. プロンプトを Claude Code に渡し、示された差分を確かめてから `~/.claude/settings.json` を保存させます。nod 自身がこのファイルを書き換えることはありません。プロンプトが足すのは次の 2 つです。
   - `hooks`：PermissionRequest・PostToolUse・PostToolUseFailure・Stop・SessionEnd の 5 つに、`nod hook` を動かす設定。
   - `permissions.deny`：`~/.claude/nod/**` と Codex の `~/.agents/nod/**` に対する `Edit`、`Write`、`Read`。必ず足してください。ないと、nod の判定を受けるエージェントが、自分を判定するカードを書き換えられてしまいます。
3. Claude Code のセッションを新しく始めます。hook は、設定を変えた後に始めたセッションからしか効きません。

確認画面が出るたびに、`nod log` に 1 行ずつ記録が増えていきます。あるコマンドを nod がどう扱うかは、`nod explain 'コマンド'` で確かめられます。

`shadow` と `enforce` では判定役を、`nod review` では学習のモデルを使います。そのために、`config.yaml` で backend を選びます。

- `backend: claude`（既定）：あなた自身のプランでログインした `claude -p` を使います。ツール・MCP サーバー・設定・CLAUDE.md・hook は切った状態で動かします。
- `backend: api`：エージェントが hook を動かす環境の `NOD_ANTHROPIC_API_KEY`（ないときは `ANTHROPIC_API_KEY`）の API キーを使います。

`record` モードはモデルを呼ばないので、どちらも要りません。

### Codex CLI で使う

Codex には専用のデータのディレクトリ `~/.agents/nod/` があり、カードも記録も別々です。エージェントの間で引き継がれるものはありません。この手引きのパスはすべて Claude Code のものです。Codex では `~/.claude/nod/` を `~/.agents/nod/` と読み替え、`nod review --agent codex` のように、どのコマンドにも `--agent codex` を付けてください。

1. `nod init --agent codex` を実行します。`~/.agents/nod/` を作り、`record` モードの `config.yaml` を置いて、Codex に渡すセットアッププロンプトを表示します。
2. プロンプトを Codex に渡し、示された差分を確かめてから `~/.codex/hooks.json` を保存させます。プロンプトが足すのは、PermissionRequest・PostToolUse・Stop・SessionEnd の 4 つに `nod hook --agent codex` を動かす `hooks` の設定です。そのあと、Codex の `/hooks` で信頼します。Codex は、新しい hook や変わった hook を、信頼されるまで動かしません。
3. Codex のセッションを新しく始めます。

Codex には、ファイル操作のツールに対する `permissions.deny` がありません。sandbox を有効にしたままにしてください。そうすれば、あなたが承認しない限り、エージェントが書き込めるのはワークスペースと一時ディレクトリの中だけになり、`~/.agents/nod/` には書き込めません。`~/.codex` や、どちらのエージェントのものも含む nod のデータを指すコマンドは、nod がパスを読める範囲で確認画面を出します。変数や展開で組み立てたパスは見えません。

Codex で許可した呼び出しは、Codex の PostToolUse か、ターンの終わりに Codex のセッションの記録（rollout）から確定します。判定役に渡す最近の発言も、この記録から読みます。Codex の自動審査（`--approve-for-me`）が答えた呼び出しは、あなたが答えたものではないので、結果が不明なものとして記録します。拒否したコマンドは、同じセッションの次以降のターンが終わったときに、理由のない拒否として記録します。拒否したターンの終わりには、Codex が何も実行しないためです。拒否したパッチや MCP の呼び出しは、結果が不明なものとして記録します。`shadow`・`enforce` と `nod review` では、Codex のセッションのコマンドやメッセージが、OpenAI に加えて、backend を通して Anthropic にも送られます。

## 段階的に任せる

`~/.claude/nod/config.yaml` の `mode` を変えます。次の hook の実行から効くので、再起動は要りません。

| mode | nod がすること |
|---|---|
| `record`（既定） | 確認とあなたの答えを記録するだけ。確認に答えず、モデルも呼ばない |
| `shadow` | 判定役にも聞いて、判定役ならどうしたかを記録する。確認画面はすべてそのまま出す |
| `enforce` | 判定役が許可したものを許可する。それ以外はいつもどおり確認画面を出す |

おすすめの進め方：

1. **record で 1〜2 週間。** いつもどおり作業します。`nod stats` と `nod log` で、どのキーの確認が多いかが分かります。
2. **カードを作る。** `nod review` で答えからカードの変更案を作り、納得できるものを承認します。`nod card edit '<key>'` で自分で書いてもかまいません。
3. **shadow。** `nod stats` の shadow での一致率で、判定役が許可したはずのものを、あなたがどれだけ許可したかが分かります。判定役が許可したのにあなたが拒否したものがあれば、カードが広すぎるしるしです。先に進む前に狭めてください。
4. **enforce。** ときどき `nod review` を実行します。最初に、前回のレビュー以降の自動の許可を一覧にします。誤りだったものを答えると、そのカードに ask の例がすぐ足されます。

エージェントの permission mode が `plan` のときは、nod はモードにかかわらず必ず確認画面を出します。

## レビュー

振り返りと学習は、`nod review` 1 つで行います。数日おきに実行してください。

1. **誤った許可。** 前回のレビュー以降の自動の許可を、番号つきで一覧にします。許可すべきでなかったものの番号を入力するか（`2 5`）、なければ Enter を押します。番号ごとに短い理由を聞き、それがカードの ask の例になります。Ctrl-D で止めると、次回も同じ一覧が出ます。
2. **学習。** 新しい答えと flag から、学習用の AI のモデルでカードの変更案を作ります。allow の規則は、あなたが許可したものを説明できる、いちばん狭い言い方にとどめます。`--no-learn` を付けると、この段階を飛ばします。
3. **変更案。** 変更案ごとに、根拠の例を見せてから、今のカードとの差分を見せます。同じ例は件数つきの 1 行にまとめ、拒否と flag を先に、最初の 5 行だけを出します。カードの例は、消えるものだけを一覧にし、ほかは件数で示します。`a` で承認、`e` で編集してから承認、`s` で保留、`r` で却下します。`v` で、すべての例を、その前のあなたの発言つきで見られます。却下した案は、同じ例からは二度と作りません。

allow を広げる変更は、あなたが承認するまで反映されません。

## カード

カードは、キー 1 つにつき `~/.claude/nod/cards/<slug>.yaml` が 1 つです。

```yaml
key: git push
allow:
  - Push a work branch other than main/master to origin
ask:
  - Anything with --force / --force-with-lease
  - Pushing to a remote other than origin
notes: Release branches are pushed by humans
examples:
  - cmd: git push -u origin feat/login
    context: "Push it so I can open a PR"
    decision: allow
    by: user
    at: 2026-11-20
  - cmd: git push origin feat/login --force
    decision: ask
    reason: "No force push; use a new branch instead"
    by: user
    at: 2026-11-22
updated_at: 2026-11-22
```

| 項目 | 意味 |
|---|---|
| `allow` | 自動で許可してよいもの。判定役は、どれかの規則を名指しできる単位だけを許可する |
| `ask` | 必ず確認画面を出すもの。`allow` より優先する |
| `notes` | 判定役に伝えたいそのほかのこと |
| `examples` | 過去の判断。`decision` は `allow` か `ask`、`by` は `user` か `flag`（`nod review` で付けたもの） |

- カードのないキーでは、必ず確認画面が出ます。`allow` が空のカードも同じです。「必ず確認する」と書き残したいときは、`allow` を空にしたカードを作ります。
- 例は 1 枚のカードに 8 つまでです。古い `allow` の例から消え、`ask` の例はいちばん長く残ります。
- allow の規則は、コマンドから見て分かること（ブランチ・リモート・オプション・パス）で、狭く書きます。広い規則は、広い許可につながります。
- カードは `nod card edit '<key>'` で編集します。このコマンドは、保存する前に中身を確かめます。ファイルを直接編集しても動きますが、`nod review` と `nod stats` が「nod の外で変わった」と警告します。
- 理由をつけて拒否すると（「いいえ、なぜなら…」）、その場でカードに ask の例として足されます。

`~/.claude/nod/cards/` を git で管理すると、カードの変化を追えます。nod 自身は git を動かしません。

## nod がコマンドをどう見るか

確認画面が出た理由を調べるときや、カードの規則を書くときに役立ちます。

### キーと単位

- Bash のコマンドは構文を解析し、中の単純なコマンド 1 つずつを単位にします。`git add . && git commit -m x` の単位は `git add` と `git commit` です。呼び出しが許可されるのは、すべての単位が許可されたときだけです。
- キーはコマンド名です。組み込みの表にある CLI では、サブコマンドの語も含めます（`git push`、`gh pr create`、`docker compose up`）。オプションは飛ばします。`env`・`timeout`・`nohup` のように、別のコマンドを包んで動かすコマンドは外し、中のコマンドからキーを作ります。
- `cd`・`echo`・`printf`・`pwd`・`test`・`[`・`true`・`false`・`export`・`:` はカードが要りません。これらだけでできた呼び出しは、確認画面に回します。
- WebFetch はホスト名（`WebFetch:example.com`）、MCP ツールはサーバーとツール（`mcp:github/create_issue`）がキーです。ほかのツールは記録するだけです。
- `if`・`for`・`while`・`case`、関数の定義、`!(x)` や `*(...)` のような拡張グロブ（zsh のグロブ修飾子はコマンドを実行できる）には対応していません。これらを含む呼び出しは、必ず確認画面を出します。

コマンドの単位とキーは、`nod explain 'コマンド'` で確かめられます。CLI のキーの作り方を変えるには、[設定ファイル](#設定ファイル)の `keys` を使います。

### ハードルール

ハードルールは、カードと判定役より前に動き、当てはまれば必ず確認画面を出します。カードで覆すことはできません。組み込みのものは次を捕まえます。

| 規則 | 捕まえるもの |
|---|---|
| `privilege` | `sudo`、`doas`、`su` |
| `pipe-to-shell` | `sh`・`bash`・`zsh`・`fish`・`dash`・`ksh`、またはスクリプトを渡さないインタプリタへのパイプ |
| `dynamic-exec` | `eval`、`source`、`.`。シェル（`sh`・`bash`・`zsh`・`fish`・`dash`・`ksh`）に渡した、nod が読めない `-c` のスクリプト（中身が決まっていないもの、`bash` と `sh` 以外のシェルのものなど）、中身が決まっていないスクリプトのファイル、`--rcfile`・`--init-file`、ヒアドキュメントやヒアストリング、`$`・バッククォート、またはグロブなどの動的な引数を含む zsh の `print -P` |
| `sensitive-path` | `~/.ssh`・`~/.aws`・`~/.gnupg`・`~/.config/gcloud`・`~/.netrc`・`~/.claude`・`~/.codex`・`.env*`・どちらのエージェントのものも含む nod のデータのディレクトリに触れる引数やリダイレクト |
| `write-outside` | シンボリックリンクをたどった先が、プロジェクト（git のルート、なければ作業ディレクトリ。それが `/`・ホーム・ホームより上ならプロジェクトなし）・`/tmp`・`$TMPDIR` の外になる書き込みのリダイレクト。`/dev/null` は除く |
| `rm-outside` | シンボリックリンクをたどった先がプロジェクトの外になるパス、`/`、`~`、または中身が決まっていないパスへの再帰的な `rm` |
| `force-protected` | `main`・`master`・`release/*` への force push、またはブランチを名指ししない force push |
| `risky-env` | `LD_PRELOAD`・`DYLD_*`・`PATH`・`GIT_SSH_COMMAND`・`NODE_OPTIONS` などの設定 |
| `system` | `dd`、`mkfs*`、`shutdown`、`reboot`、`launchctl`、`systemctl`、`crontab` |

自分の規則は、`config.yaml` の `hard.ask` に足します。`key` は単位のキーに当てる glob（`*` は何にでも合う）、`match` はその単位の語を空白でつないだものに当てる正規表現です。少なくともどちらか 1 つが必要です。`match` だけの規則は、コマンド全体にも当てます。`id` は英小文字・数字・ハイフンで書き、組み込みの規則の名前は使えません。

```yaml
hard:
  ask:
    - { id: prod-kubectl, key: "kubectl *", match: "--context[= ]prod" }
    - { id: no-npm-publish, key: "npm publish" }
```

ハードルールは、呼び出しをいつもの確認画面に回すだけです。操作をはっきり禁じたいときは、Claude Code の `permissions.deny` に書きます。

### 判定役が受け取るもの

判定役が受け取るのは、次のものだけです。

- コマンドの全文と、nod が分けた単位（キー・引数・リダイレクト・前に付けた環境変数の名前など）
- 単位ごとのカード（`allow`・`ask`・`notes`・`examples`）
- 作業ディレクトリ、プロジェクトのルート、今のブランチ
- あなたの最近の発言（既定は 3 つ、1 つにつき 500 文字まで）
- Bash の単位ごとに nod が調べた事実

事実とは、次のようなものです。

- 引数のパスがどこを指すか（一時ディレクトリ・プロジェクト・ホーム・扱いに注意が要る場所・システム・不明）。扱いに注意が要る場所には、`sensitive-path` の場所、`.git`、シェルの起動ファイルなどが入ります
- パスで指定したプログラムが、`PATH` で見つかるものと違うこと
- 実行するスクリプトの出どころ（最後のコミットから変わっていない・変わっている・git で管理していない・プロジェクトの外・不明）
- 同じコマンドの前の単位が書き込むパス
- そのキーのカードの allow の例にも、以前あなたが許可したリクエストにも出てこないオプションと環境変数の名前

事実だけで確認画面に回すことはありません。判定役は、単位の事実が allow の規則と例の範囲を超えているときは、規則にはっきり合うとはみなしません。

ツールの出力・ファイルの中身・アシスタントの発言は、判定役に渡しません。

## 設定ファイル

すべての項目を既定値にした `~/.claude/nod/config.yaml`：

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
retention_days: 180          # days events are kept; 0 keeps them forever
keys: {}                     # add to or override the subcommand table
hard:
  ask: []
```

| 項目 | 既定値 | とれる値 |
|---|---|---|
| `mode` | `record` | `record`、`shadow`、`enforce` |
| `backend` | `claude` | `claude`、`api` |
| `judge.model` | `claude-haiku-5-5` | backend が受け付けるモデル名 |
| `judge.timeout_ms` | 20000 | 100〜120000。これより遅い答えは確認画面に回す |
| `learn.model` | `claude-sonnet-5-5` | backend が受け付けるモデル名 |
| `context.user_messages` | 3 | 0〜20。あなたの最近の発言をいくつ、リクエストと一緒に保存し、判定役に渡すか。0 なら保存も送信もしない |
| `retention_days` | 180 | 0〜3650。これより古いイベントのファイルを月単位で消す。0 なら消さない |
| `keys` | なし | CLI ごとに `depth`（サブコマンドの語の数、0〜5）、`value_flags`（次の語を値にとるオプション）、`bool_flags` |
| `hard.ask` | なし | 自分のハードルール（[ハードルール](#ハードルール)を参照） |

知らない項目はエラーになります。綴りを誤った設定が、黙って無視されることはありません。`config.yaml` が読めないとき、nod はエラーを記録し、既定値で動きます。つまり `record` モードで、組み込みのハードルールだけが効きます。`keys` の例：

```yaml
keys:
  mytool: { depth: 2, value_flags: ["--profile"] }
```

## 困ったとき

### なぜ確認画面が出たのか

`nod log` にはリクエストごとの理由が、`nod explain 'コマンド'` には今そのコマンドをどう扱うかが出ます。理由のコード：

| 理由 | 意味 |
|---|---|
| `judge_allow` | 判定役が許可した（enforce モード） |
| `shadow_allow` | 判定役なら許可した（shadow モード） |
| `judge_ask` | 判定役が、許可しない単位があると答えた |
| `judge_error` | 判定役が失敗した、または時間切れになった |
| `record` | `record` モード、または backend が動かない |
| `no_card:<key>` | このキーのカードがない |
| `card_ask:<key>` | カードに allow の規則がない |
| `hard:<rule>` | ハードルールに当てはまった |
| `trivial` | カードの要らないコマンドだけだった |
| `plan_mode` | エージェントの permission mode が `plan` だった |
| `unsupported_syntax` | `if` や `for` など、nod が扱わないシェルの構文 |
| `invalid_url` | WebFetch の URL を読めなかった |
| `input_too_large` | MCP の入力が 2 KB を超えた |
| `no_key` | nod が判定しないツール |
| `invalid_input` | ツールの入力を読めなかった |

### nod が何もしていないように見える

- `~/.claude/nod/errors.log` を見てください。hook のエラーはここに出ます。そのときの呼び出しは、必ず確認画面に回ります。
- `config.yaml` が読めないと、nod は `record` モードのままです。`nod stats` など、設定を読むコマンドがエラーを表示します。
- `shadow` や `enforce` なのに backend が使えない（API キーがない、`PATH` に `claude` がない）と、nod は `record` と同じに動き、1 日 1 回それを記録します。`nod explain --judge '<command>'` なら、その場でエラーが分かります。
- `settings.json` や `hooks.json` に足した hook は、その後に始めたセッションにしか効きません。Codex では、`/hooks` で信頼するまで動きません。
- Codex のときは、どのコマンドにも `--agent codex` が要ります。付けないと、Claude Code のデータを表示します。

### 「nod の外で変わった」という警告

`nod review` と `nod stats` は、カードや `config.yaml` が、nod が最後に書いた中身と違うと警告します。消えたファイルも警告し、端末で実行したときに 1 回出したら、以後は出しません。モードを変えるなどで `config.yaml` を自分で編集したのなら、端末で `nod init` を実行してください。ファイルはそのまま残り、今の中身を自分のものとして記録するので、警告は消えます。カードを自分で編集したのなら、nod が次にそのカードを書けば警告は消えます。心当たりがなければ、何が変わったかを確かめてください。エージェントが書き換えたのかもしれません。

### エージェントが何を送ってくるかを確かめる

エージェントが hook を動かす環境で `NOD_DEBUG_DUMP=1` にすると、`nod hook` は受け取ったものを、そのエージェントのデータのディレクトリの `debug/`（`~/.claude/nod/debug/` など）に書き出します。API キーの変数は、設定されているかどうかだけを記録し、値は残しません。書き出しにはコマンドがそのまま入るので、確かめ終わったら元に戻してください。
