# Agentアクション

Agentアクションは、自然言語で書いたタスクからアプリケーションをテストします。テスターと呼ぶモデルがアプリケーションを操作してタスクを行い、そのあと別に呼び出したモデル、ジャッジが、そこに表示された内容や応答から期待どおりかどうかを判定します。操作できるのは、実際のChrome、iOSやAndroidのアプリ、API、メールボックス、データベースで、組み合わせることもできます。詳しくは[ターゲット](#ターゲット)を参照してください。ブラウザのテストには、Probeを実行する環境にChromeかChromiumが必要です。モデルはそのプロバイダーのAPIキーで呼び出します。

[外部アクション](/ja/guide/concepts/actions#外部アクション)として[mozership/probe-agent](https://github.com/mozership/probe-agent)で公開しています。ワークフローが初めて使うときにProbeがダウンロードし、固定したコミットの`action.yml`が示すSHA-256と一致する実行ファイルだけを実行します。Probe v1.37.0以降が必要です。例の`<commit SHA>`には、固定するコミットを書きます。最新リリースの`uses`の行は`probe guide agent`が表示し、各リリースのノートにもあります。

このアクションは、ページが何をするかも、モデルが何をクリックするかも判定できないため、[ガード](/ja/guide/concepts/guard)に従いません。`--read-only`や`--allow-host`の下では、`--allow-action`で指定しない限り、このアクションを使うステップを拒否します。ターゲットを操作するアクションは、実行のガードの下で呼び出します。そのため、`--read-only`の下では、テスターが送る書き込みのリクエストは引き続き拒否されます。ブラウザのようにガードに従わないアクションは、`--allow-action`でそのアクションも指定する必要があります。ブラウザでは、テスターを`targets.browser.allow_hosts`の範囲にとどめます。ほかのホストのページは開かず、クリックでほかのホストに移ったときはブラウザを戻します。

モードは2つあります。

- **シナリオ**（`task`と`expect`）: テスターがタスクを行い、ジャッジが期待どおりかを判定します。マージ前のように、通るべきことを確かめる用途に向きます。
- **ペルソナ**（`persona`と`goal`）: テスターがペルソナになりきって目標を目指し、途中で気づいた問題を書き留めます。レビュアーが、ペルソナが目標にたどり着けたか、そして書き留めた内容とブラウザの記録のうちどれを指摘とするかを判断します。ステージング環境で繰り返し実行するなど、誰もテストを書いていないところの問題を探す用途に向きます。

決定論的なステップの代わりではありません。ステータスやDBの行、メールのように厳密に書けることはそちらで確かめ、マージの関門にします。agentアクションは、それらでは書けないこと、たとえばユーザーが最後までたどり着けるか、データや設定が積み重なったステージングでもアプリケーションが持ちこたえるかを確かめるためのものです。ペルソナのテストを[`repeat`](/ja/reference/yaml-configuration#repeat)でステージングに対して回せば、人と同じようにアプリケーションを使い続けます。

## 基本的な構文

ワークフローでは、アクションを完全なコミットSHAで固定します。各[リリース](https://github.com/mozership/probe-agent/releases)のノートの先頭に、コピーして使うアクションとコミットがあります。ここでの例では、[`actions`](/ja/reference/yaml-configuration#actions)で一度だけ名前を付けています。ブラウザなら[browser](/ja/reference/actions/browser)のように、ターゲットを操作するアクションもここに書きます。agentは名前ではなく参照先でそのアクションを見つけるので、名前は何でも構いません。ブラウザのテストでは、書いていないとすぐに失敗します。

```yaml
name: Sign-up
actions:
  agent: github.com/mozership/probe-agent@<commit SHA>
  browser: github.com/mozership/probe-browser@<commit SHA>
secrets:
  - ANTHROPIC_API_KEY
  - TEST_PASSWORD
vars:
  test_password: "{{TEST_PASSWORD}}"
jobs:
- name: sign-up
  steps:
  - name: A new user signs up
    uses: agent
    with:
      targets:
        browser:
          url: https://staging.example.com/
      task: |
        As a new user of this service, sign up with the email address
        {secret:EMAIL} and the password {secret:PASSWORD}.
      expect: |
        The account is created, and the dashboard greets the user.
      secrets:
        EMAIL: "qa+{{random_str(8)}}@example.com"
        PASSWORD: "{{vars.test_password}}"
    timeout: 5m
    test: res.verdict == "pass"
```

ペルソナのテストでは、`task`と`expect`の代わりに`persona`と`goal`を書きます。

```yaml
  - name: A first-time visitor writes a first note
    uses: agent
    with:
      targets:
        browser:
          url: https://staging.example.com/
      persona: |
        Carol, who has never used a notes app and is not technical. She signs
        up with {secret:EMAIL} and the password {secret:PASSWORD}.
      goal: Create an account, and write a first note that says "Buy milk".
      secrets:
        EMAIL: "qa+{{random_str(8)}}@example.com"
        PASSWORD: "{{vars.test_password}}"
    timeout: 5m
    test: len(filter(res.findings, .severity == "high" && .verified)) == 0
```

タスクやペルソナは日本語で書いても構いません。判定の理由や要約は、タスクやゴールと同じ言語で返ります。

自然言語で書いたテストは決定的ではありません。同じステップでも、実行のたびに違う手順をたどったり、違う判定になったりすることがあります。できるところは、アカウントが作成されたことを`http`や`db`のステップで確かめるなど、決定的なステップをあとに続けて確認してください。また1回の結果を信じるのではなく、[`repeat`](/ja/reference/yaml-configuration#repeat)で複数回の実行のうち何回通ったかを数えてください。

## 仕組み

1. Chromeが`targets.browser.url`を開きます。
2. テスターには`task`と`expect`、そしてブラウザのツールを渡します。テスターはページをrefの付いた要素の木として読み、クリックし、入力し、フォームを埋め、スクリーンショットを撮り、最後に`finish`を呼びます。
3. ジャッジには、タスク、期待、ステップ、ページに表示されたテキスト、最後のページとそのスクリーンショット、コンソールのエラーと失敗したリクエストを渡します。ジャッジはページから引用して`pass`か`fail`を返します。
4. 引用はそれぞれ、ページに表示された内容の中から探します。ページに表示されたものを何も引用していない`pass`は採らず、判定は`blocked`になります。

テスターには判定せずに見たものを説明するよう指示しています。作業をしていない呼び出しが判定を下すためです。

これはブラウザのテストの流れです。ほかのターゲットでは、テスターにはそのターゲットのツールを、ジャッジにはターゲットの応答を渡します。

ペルソナのテストでは、テスターは問題に気づいたらすぐに書き留めます。レビュアーはジャッジの代わりに、記録に加えて書き留めた内容と最も遅かったリクエストを受け取ります。記録が裏付ける内容だけを残し、テスター自身の操作ミスによるものは除き、サーバーのエラーのようにテスターが書き留めていないが記録に表れているものを加えます。指摘はそれぞれ記録を引用し、引用が記録に見つかったものは`verified`になります。

## パラメータ

以下は`with`の直下に書きます。

| パラメータ | 型 | デフォルト | 説明 |
|-----------|------|---------|-------------|
| `targets` | Object | 必須 | テストで操作する対象。ブラウザ、iOSやAndroidのアプリ、HTTP・gRPC・GraphQLのAPI、メールボックス、データベースのうち1つ以上。[ターゲット](#ターゲット)を参照 |
| `task` | String | シナリオでは必須 | テスターが行うこと |
| `expect` | String | シナリオでは必須 | 終わったあとに成り立っているべきこと |
| `persona` | String | ペルソナでは必須 | テスターが演じる人物。何を知っていて、どう振る舞うか |
| `goal` | String | ペルソナでは必須 | ペルソナが目指すこと |
| `secrets` | Object | なし | モデルに見せない値を名前ごとに指定する。`task`や`persona`には`{secret:NAME}`と書く。[シークレット](#シークレット)を参照 |
| `provider` | String | `anthropic` | `anthropic`、`openai`、`xai`、`gemini`、`sakura`のいずれか。[モデル](#モデル)を参照 |
| `model` | String | `anthropic`では`claude-opus-5-5`、それ以外では必須 | モデルのID |
| `effort` | String | `medium` | `low`、`medium`、`high`、`xhigh`、`max`のいずれか |
| `language` | String | 英語、または`task`や`goal`の言語 | 判定の理由、指摘、要約、ノートをモデルが書く言語。`Japanese`など |
| `base_url` | String | プロバイダーのもの | プロバイダーのAPIのURL。プロキシを通すときや、`openai`でResponses API互換の別のAPIを使うときに指定する |
| `vision` | Boolean | `sakura`では`false`、それ以外では`true` | モデルが画像を読めるかどうか。`anthropic`では指定できない |
| `max_steps` | Integer | `40` | テスターがターゲットを呼び出せる回数 |
| `timeout` | 期間の文字列、または秒数 | `4m` | ジャッジを含むテスト全体の制限時間。ステップの`timeout`（指定しなければ`5m`）より短くする |
| `cache` | String | なし | 通ったシナリオテストのステップを保存し、そこから再生するファイル。[リプレイ](#リプレイ)を参照 |
| `cache_mode` | String | `auto` | `auto`、`read`、`strict`、`refresh`のいずれか。[リプレイ](#リプレイ)を参照 |
| `cache_judge` | String | `checks` | `checks`では、最後まで再生できて記録のチェックを満たせば、モデルを使わずに合格にする。`always`では毎回ジャッジが判定する。[リプレイ](#リプレイ)を参照 |
| `evidence_dir` | String | 一時ディレクトリ | スクリーンショットとレポートを書き出す場所。テストごとにディレクトリを分ける |
| `job_summary` | Boolean | `true` | モデルの使用量をGitHub Actionsのジョブサマリーに加えるかどうか |

以前のリリースでは、`url`、`allow_hosts`、`storage_state`、`headless`、`window_w`、`window_h`を`with`の直下に書けました。今は`targets.browser`の下に書きます。直下に書いたステップは拒否されます。

## ターゲット

`targets`には、テストで操作する対象を種類ごとに書きます。1つのテストで複数のターゲットを操作できます。

| キー | ターゲット | 必須のキー | 操作に使うアクション |
|---|---|---|---|
| `browser` | Chrome | `url` | [browser](/ja/reference/actions/browser) |
| `ios` | iOSシミュレーターのアプリ | `app`（バンドルID） | [ios](/ja/reference/actions/ios) |
| `android` | Androidのエミュレーターか実機のアプリ | `app`（パッケージ名） | [android](/ja/reference/actions/android) |
| `http` | HTTPのAPI | `url`（ベースURL） | 組み込みの[http](/ja/reference/actions/http) |
| `grpc` | gRPCのAPI | `addr` | [grpc](/ja/reference/actions/grpc) |
| `graphql` | GraphQLのAPI | `url`（エンドポイント） | [graphql](/ja/reference/actions/graphql) |
| `mail` | JMAPで読むメールボックス | `url`（JMAPサーバー） | [jmap](/ja/reference/actions/jmap) |
| `db` | データベース（読み取りのみ） | `dsn` | [db](/ja/reference/actions/db) |

ターゲットの操作に使う外部アクションは、`actions`に書きます。複数のターゲットを使うと、あるターゲットで行ったことを別のターゲットで確かめられます。次の例では、ブラウザで行った注文がデータベースに保存されたことを確かめます。

```yaml
actions:
  agent: github.com/mozership/probe-agent@<commit SHA>
  browser: github.com/mozership/probe-browser@<commit SHA>
  db: github.com/mozership/probe-db@<commit SHA>
secrets:
  - ANTHROPIC_API_KEY
  - DB_PASSWORD
vars:
  db_password: "{{DB_PASSWORD}}"
jobs:
- name: shop
  steps:
  - name: An order is saved
    uses: agent
    with:
      task: Order two of item 7 as alice@example.com
      expect: The database holds an order of two of item 7 for alice@example.com, paid
      targets:
        browser:
          url: https://staging.example.com/shop
        db:
          dsn: "postgres://reader:{{vars.db_password}}@db.staging.example.com/shop"
    timeout: 5m
    test: res.verdict == "pass"
```

`dsn`には、アプリケーションのテーブルを読むことしかできないユーザーを指定してください。読み取り専用のトランザクションでも、関数がその外側に及ぼす作用は防げないためです。

`browser`には次のキーを書きます。

| キー | 型 | デフォルト | 説明 |
|---|---|---|---|
| `url` | String | 必須 | ブラウザが最初に開くページ。`http`か`https` |
| `allow_hosts` | List、または文字列 | `url`のホスト | テスターが開いてよいホスト。`host`、`host:port`、`*.domain`のいずれか。リスト、またはカンマ区切りの文字列 |
| `storage_state` | String | なし | ブラウザの起動時に読み込むCookieとlocalStorageのファイル。browserアクションの`save_storage_state`が書く形式。[ログインした状態で始める](#ログインした状態で始める)を参照 |
| `headless` | Boolean | `true` | ウィンドウを表示せずにChromeを動かす |
| `window_w`、`window_h` | Integer | `1280`、`800` | ビューポートの大きさ（ピクセル） |

ほかのターゲットのキーと必要な環境は、`probe guide agent`で読めます。

## モデル

このアクションはClaude向けに作っています。ClaudeはClaude APIのブラウザツールセットでブラウザを操作するよう学習しています。ほかのプロバイダーのモデルには、同じブラウザのツールをアクション独自のツールとして渡すため、ジャッジ、ペルソナのテスト、リプレイを含めて同じテストを実行できます。タスクをどれだけうまくこなせるかはモデルによります。

APIキーはProbeの環境から読みます。Probeの出力で値を隠すよう、ワークフローの[`secrets`](/ja/reference/yaml-configuration#secrets)に書いてください。

| `provider` | APIキー | 補足 |
|---|---|---|
| `anthropic` | `ANTHROPIC_API_KEY` | デフォルト |
| `openai` | `OPENAI_API_KEY` | Responses APIで呼び出し、OpenAI側には何も保存しない。`max`は`xhigh`として送る |
| `xai` | `XAI_API_KEY` | Chat Completionsで呼び出す。`max`は`xhigh`として送る |
| `gemini` | `GEMINI_API_KEY` | Chat Completions互換のAPIで呼び出す。`xhigh`と`max`は`high`として送る |
| `sakura` | `SAKURA_AI_ENGINE_TOKEN` | さくらのAI Engine。Chat Completionsで呼び出す。モデルごとに受け付けるパラメータが違うため`effort`は送らず、`vision`を`true`にしない限り画像も渡さない。`gpt-oss-120b`のようにツールを呼び出せるモデルを選ぶ |

```yaml
name: Sign-up
actions:
  agent: github.com/mozership/probe-agent@<commit SHA>
  browser: github.com/mozership/probe-browser@<commit SHA>
secrets:
  - OPENAI_API_KEY
  - TEST_PASSWORD
vars:
  test_password: "{{TEST_PASSWORD}}"
jobs:
- name: sign-up
  steps:
  - name: A new user signs up
    uses: agent
    with:
      provider: openai
      model: gpt-5.4
      targets:
        browser:
          url: https://staging.example.com/
      task: Sign up with {secret:EMAIL} and the password {secret:PASSWORD}.
      expect: The dashboard greets the user.
      secrets:
        EMAIL: "qa+{{random_str(8)}}@example.com"
        PASSWORD: "{{vars.test_password}}"
    timeout: 5m
    test: res.verdict == "pass"
```

画像を読めないモデルは、ページを要素とテキストだけで読みます。スクリーンショットのツールは渡さず、ページ上の座標ではなく要素を操作し、ジャッジにも最後のページを画像として見せません。スクリーンショット自体は証拠として保存します。

## レスポンスオブジェクト

| フィールド | 型 | 説明 |
|-------|------|-------------|
| `res.mode` | String | `scenario`か`persona` |
| `res.verdict` | String | `pass`、`fail`、または判定できなかったときの`blocked`。ペルソナのテストでは、ペルソナが目標にたどり着けたかどうか |
| `res.findings` | List | ペルソナのテストで見つかったアプリケーションの問題。重いものから順に並ぶ。`title`、`severity`（`high`、`medium`、`low`）、`category`（`error`、`functional`、`usability`、`performance`、`content`、`accessibility`）、`expected`、`observed`、`evidence`、`steps`、`url`、`screenshot`、そして根拠のどれかが記録に見つかったかを示す`verified` |
| `res.notes` | List | テストが人に向けて残すもの。後続のステップは[`notes`](/ja/reference/yaml-configuration#notes)として読む。ペルソナのテストではfindingごとに1件、シナリオのテストではfailかblockedのときに1件。[ノート](#ノート)を参照 |
| `res.reason` | String | ジャッジが述べた判定の理由 |
| `res.evidence` | List | ジャッジの引用。`quote`と、それがページに表示されていたかを示す`verified` |
| `res.stopped` | String | テスターの止まり方。`done`、`blocked`、`max_steps`、`timeout`、`no_finish`、`refused`、または`cache_mode: strict`で記録が合わなくなったときの`stale` |
| `res.summary` | String | テスターが行ったこと、見たことの要約 |
| `res.steps` | List | ターゲットの呼び出しごとの`index`、`tool`、ターゲットの種類の`target`、`input`、`result`か`error`、`url`、`screenshot`、テスターの`notes` |
| `res.targets` | List | 各ターゲットの最後の状態。種類の`kind`と、ブラウザなら`url`と`title`、HTTPのAPIなら最後のリクエストの`method`、`url`、`status`など |
| `res.url`、`res.title` | String | テスターが最後にブラウザを置いたページ。ブラウザを使わないテストでは空 |
| `res.console_errors` | List | ページがコンソールに書いたエラー |
| `res.network_errors` | List | 失敗したリクエストと、400以上で応答されたリクエスト。`method`、`url`、`status`、`error` |
| `res.cache` | Object | `cache`を指定したときの使われ方。`path`、`mode`、`status`（`miss`、`hit`、`partial`）、再生したステップ数の`replayed`、記録が止まった位置と理由の`diverged_at`と`reason`、アプリケーションが記録と合わなくなって止まったかを示す`stale`、最後まで再生してチェックを満たし、モデルを使わずに合格したかを示す`checked`、その実行を記録したかを示す`saved` |
| `res.metrics` | Object | 実行どうしを比べるための、モデルに左右されない数値。`steps`、`duration_ms`、`requests`、`failed_requests`、`console_errors`、時間のかかった上位5件のリクエストの`slowest_requests`（`method`、`url`、`status`、`duration_ms`） |
| `res.usage` | Object | モデルへのリクエスト数`requests`と、使ったトークン数 |
| `res.model` | String | モデルのID |
| `res.filepaths` | Object | ステップごとのスクリーンショットを含むMarkdownのレポート`report`、結果のJSON`trace`、最後のページの`screenshot` |
| `res.report` | String | Probeがステップの下に表示する数行 |
| `status` | Integer | `0`。判定はステップの`test`で確かめる |

`blocked`は`fail`と分けています。CAPTCHAやタスクに書かれていない情報のように、アプリケーションの誤りではなく、テスターが先に進めなかったことを表します。

## ノート

テストは、人に知らせるべきことを`res.notes`に残します。後続のステップはそれを実行の[`notes`](/ja/reference/yaml-configuration#notes)として読み、[github-notes](/ja/reference/actions/github-notes)や[slack](/ja/reference/actions/slack)で、人が作業している場所に投稿できます。Probe自身はノートをどこにも投稿しません。

| テスト | ノート |
|---|---|
| ペルソナ | findingごとに1件。レベルは重要度に合わせ、`high`は`critical`、`medium`は`warning`、`low`は`info` |
| 失敗したシナリオ | `critical`のノートを1件。タイトルは`The expectation did not hold`で、本文はジャッジが述べた理由 |
| blockedになったシナリオ | `warning`のノートを1件。タイトルは`The test could not be carried out`で、本文はその理由 |
| 通ったシナリオ | なし |

findingのノートのタイトルは、findingのタイトルです。本文には次のものを書きます。

- 期待したことと、実際に起きたこと
- カテゴリ、ステップ、URL
- 記録の中に見つかった引用

根拠がどれも記録の中に見つからなかったfindingも、ノートにします。モデルの読み違いの可能性があるので、そのことを本文に書き添え、見つからなかった引用は載せません。

最後のジョブで[`always`](/ja/reference/yaml-configuration#always)付きでほかのジョブを[`needs`](/ja/reference/yaml-configuration#needs)にすると、ほかのジョブがどう終わっても、すべてのノートを読めます。

```yaml
name: Staging
actions:
  agent: github.com/mozership/probe-agent@<commit SHA>
  browser: github.com/mozership/probe-browser@<commit SHA>
  slack: github.com/mozership/probe-slack@<commit SHA>
secrets:
  - ANTHROPIC_API_KEY
  - SLACK_WEBHOOK_URL
vars:
  slack_webhook: "{{SLACK_WEBHOOK_URL}}"
jobs:
- name: Visitors
  id: visitors
  steps:
  - name: A first-time visitor writes a first note
    uses: agent
    with:
      targets:
        browser:
          url: https://staging.example.com/
      persona: Carol, who has never used a notes app and is not technical.
      goal: Write a first note that says "Buy milk".
    timeout: 5m
    test: res.verdict == "pass"

- name: Tell the team
  needs: [visitors]
  always: true
  steps:
  - name: Post what the visitors found
    uses: slack
    with:
      webhook_url: "{{vars.slack_webhook}}"
      text: What the visitors found on staging
      notes: "{{ notes }}"
    test: status == 0
```

findingのノートの例です。

```markdown
**Expected:** A form to write the note in.

**Observed:** The page says "Something went wrong" after New note is clicked.

error · step 9 · https://staging.example.com/notes/new

> Something went wrong
```

## リプレイ

毎回同じ手順で通るシナリオテストなら、毎回モデルに手順を考えさせる必要はありません。`cache`を指定すると、通った実行のステップをファイルに保存し、次の実行ではモデルを使わずにそれを再生します。最後まで再生でき、後で説明する記録のチェックを満たせば、そのまま合格です。満たさないときは、ジャッジを呼び出して判定します。

```yaml
    with:
      targets:
        browser:
          url: https://staging.example.com/
      task: Sign up with {secret:EMAIL} and the password {secret:PASSWORD}.
      expect: The dashboard greets the new user.
      cache: .probe-agent/signup.json
      cache_mode: "{{vars.cache_mode}}"
```

この例の`cache_mode`は、CIで別の値を渡せるようにワークフローの変数にしています。[`vars`](/ja/reference/yaml-configuration#vars)に`cache_mode: "{{CACHE_MODE ?? 'auto'}}"`と書くと、環境変数から読みます。

ブラウザのリプレイは次のように進みます。

1. 記録が始まったページから始まるときだけ再生します。開始URLがログインなどにリダイレクトすることがあるためです。
2. ステップが操作した要素を、`button "Create account"`のようにロールと名前で探し直します。同じロールと名前の要素がほかにもあった場合はその数も数え、同じ数のうちの同じ順番の要素を選びます。数が違えば曖昧として、推測せずに再生を止めます。同じロールの要素がほかにもある、名前のない要素は記録しません。
3. ステップのたびに、記録したときと同じルートに着いたこと、記録にないアラートが出ていないことを確かめます。ルートはページのパスとクエリで、IDやトークン、日付のようにレコードごとに発行される値は1つとして扱います。`/orders/42`と`/orders/7`は同じルートで、`/companies`と`/companies?tab=notes`は別のルートです。
4. モデルを使わずに終わるか、止まったところからテスターに引き継ぎます。引き継ぐときは、何を再生し、なぜ止まったかをテスターに伝えます。テストが通れば、その実行をあらためて記録します。

記録のチェックは、記録した実行をジャッジが合格にした根拠です。ジャッジの引用のうち最後のページに表示されていたものと、その実行で出たコンソールのエラーや失敗したリクエストを保存します。再生の最後のページに引用がすべて表示されていて、記録になかったエラーが出ていなければ、チェックを満たします。このときはモデルをまったく使わずに合格し、`res.cache.checked`が`true`になります。名前だけのような短い引用は、前後の内容が違うページでも満たされることがあるので、記録をコミットする前にチェックを読んでください。レイアウトのように引用では表せないことを期待に書いたときは、`cache_judge: always`で毎回ジャッジに判定させます。

ほかのターゲットのテストも、呼び出しを送り直したり操作をやり直したりして再生します。

タスクに書かれた値や、名前のようにテスターが考えた値は、再生でもう一度入力します。画面に表示されたコードや日付のように、テスターが画面から読み取った可能性のある値は、その実行に固有の値です。そのステップは値を保存せずに記録し、再生はそこでテスターに引き継ぎます。

記録はタスク、期待、開始URLに結びついていて、どれかが変われば再生しません。シークレットはプレースホルダーのまま、`targets.browser.url`と同じホストのURLはパスとして保存するため、あるホストで作った記録を別のホストで再生できます。記録するのはステップであってモデルではないので、あるモデルで記録したテストを別のモデルで再生できます。記録が変わったときだけ書き込むので、コミットした記録は再生しているあいだ変更されません。ペルソナのテストは毎回違う道をたどるためのものなので、`cache`は指定できません。

| `cache_mode` | 再生 | 記録 | 記録が合わなくなったとき |
|---|---|---|---|
| `auto` | する | 通った実行で記録が変わるとき | テスターが続ける |
| `read` | する | しない | テスターが続ける |
| `strict` | する | しない | モデルを使わずに`blocked`（`stopped: stale`）にする |
| `refresh` | しない | 通った実行 | |

記録ファイルをコミットし、CIでは`strict`で実行してください。記録が合わなくなったとき、誰かが記録し直すまで毎回テスターの費用を払うのではなく、テストを失敗させるためです。記録し直すのは、変更を人が確かめられる場所で`auto`を使って行います。値を保存せずに記録したステップはアプリケーションの変更ではないので、`strict`でもテスターに引き継ぎます。

## ログインした状態で始める

ログインしたユーザーの操作をテストするとき、テスターに毎回ログインさせる必要はありません。[browserアクション](/ja/reference/actions/browser)の決定的なステップでログインし、その`save_storage_state`でログイン状態を保存して、そのファイルを`targets.browser.storage_state`に指定します。agentのブラウザは、そのCookie（`HttpOnly`のものも含む）とlocalStorageを読み込んで起動し、テスターはログインした状態で`targets.browser.url`から始めます。

```yaml
name: Orders
actions:
  browser: github.com/mozership/probe-browser@<commit SHA>
  agent: github.com/mozership/probe-agent@<commit SHA>
secrets:
  - ANTHROPIC_API_KEY
  - TEST_EMAIL
  - TEST_PASSWORD
vars:
  email: "{{TEST_EMAIL}}"
  password: "{{TEST_PASSWORD}}"
jobs:
- name: orders
  steps:
  - name: Sign in
    id: login
    uses: browser
    with:
      actions:
        - name: navigate
          url: https://staging.example.com/login
        - name: type
          selector: "#email"
          value: "{{vars.email}}"
        - name: type
          selector: "#password"
          value: "{{vars.password}}"
        - name: click
          selector: "button[type='submit']"
        - name: wait_visible
          selector: "#dashboard"
        - name: save_storage_state
          id: state
    test: res.code == 0
    outputs:
      state: res.filepaths.state

  - name: A signed-in user cancels an order
    uses: agent
    with:
      targets:
        browser:
          url: https://staging.example.com/orders
          storage_state: "{{outputs.login.state}}"
      task: Cancel the most recent order.
      expect: The order shows as cancelled, and the list no longer offers to cancel it.
    timeout: 5m
    test: res.verdict == "pass"
```

ファイルは[Playwrightのstorage state](https://playwright.dev/docs/auth)と同じ形式なので、Playwrightが保存したファイルも使えます。ブラウザは最初のページを開く前にCookieを読み込み、localStorageに項目があるオリジンごとにページを開いて書き込みます。これらのページにはブラウザの中で空のページを返すので、サーバーには届かず、アプリケーションのスクリプトも実行せず、`res.metrics`にも数えず、`allow_hosts`に入れる必要もありません。ファイルがない場合や、`cookies`と`origins`のリスト（空でもよい）を持つstorage stateでない場合は、ブラウザを起動する前にステップが失敗します。保存するステップが失敗したときや、`save_passkeys`が書くファイルを代わりに渡したときがこれに当たります。

モデルにはファイルを渡さず、モデルが見るのはページに表示された内容だけです。Cookieを使えばそのユーザーとしてログインできるので、ファイルはバージョン管理に入れず、CIでアップロードするファイルにも含めないでください。ログインには期限があるので、ファイルはコミットせず、同じ実行の中で保存してください。

## シークレット

モデルには、シークレットの場所が`{secret:NAME}`と見えます。モデルがプレースホルダーを入力すると、ブラウザには実際の値を渡します。ページからモデルに見せる内容とアクションが返す内容では、それぞれの値を大文字小文字を問わずプレースホルダーに置き換えて戻します。アプリケーションがメールアドレスを小文字で表示することがあるためです。指定されていないシークレットのプレースホルダーは、入力する文字列ではなく、モデルに伝えるエラーになります。

## CIでの実行

- ランナーにChromeかChromiumをインストールし、`headless: true`のままにします。
- APIキーはCIのシークレットから設定し、ワークフローの`secrets`に書きます。
- `evidence_dir`をアーティファクトとしてアップロードすると、失敗したテストのレポートとスクリーンショットを読めます。
- `cache`を指定したテストは`cache_mode: strict`で実行します。記録とチェックの両方が合っているあいだはモデルをまったく使わず、記録だけが合っているときは判定だけを頼みます。
