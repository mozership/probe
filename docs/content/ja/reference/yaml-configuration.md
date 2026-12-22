# YAML設定リファレンス

Probeがワークフローファイルから読み取るキー、式が評価されるコンテキスト、バリデーションの規則をまとめます。

## ワークフローの構造

以下の雛形は、ワークフローファイルに書けるプロパティと、それぞれの位置を示しています。

```yaml fragment
name: string                  # 必須: ワークフロー名
description: string           # 任意: ワークフローの説明
vars:                         # 任意: ワークフロー変数
  key: value
secrets:                      # 任意: 出力で伏せる環境変数
  - NAME
defaults:                     # 任意: すべてのジョブに効く、アクションごとのwithの既定値
  http:
    url: string
actions:                      # 任意: 外部アクションに付ける名前
  name: string
outputs:                      # 任意: 実行した側に渡す値
  name: expression
jobs:                         # 必須: ジョブのリスト
  - name: string              # 必須: ジョブ名
    id: string                # 任意: ジョブID。needsから参照する
    needs: [job-id, ...]      # 任意: 依存するジョブ
    always: boolean           # 任意: 依存先のジョブが失敗しても実行する
    skipif: expression        # 任意: 真ならジョブをスキップ
    fail_fast: boolean        # 任意: 失敗したステップより後のステップをスキップ
    defaults:                 # 任意: アクションごとのwithの既定値
      http:
        url: string
    repeat:                   # 任意: ジョブを繰り返す
      count: integer
      interval: duration
      async: boolean
      warmup: integer
      test: expression        # 任意: 全回に対するアサーション
      baseline_test: expression # 任意: 以前の実行と比べるアサーション
    steps:                    # 必須: ステップのリスト
      - name: string          # 任意: ステップ名
        id: string            # 任意: ステップID。outputsをこのIDから読める
        uses: string          # 必須: アクション名、またはactionsで付けた名前
        with:                 # 任意: アクション引数
          key: value
        test: expression      # 任意: アサーション
        echo: string          # 任意: レポートに出力する文字列
        vars:                 # 任意: ステップ変数
          key: value
        outputs:              # 任意: 後続へ渡す値
          key: expression
        skipif: expression    # 任意: 真ならステップをスキップ
        wait: duration        # 任意: 実行前の待機
        timeout: duration     # 任意: ステップのタイムアウト
        iteration:            # 任意: 要素ごとにステップを繰り返す。
          - key: value        # リスト、またはリストになるテンプレート
        retry:                # 任意: 失敗時のリトライ
          max_attempts: integer
          interval: duration
          initial_delay: duration
```

`jobs`は**リスト**です。ジョブIDをキーにしたマップで書くと読み込みに失敗します。

トップレベルの`env`はありません。環境変数は`vars`を通して読みます。

## トップレベルのプロパティ

ワークフローファイルのルートには、`jobs`のほかに6つのプロパティを置きます。名前、説明、開始時点の値、そのうち表示してはいけない値、ステップが共有する`with`の値、そして外部アクションに付ける名前です。

### `name`

**型:** String（必須）
**説明:** ワークフロー名。レポートの先頭に表示されます。

```yaml
name: "API Health Check"
```

### `description`

**型:** String（任意）
**説明:** ワークフローの説明。

```yaml
description: |
  本番 API を確認します。
  - エンドポイントの死活
  - レスポンスタイム
```

### `vars`

**型:** Object（任意）
**説明:** すべてのジョブとステップから`vars.<name>`で参照できる変数です。

環境変数が見えるのは`vars`の中だけで、変数名をそのまま書いて参照します。値は最初のジョブが始まる前に一度だけ評価されます。

```yaml
vars:
  # 環境変数を読む
  api_url: "{{API_URL}}"

  # デフォルト付き
  timeout: "{{REQUEST_TIMEOUT ?? '30s'}}"

  # 読み込み時に計算する
  run_id: "{{random_str(8)}}"

  # ネストした値も書ける
  auth:
    user: "{{API_USER}}"
```

varは、`probe --var api_url=http://localhost:8080 workflow.yml`のようにワークフローの実行時に与えることもできます。与えた値はここに書いた値の代わりにそのまま使われ、それを読む他のvarもその値を読みます。[`--var`](/ja/reference/cli-reference#--var)と、環境にない変数をファイルから読む[`--env-file`](/ja/reference/cli-reference#--env-file)を参照してください。

ステップの式から環境変数を直接読むことはできません。式のコンテキストに`env`は存在しないため、`vars`に置いて`vars.<name>`で参照します。

ある変数から別の変数を`vars.<name>`で参照できます。参照先がブロックのどこに書かれていても構いません。各変数は参照している変数の後に評価されるため、ランダムなパスワードのように一度だけ計算される値は、それを使って組み立てたどの変数でも同じになります。

```yaml
vars:
  http_port: "{{HTTP_PORT ?? '18080'}}"
  base: "http://localhost:{{vars.http_port}}"
  password: "{{PASSWORD ?? random_str(24)}}"
  basic_auth: "Basic {{encode_base64('alice:' + vars.password)}}"
```

直接または他の変数を経由して自分自身を参照する変数があると、最初のジョブが始まる前に`vars: circular reference: a -> b -> a`のように経路を示すエラーでワークフローが止まります。変数でない名前は nil として読まれるので、`vars.<name> ?? 'default'`はデフォルト値になります。`vars[KEY]`のように実行時に決まるキーで`vars`を読む変数は、他のすべての変数の後に評価されます。テンプレートファイルから作る変数のように`template`を呼ぶ変数は、テンプレートが何を読むかが実行するまで分からないため、`template`を呼ばないすべての変数の後に評価されます。テンプレートが、`template`を呼ぶ別の変数のうちまだ評価していないものを読む場合は、その変数を先に評価します。両者の参照が循環していれば、ほかの変数の循環と同じくワークフローを止めます。

リストの中のテンプレートも、マップと同じくどの深さでも評価されます。`ports: ["{{vars.http_port}}"]`はポート番号を持ちます。

nil のフィールドを読む`{{nothing.here}}`のように評価できないテンプレートを持つ変数があると、最初のジョブが始まる前に終了ステータス2でワークフローが止まります。エラーには`vars.a: {{nothing.here}}: cannot fetch here from <nil>`のように変数とテンプレートが示されます。評価できなかった変数を参照する変数は評価しないため、同じエラーが重ねて出ることはありません。

### `secrets`

**型:** 文字列の配列（任意）
**説明:** Probeが表示・書き出すものに、値を出してはいけない環境変数の名前です。

```yaml
secrets:
  - API_TOKEN
  - DB_PASSWORD
vars:
  api_token: "{{API_TOKEN}}"
  db_password: "{{DB_PASSWORD}}"
```

列挙した変数の値が現れる箇所には、代わりに`<secret:NAME>`と書きます。対象は、端末のレポート、ステップ名、`echo`、失敗したステップについて表示するリクエストとレスポンス、`--verbose`の出力、アクション自身のログ、`--report`で書き出すファイルです。エラーメッセージで引用符に囲まれたときやJSONに埋め込まれたときのエスケープされた形も伏せます。ステップ、テスト、outputsは本来の値をそのまま使い、変わるのは表示だけです。

設定されていない名前や空文字列の名前は、伏せる値が無いので無視します。`1`、`ok`、`dev`のような4文字未満の値は、リクエストやレスポンスのヘッダやフィールドがその値だけを持つときのように、値全体がそれと一致する箇所でだけ伏せ、ほかの文字列の中では伏せません。現れるたびに置き換えると無関係な単語の一部まで消えて出力が読めなくなり、しかも消えた文字から値がわかってしまうためです。そうした変数ごとに一度だけ、`[WARN] the secret PIN is shorter than 4 characters, so it is masked only where it is a whole value; use a value of at least 4 characters`のような警告を標準エラー出力に出します。警告は変数の名前を示し、値は示しません。出力に出してはいけない資格情報には、もっと長い値を使ってください。

`secrets`とは別に、`Authorization`、`Proxy-Authorization`、`Cookie`、`Set-Cookie`ヘッダの値は常に`<redacted>`と表示します。ログインのステップが返し、後のリクエストで送るトークンのように、実行中に得た値は`secrets`に書けませんが、これらのヘッダのどれかで送られます。Probeはアクションがこれらの値を送る直前と受け取った時点で値を記録し、以降はアクション自身のログも含めて伏せます。`Authorization`と`Proxy-Authorization`の値は、`Bearer <token>`のトークンのようにスキームの後ろの部分も単独で記録します。そのため、トークンを返したレスポンスのように、スキームを付けずに現れたトークンも伏せます。

アクションに渡す資格情報も同じです。`with`のどの階層にあっても`password`、`key_passphrase`、`secret_access_key`、`session_token`、`credentials`の値は`<redacted>`と表示します。`dsn`や`url`に書いた`redis://user:password@host`のようなURLは、パスワードの部分だけを伏せ、それ以外はそのまま表示します。そのため、ステップに直接書いたパスワードは、`secrets`に書かなくても`--verbose`の出力やアクションのログに出ません。[embedded](/ja/reference/actions/embedded)アクションで実行するジョブファイルに書いたパスワードも、ジョブがoutputsで返したときに表示されません。こうして記録した資格情報のうち4文字未満のものは、短い`secrets`の値と同じ理由で、ログのようなほかの文字列の中では伏せません。ただし、ヘッダやフィールドの名前で判断する箇所、URLのパスワードの部分、値全体が一致する箇所では、値の長さにかかわらず`<redacted>`と表示します。こうした値のテンプレートを評価できなかった場合、エラーには`with.password`のように値の場所を示しますが、理由は示しません。テンプレートにもエラーの文面にも資格情報が含まれうるためです。`url`がこの扱いになるのは、`redis://app:{{vars.pw}}@host`のようにテンプレートがユーザー情報の部分にある場合だけです。`url`のそれ以外の場所にあるテンプレートのエラーは表示します。

Probeが表示したり書き出したりするものに含まれるURLのパスワードも、長さやURLの出どころにかかわらず`<redacted>`と表示します。ドライバのエラーに含まれる`postgres://app:pw@db/main`や、レスポンスボディに含まれる`https://x-access-token:abc@github.com/o/r`は、`postgres://app:<redacted>@db/main`や`https://x-access-token:<redacted>@github.com/o/r`になります。パスワードとみなすのは、ユーザー情報の最初のコロンの後から、ホストの前にある最後の`@`までです。そのため、`@`を含むパスワードもすべて伏せます。エスケープしていない`/`、`?`、`#`を含むパスワードは、そこでホストが終わるとみなすため認識しません。URLの規則どおり、`%2F`、`%3F`、`%23`とパーセントエンコードして書いてください。パラメータ`password`、`passwd`、`pass`、`pwd`、`secret`、`client_secret`、`token`、`access_token`、`refresh_token`、`id_token`、`api_key`、`apikey`、`X-Amz-Security-Token`、`X-Amz-Signature`、`X-Goog-Signature`、`sig`と、上に挙げた資格情報のヘッダやフィールドと同じ名前のパラメータの値も、名前の大文字と小文字を区別せずに同じように伏せます。対象はURLのクエリと、OAuthのインプリシットフローが`#access_token=…`を返すフラグメントです。`jdbc:postgresql://db/app?user=app&password=pw`は`jdbc:postgresql://db/app?user=app&password=<redacted>`になります。パラメータの区切りは`&`のほか、JSONが書く`\u0026`、HTMLが書く`&amp;`も認識します。値は次の区切り、`#`、またはURLの後の空白か引用符で終わります。`jdbc:sqlserver://host;password=pw`のように`;`で区切ったパラメータは認識しません。ユーザー名、ホスト、ほかのパラメータ、URLの残りの部分はそのまま表示します。URLの中にある`secrets`の値は、ここでも`<secret:NAME>`と表示します。フォームのボディのように`://`や`@`がパーセントエンコードされたURLは、URLとして認識しません。

### `defaults`

**型:** Object（任意）  
**説明:** すべてのジョブのステップに効く`with`の既定値です。ジョブの[`defaults`](#defaults-1)と同じく、アクションをキーにして書きます。

ベースURLやDSNのようにどのジョブも使う接続先は、ジョブごとではなくここに一度だけ書きます：

```yaml
actions:
  db: github.com/mozership/probe-db@<commit SHA>
vars:
  user: "{{DB_USER}}"
  host: "{{DB_HOST}}"
  api_url: "{{API_URL}}"
  token: "{{API_TOKEN}}"

defaults:
  db:
    dsn: "postgres://{{vars.user}}@{{vars.host}}/app"
  http:
    url: "{{vars.api_url}}"
    headers:
      accept: application/json

jobs:
  - name: Rows
    steps:
      - name: Count users
        uses: db
        with:
          query: SELECT count(*) AS n FROM users
        test: res.rows[0].n > 0

  - name: API
    defaults:
      http:
        headers:
          authorization: "Bearer {{vars.token}}"
    steps:
      - name: List users          # 既定のurlに、両方のヘッダーを付けて送る
        uses: http
        with:
          get: /users
        test: res.code == 200
```

もっとも近くに書いた値が優先されます。ステップが`with`に書いた値、そのジョブの`defaults`、ワークフローの`defaults`の順です。オブジェクトはキーごとにマージされるので、上のステップはワークフローの`accept`ヘッダーとジョブの`authorization`ヘッダーの両方を送ります。既定値の中のテンプレートは、ステップの実行時に、そのステップの`vars`と`outputs`で評価されます。

ワークフローの`defaults`は、[embedded](/ja/reference/actions/embedded)アクションで実行するジョブファイルには適用されません。ジョブファイルは独立したファイルで、自身の`defaults`を持ちます。

### `actions`

**型:** 文字列のオブジェクト（任意）  
**説明:** ワークフローが使う[外部アクション](/ja/guide/concepts/actions#外部アクション)に付ける名前です。ステップの`uses`と、ジョブやワークフローの`defaults`のキーに、リポジトリとコミットの代わりにこの名前を書けます。

```yaml
actions:
  graphql: github.com/mozership/probe-graphql@<commit SHA>

jobs:
  - name: Countries API
    defaults:
      graphql:
        url: https://countries.trevorblades.com/graphql
    steps:
      - name: Look up Japan
        uses: graphql
        with:
          query: '{ country(code: "JP") { capital } }'
        test: res.data.country.capital == "Tokyo"
```

アクションを固定するコミットを書く場所が1か所になるので、新しいリリースへの更新は1行の変更で済みます。

- 名前に使えるのは英数字、`_`、`-`で、先頭は英数字です。
- `http`や`shell`のようなProbeのアクションの名前は付けられません。`uses: http`が何を実行するかは、ワークフローによって変わらないようにするためです。そのような名前を付けたワークフローは読み込みに失敗します。
- 値は`uses`と同じ形式で外部アクションを指定します。40文字のコミットSHAを付けた`github.com/<owner>/<repo>[/<dir>]@<commit>`か、`./`、`../`、`/`で始まるローカルのパスです。テンプレートは書けず、別の名前を指すこともできません。
- ステップでアクションを完全な形で書くこともでき、名前で書いた`defaults`はそのステップにも適用されます。1つの`defaults`に、名前とそれが指すアクションの両方を書くことはできません。

Probeはワークフローを読み込む時点で名前をアクションに置き換えるので、それ以降の処理はすべて完全な形のアクションを扱います。特に`--allow-action`には、名前ではなくアクションを指定します。名前で許可すると、その名前が指すアクションをワークフローの側で変えられてしまうためです。

[embedded](/ja/reference/actions/embedded)アクションで実行するジョブファイルは、埋め込む側のワークフローの名前で読まれるので、そのステップと`defaults`でも名前を使えます。[名前を付けた外部アクション](/ja/reference/actions/embedded#名前を付けた外部アクション)を参照してください。

### `outputs`

**型:** 式のオブジェクト（任意）  
**説明:** 実行が、実行した側に渡す値を名前ごとに書きます。ワークフローを実行してレポートを読むプログラムなどに値を渡すためのものです。

値はステップの[`outputs`](#outputs-1)と同じく式で、すべてのジョブが終わってから評価されます。読めるのは、実行の変数である`vars`と、すべてのジョブのステップが公開した`outputs`だけです。

```yaml
name: Messages
vars:
  api_url: "{{API_URL}}"
  cursor: "0"

jobs:
  - name: Receive
    steps:
      - id: receive
        uses: http
        with:
          url: "{{vars.api_url}}"
          get: /messages?after={{vars.cursor}}
        test: res.code == 200
        outputs:
          messages: res.body.messages
          next: res.body.next

outputs:
  messages: outputs.receive.messages
  cursor: outputs.receive?.next ?? vars.cursor
```

- 実行がどう終わったかにかかわらず評価されます。ステップは`test`が成り立ったかどうかにかかわらず出力を公開します。実行の成否は終了ステータスが示します。
- 値がnilになる出力は渡されません。公開しなかったステップから`?.`で読んだ場合などです。
- 評価できない出力も渡されません。公開しなかったステップのフィールドを読んだ場合などです。その理由を警告しますが、どのステップも公開しなかった値を読む出力で、失敗やスキップ、[`--job`](/ja/reference/cli-reference#--job)での絞り込みにより最後まで実行されなかったジョブがある場合は、それが理由でありうるので警告しません。どちらも実行の結果は変えません。
- 式のない出力や、解析できない式の出力があると、最初のジョブの前に終了ステータス2で実行が止まります。
- 値は`json`レポートの`outputs`に書き出されます。レポートのほかの部分と同じく、[`secrets`](#secrets)の値とURLのパスワードは伏せられますが、`password`のような名前だけを理由に伏せられる値はありません。NaNのようにJSONで表せない値は、そのテキストとして書き出されます。[`--report`](/ja/reference/cli-reference#--report)を参照してください。

ステップの`outputs`はそのままで、ここに書いたものだけが実行の外に渡されます。

## ジョブ

`jobs`はジョブ定義のリストです。ジョブは順に実行するステップをまとめ、依存先を宣言します。

### ジョブのプロパティ

ジョブの定義では以下のプロパティを指定します。

| プロパティ | 型 | 必須 | 説明 |
|---|---|---|---|
| `name` | String | 必須 | ジョブ名。テンプレート式が使えます |
| `id` | String | 任意 | 他ジョブの`needs`から参照する識別子。省略時は自動採番されます |
| `needs` | Array | 任意 | 先に完了している必要があるジョブのID |
| `always` | Boolean | 任意 | `needs`のジョブが失敗していても、それらが終わり次第実行する |
| `steps` | Array | 必須 | 実行するステップ |
| `skipif` | Expression | 任意 | 真ならジョブ全体をスキップ |
| `fail_fast` | Boolean | 任意 | 失敗したステップより後のステップをスキップ |
| `defaults` | Object | 任意 | アクション名をキーとした`with`の既定値 |
| `repeat` | Object | 任意 | ジョブを繰り返す |

ジョブに`if`、`continue_on_error`、`timeout`はありません。失敗の後にも実行したいジョブには[`always`](#always)を付けます。

ジョブの`name`のテンプレートが読めるのは`vars`と`outputs`だけです。名前はジョブの開始時に評価されるので、`outputs`には、`needs`のジョブなど、それより前に終わったジョブが公開したものが入っています。`{{res.code}}`のように読めない名前を使うと、ジョブは実行されません。

```yaml
vars:
  env: staging

jobs:
  - name: Sign up
    id: signup
    steps:
      - uses: http
        id: user
        with:
          post: /users
        test: res.code == 201
        outputs:
          name: res.body.name

  - name: "Orders of {{outputs.user.name}} on {{vars.env}}"
    needs: [signup]
    steps:
      - uses: http
        with:
          get: /orders
        test: res.code == 200
```

#### `needs`

依存のないジョブは並列に開始します。`needs`が参照するのはジョブの**ID**なので、依存される側には明示的な`id`が必要です。

```yaml
jobs:
  - id: setup
    name: Setup
    steps:
      - name: Prepare
        uses: hello
        echo: "ready"

  - name: Test
    needs: [setup]
    steps:
      - name: Run
        uses: hello
        echo: "testing"
```

#### `always`

ジョブは、`needs`に書いたジョブが失敗したとき、または同じ理由でスキップされたときにスキップされます。`always: true`を付けたジョブは、`needs`のジョブがどう終わったかにかかわらず、すべてが終わり次第実行されます。他のジョブが作ったものを片付けるジョブに必要な動作です。これがないと、失敗した実行はテスト用のデータベースやファイルを残し、次の実行はそれらが残っているために失敗します。

```yaml
actions:
  db: github.com/mozership/probe-db@<commit SHA>
vars:
  admin_dsn: "{{ADMIN_DSN}}"
  test_dsn: "{{TEST_DSN}}"

jobs:
  - id: setup
    name: Setup
    steps:
      - name: Create the test database
        uses: db
        with:
          dsn: "{{vars.admin_dsn}}"
          query: CREATE DATABASE probe_test
        test: res.code == 0

  - id: tests
    name: Tests
    needs: [setup]
    steps:
      - name: Count users
        uses: db
        with:
          dsn: "{{vars.test_dsn}}"
          query: SELECT count(*) AS n FROM users
        test: res.rows[0].n > 0

  - name: Cleanup
    needs: [setup, tests]
    always: true
    steps:
      - name: Drop the test database
        uses: db
        with:
          dsn: "{{vars.admin_dsn}}"
          query: DROP DATABASE IF EXISTS probe_test
        test: res.code == 0
```

- このジョブも`needs`のすべてのジョブを待ちます。繰り返すジョブは全回の実行を待ちます。片付ける対象を作るジョブはすべて`needs`に書き、それらと並行して走らないようにします。
- 実行全体の成否は変わりません。`always`が変えるのはどのジョブが走るかであり、終了ステータスではありません。
- 失敗またはスキップされたジョブが公開しなかったoutputはnilとして読まれます。`DROP DATABASE IF EXISTS`のように、それがなくても動くステップを書きます。
- `always`を付けたジョブを`needs`に書いたジョブは、他のジョブに対してと同じく、そのジョブの結果に従います。
- `skipif`は引き続き有効です。両方を書いたジョブは、式が真ならスキップされます。

#### `skipif`

ブール式です。真と評価されるとジョブをスキップします。

```yaml
vars:
  environment: "{{ENVIRONMENT}}"
  api_url: "{{API_URL}}"

jobs:
  - name: Production only
    skipif: vars.environment != "production"
    steps:
      - name: Check
        uses: http
        with:
          method: GET
          url: "{{vars.api_url}}/health"
        test: res.code == 200
```

#### `fail_fast`

ジョブのステップは順番に実行され、前のステップが失敗していても次のステップは実行されます。これは、それぞれが別のことを確かめていて、レポートに1行ずつ残す価値があるステップに向いています。一方、後のステップが前のステップの作ったものを使う場合、後のステップは前の失敗が原因で失敗し、本当に見るべき1つの失敗が、そこから派生した失敗に紛れて見分けにくくなります。`fail_fast: true`を付けると、失敗したステップより後のステップは実行されず、スキップとして報告されます：

```yaml
actions:
  db: github.com/mozership/probe-db@<commit SHA>
jobs:
  - name: Orders
    fail_fast: true
    defaults:
      db:
        dsn: "file:./orders.db"
    steps:
      - name: Create the table
        uses: db
        with:
          query: CREATE TABLE IF NOT EXISTS orders (id INTEGER PRIMARY KEY, total INTEGER)
        test: res.code == 0

      - name: Insert an order          # テーブルを作れなかったときはスキップ
        uses: db
        with:
          query: INSERT INTO orders (total) VALUES (?)
          params: [100]
        test: res.rows_affected == 1
```

- ステップが失敗するのは、`test`が偽のとき、アクションがエラーを返したとき、レスポンスが契約に違反したときです。`test`がなく何にも検査されないステップは失敗しないので、何も止めません。
- スキップされたステップは`wait`を待たず、`outputs`も公開しません。
- [`iteration`](#iteration)の残りのエントリも、どれかが失敗した時点でスキップされます。
- [`repeat`](#repeat)を付けたジョブは、実行のたびにやり直します。失敗によってスキップされるのは、その回の残りのステップだけです。ステップが実行されなかった回は、そのステップの成功にも失敗にも数えず、`1/3 success (33.3%), 2 skipped`のように別に示します。
- 他のジョブには影響しません。失敗したジョブ一般と同じく、[`needs`](#needs)を通した影響だけがあります。後片付けのように失敗の後にも実行したいステップは、[`always`](#always)を付けたジョブに書きます。

#### `defaults`

ジョブ内の該当アクションを使うステップの`with`にマージされる既定値です。ステップ側の指定が優先され、ここでの指定は、すべてのジョブが共有する[ワークフローの`defaults`](#defaults)より優先されます。キーはステップが`uses`に書くものです。組み込みアクションの名前、完全な形の外部アクション、[`actions`](#actions)で付けた名前のどれかです。

```yaml
vars:
  api_url: "{{API_URL}}"
  token: "{{API_TOKEN}}"

jobs:
  - name: API checks
    defaults:
      http:
        url: "{{vars.api_url}}"
        headers:
          authorization: "Bearer {{vars.token}}"
          accept: application/json
    steps:
      - name: Health
        uses: http
        with:
          get: /health        # 既定のurlからの相対パス
        test: res.code == 200
```

`http`アクションはメソッドの指定が必須です。`method`を明示するか、`get` / `post` / `put` / `delete` / `patch`といった省略記法を使います。省略記法の値は完全なURLか、`url`からの相対パスです。

```yaml
      - name: Explicit method
        uses: http
        with:
          url: "{{vars.api_url}}/health"
          method: GET
```

#### `repeat`

`repeat`はジョブ全体を一定の間隔で繰り返します。この指定でテストを繰り返し実行すると、監視として使えます。

| プロパティ | 型 | 必須 | 説明 |
|---|---|---|---|
| `count` | Integer | 必須 | 実行回数。上限は`PROBE_MAX_REPEAT_COUNT`（既定10000） |
| `interval` | Duration | 任意 | 1回の実行が終わってから次を始めるまでの待ち時間。`async`のときは、1回の実行を始めてから次を始めるまでの間隔で、必須 |
| `async` | Boolean | 任意 | 前の実行の終わりを待たずに次の実行を始める |
| `warmup` | Integer | 任意 | `count`の前に行う実行の回数。どの集計にも含めない。`count`との合計が`PROBE_MAX_REPEAT_COUNT`の上限を受ける |
| `test` | Expression | 任意 | すべての回が終わった後に、各ステップの回の集計に対して評価する。指定した場合は、これだけでジョブの成否が決まる。[全回に対するテスト](#全回に対するテスト)を参照 |
| `baseline_test` | Expression | 任意 | すべての回が終わった後に、各ステップの回の集計と、[`--baseline`](/ja/reference/cli-reference#--baseline)で指定した実行の集計に対して評価する。指定がなければスキップする。[以前の実行と比べるテスト](#以前の実行と比べるテスト)を参照 |

```yaml
vars:
  api_url: "{{API_URL}}"

jobs:
  - name: Poll until ready
    repeat:
      count: 10
      interval: 5s
    steps:
      - name: Check
        uses: http
        with:
          method: GET
          url: "{{vars.api_url}}/status"
        test: res.code == 200
```

`warmup`の回は最初に行います。`interval`と`async`も含めてほかの回と同じように実行しますが、結果には含めません。ステップが失敗してもジョブは失敗しません。ただし、名前を評価できないなどジョブを開始できない場合は、ほかの回と同じく`warmup`の回でも失敗します。成否の回数と[応答時間](/ja/reference/cli-reference#--report)は、その後の`count`回について数えます。計測する回の前に、サービスがキャッシュやコネクションプールを満たす時間を取るためのものです。

各回のステップは、同じ回の前のステップが公開した出力を読みます。`async`で複数の回が同時に動く場合も同じです。後続のジョブは、それぞれの出力について、最後にそれを公開した回の値を読みます。そのため、最後の回が飛ばしたステップの出力は、その前の回の値になります。

##### 全回に対するテスト

`repeat.test`がなければ、ステップが失敗した回が1回でもあるとジョブは失敗します。`repeat.test`は、すべての回が終わった後に各ステップの回の集計に対して評価され、これだけでジョブの成否が決まります。

```yaml
vars:
  api_url: "{{API_URL}}"

jobs:
  - name: Search
    repeat:
      count: 100
      interval: 100ms
      warmup: 5
      test: steps.search.success_rate >= 0.99 && steps.search.rt.p95 < 0.3
    steps:
      - name: Search by keyword
        id: search
        uses: http
        with:
          url: "{{vars.api_url}}"
          get: /search?q=probe
        test: res.code == 200
```

式からは、ワークフローの変数`vars`と、ジョブの各ステップの回の集計`steps`を読めます。`steps`のキーはステップの`id`で、`id`のないステップは`step_0`のように番号で指定します。

| フィールド | 型 | 説明 |
|---|---|---|
| `runs` | Integer | 数えた回数。`success`、`failure`、`skipped`の合計 |
| `success` | Integer | ステップが成功した回数。ステップ自身の`skipif`でスキップされた回を含む |
| `failure` | Integer | テストが失敗した回数と、アクションがエラーを返した回数の合計 |
| `skipped` | Integer | ステップが実行されなかった回数。[`fail_fast`](#fail_fast)のジョブで前のステップが失敗した回と、[`iteration`](#iteration)に要素がなかった回 |
| `success_rate` | Float | `success`を`runs`で割った値。0から1 |
| `rt` | Object | アクションが時間を返した回の所要時間。`rt.sec`と同じく秒単位で、`min`、`mean`、`p50`、`p90`、`p95`、`p99`、`max`を持つ。時間を返した回がなければ`nil` |

パーセンタイルは、レポートの[応答時間](/ja/reference/cli-reference#--report)と同じく最近接順位法によるものです。`warmup`の回はどれにも数えません。[`iteration`](#iteration)のあるステップは、すべての要素の回をまとめて数えます。

`repeat.test`を指定すると、各回の結果は数えるだけになり、それ自体では何も失敗させません。

- ステップが失敗した回があってもジョブは失敗しません。ステップは成功として報告し、失敗した回は`repeat`の回数に数えます。
- テストが真ならジョブは成功し、偽のとき、評価できないとき、真偽値でないときは失敗します。偽のときは、ステップのテストと同じく、どの条件が偽だったかと、比べた値を示します。
- 終了ステータスはテストの結果で決まります。テストが失敗すれば、各回が何で失敗したかに関係なく1です。
- 数える回をすべて[`skipif`](#skipif)がスキップしたジョブはスキップとなり、テストは評価しません。一部の回だけをスキップした場合は、実行した回に対してテストを評価します。

##### 以前の実行と比べるテスト

`repeat.baseline_test`は、各回を以前の実行（[`--baseline`](/ja/reference/cli-reference#--baseline)で指定したレポート）と比べます。すべての回が終わった後、`repeat.test`の次に評価します。`repeat.test`が読めるものに加えて、`baseline.steps`の下で、以前の実行における同じジョブのステップを`id`で読めます。

```yaml
vars:
  api_url: "{{API_URL}}"

jobs:
  - name: Search
    repeat:
      count: 100
      warmup: 5
      test: steps.search.success_rate >= 0.99
      baseline_test: steps.search.rt.p95 < baseline.steps.search.rt.p95 * 1.2
    steps:
      - name: Search by keyword
        id: search
        uses: http
        with:
          url: "{{vars.api_url}}"
          get: /search?q=probe
        test: res.code == 200
```

レポートに記録される項目が少ないので、`baseline.steps`の下のステップは`steps`の下より少ないフィールドを持ちます。

| フィールド | 型 | 説明 |
|---|---|---|
| `runs` | Integer | 数えた回数 |
| `success` | Integer | ステップが成功した回数 |
| `success_rate` | Float | `success`を`runs`で割った値。0から1 |
| `rt` | Object | ステップの所要時間。レポートの応答時間から取り、秒単位で`steps`の下と同じフィールドを持つ。時間がなければ`nil` |

ジョブは`id`が同じジョブと、ステップは`id`が同じステップと対応させます。[`iteration`](#iteration)のあるステップは、レポートでは同じ`id`の複数のステップになります。`runs`と`success`はそれらの合計ですが、時間はパーセンタイルからまとめられないので、`rt`は`nil`になります。

`--baseline`を指定しなかったとき、テストが`baseline.steps`の下で読むステップが以前の実行にないとき、`rt`の下で読む時間がないときは、テストをスキップし、ジョブはこのテストでは失敗しません。そのため、同じワークフローを`--baseline`の有無にかかわらずそのまま実行できます。スキップしたときは、`skipped: the baseline has no step search`のように理由を示します。以前の実行にテストが読むものがあるかを実行前に判断できるのは、ステップとフィールドが式に直接書かれているときだけです。そのため、`baseline.steps[vars.id]`のように実行時に決まるキーでステップやフィールドを読むテストは、ワークフローを読み込む時点で拒否し、終了ステータス2で終わります。

評価した場合は、テストが成り立つときだけジョブは成功し、終了ステータスは`repeat.test`と同じくテストの結果で決まります。各回の失敗の扱いは変えません。`repeat.test`がなければ、ステップが失敗した回があるとジョブは失敗します。`baseline`を読めるのはこのテストだけです。`baseline.steps`にないステップやフィールドを読む`baseline_test`は、`probe check`が報告します。

## ステップ

ステップは1回のアクション呼び出しと、その周辺の指定から成ります。実行するかを決める条件、成功したかを決めるテスト、後続のステップに残す出力です。

### ステップのプロパティ

ステップの定義では以下のプロパティを指定します。

| プロパティ | 型 | 必須 | 説明 |
|---|---|---|---|
| `uses` | String | 必須 | 実行するアクション。`http`、`shell`などの組み込みアクションか、[外部アクション](/ja/guide/concepts/actions#外部アクション) |
| `name` | String | 任意 | ステップ名 |
| `id` | String | 任意 | このステップの`outputs`の名前空間になる識別子 |
| `with` | Object | 任意 | アクション引数 |
| `test` | Expression | 任意 | アサーション。偽ならステップは失敗します |
| `echo` | String | 任意 | レポートに出力する文字列 |
| `vars` | Object | 任意 | ステップ内だけの変数 |
| `outputs` | Object | 任意 | 後続のステップやジョブへ渡す値 |
| `skipif` | Expression | 任意 | 真ならステップをスキップ |
| `wait` | Duration | 任意 | 実行前の待機時間 |
| `timeout` | Duration | 任意 | ステップのタイムアウト（既定5m）。その時点で実行中のアクションは停止され、ステップは失敗する |
| `iteration` | Array またはテンプレート | 任意 | 要素ごとにステップを繰り返す。値は`vars`から参照します |
| `retry` | Object | 任意 | 失敗時のリトライ |
| `history` | Object | 任意 | 各試行を履歴の操作として記録する。[`history`](#history)を参照 |

キーは`action`ではなく`uses`、条件は`if`ではなく`skipif`です。

`steps`の要素には、[`include`](#include)で他のファイルのステップを取り込むこともできます。

#### `outputs`

後続のステップやジョブへ渡す値です。`outputs.token`のように名前で読めます。ステップに`id`があれば、`outputs.auth.token`のように`id`からも読めます。ほかのステップが同じ名前を公開する場合は、それぞれの値を読めるようにステップに`id`を付けてください。そのステップ自身の`test`と`echo`からも読めます。[`retry`](#retry)では、各試行の`test`がその試行の値を読みます。

値はテンプレートではなく式なので、波カッコは書きません。

```yaml
steps:
  - name: Log in
    id: auth
    uses: http
    with:
      url: "{{vars.api_url}}/login"
      method: POST
    test: res.code == 200
    outputs:
      token: res.body.access_token
      user_id: res.body.user.id
```

後続からはステップIDで名前空間を指定するか、出力名だけで参照します。

```yaml
      headers:
        Authorization: "Bearer {{outputs.auth.token}}"
        X-User: "{{outputs.user_id}}"
```

ハイフンを含むIDは式の識別子として解釈できないため、ブラケットで参照します。

```yaml
    echo: "{{outputs['create-user'].user_id}}"
```

#### `retry`

`retry`は、テストが通るか試行回数を使い切るまで、そのステップだけを繰り返します。

| プロパティ | 型 | 必須 | 説明 |
|---|---|---|---|
| `max_attempts` | Integer | 必須 | 試行回数。1以上で、上限は`PROBE_MAX_ATTEMPTS`（既定10000） |
| `interval` | Duration | 任意 | 試行間隔 |
| `initial_delay` | Duration | 任意 | 最初の試行前の待機 |

```yaml
steps:
  - name: Flaky endpoint
    uses: http
    with:
      method: GET
      url: "{{vars.api_url}}/slow"
    test: res.code == 200
    retry:
      max_attempts: 3
      interval: 2s
```

#### `iteration`

要素ごとにステップを繰り返します。各要素のキーは`vars`から参照できます。

```yaml
steps:
  - name: Check {{vars.path}}
    uses: http
    iteration:
      - path: /health
      - path: /metrics
      - path: /version
    with:
      method: GET
      url: "{{vars.api_url}}{{vars.path}}"
    test: res.code == 200
```

`iteration`には、ワークフローに書いたリストの代わりに、オブジェクトのリストになるテンプレートを1つ書けます。テンプレートはステップに到達した時点で、ワークフローとステップの`vars`、それまでに公開された`outputs`を使って評価されます。そのため、ファイルに置いたケースや、前のステップで取得した値を要素にできます：

```yaml
steps:
  # ファイルのケースごとに1回実行。ケースはワークフローを変えずに増やせる
  - name: "{{vars.name}} can sign in"
    uses: http
    iteration: "{{ parse_json(file('testdata/users.json')) }}"
    with:
      post: /login
      body:
        user: "{{vars.name}}"
        password: "{{vars.password}}"
    test: res.code == 200

  - name: List orders
    id: orders
    uses: db
    with:
      query: SELECT id, total FROM orders WHERE status = 'open'
    test: res.code == 0
    outputs:
      rows: res.rows

  # 上のステップが読んだ行ごとに1回実行
  - name: "Order {{vars.id}} has a total"
    uses: http
    iteration: "{{ outputs.orders.rows }}"
    with:
      get: "/orders/{{vars.id}}"
    test: res.body.total == vars.total
```

- 値は`{{ }}`のテンプレート1つだけです。前後に文字があるもの、テンプレートが2つあるものは文字列になってしまうため、ワークフローの読み込みに失敗します。
- 各要素はオブジェクトで、そのキーをステップが`vars`として読みます。文字列のリストなど、それ以外のリストはステップを失敗させます。`"{{ map(vars.paths, ({path: #})) }}"`のように`map`でオブジェクトに変換してください。
- 評価できないテンプレート、リストにならないテンプレートは、ステップを実行せずに失敗させます。
- 要素のないリストはステップをスキップし、スキップとして報告します。実行に使う値がないためです。空のリスト`[]`として書いた`iteration`は、`iteration`のないステップと同じく1回実行します。
- 要素はそのまま使われます。要素の値に書いた`{{ }}`は評価されません。ステップ自身の`vars`は、テンプレートのために評価され、さらに要素ごとにも評価されます。ワークフローに書いたリストの要素ごとに評価されるのと同じです。`random_str`を呼ぶvarは、そのたびに別の値になります。
- `iteration`が受け取れる要素は1,048,576個までです。それより長いリストはステップを失敗させます。
- [`repeat`](#repeat)を付けたジョブでは、テンプレートは回ごとに評価され、回によって要素数が変わることがあります。各要素はリスト内の位置ごとに集計され、後続のステップはそれぞれ自身として集計されます。リストに要素がなかった回は、[`fail_fast`](#fail_fast)のジョブで実行されなかった回と同じく、そのステップの成功にも失敗にも数えません。

#### `history`

`history`は、ステップの各試行を、テスト対象のサービスの値に対する操作として、名前を付けて記録します。後のステップが[consistency](/ja/reference/actions/consistency)アクションで、各ジョブが見たものが何らかの順序で起こりえたかを確かめられます。

| プロパティ | 型 | 必須 | 説明 |
|----------|------|----------|-------------|
| `name` | String | 必須 | 操作を入れる履歴の名前。`histories.<name>`として読みます |
| `op` | String | 必須 | `read`、`write`、`add`、`remove`のいずれか |
| `value` | Any | 任意 | 書き込む値、加える値、取り除く値。試行の前に評価します。`read`では読んだ値で、結果から評価するため`res`を読めます |
| `key` | Any | 任意 | 値が何のものか。ユーザーのidなど。試行の前に評価します。キーの違う操作は別々に検査します |
| `ok` | Expression | 任意 | 操作が反映されたかどうかを結果から決める式。`res.code == 200`など。省略するとアクションが結果を返したかどうか |

```yaml
vars:
  id: "42"
jobs:
  - name: Writer
    id: writer
    steps:
      - name: Change the plan
        uses: http
        with:
          url: http://localhost:8080
          put: /users/{{ vars.id }}
          headers:
            content-type: application/json
          body:
            plan: pro
        test: res.code == 200
        history:
          name: plans
          op: write
          key: "{{ vars.id }}"
          value: pro
          ok: res.code == 200
  - name: Verify
    needs: [writer]
    always: true
    steps:
      - name: The plans act as one value each
        uses: consistency
        with:
          model: register
          history: "{{ histories.plans }}"
```

`value`と`key`のテンプレートは、与える値の型を保ちます。`"{{ res.body.count }}"`は数値になります。

試行1回が1つの操作で、始まった時刻と終わった時刻、どのジョブ、ステップ、[`repeat`](#repeat)の何回目、[`retry`](#retry)の何回目の試行だったかを持ちます。反映された操作は終わったものとします。`ok`がfalseのもの、タイムアウトしたもの、アクションが失敗したものは、反映されたかどうか分からないため、終わっていない操作として記録します。`write`、`add`、`remove`は、始まった後のいつか反映されたか、反映されなかったかのどちらかとして検査します。終わっていない`read`は何も見ていないため記録しません。評価できない`value`や`key`、真偽値にならない`ok`は、ステップを失敗させます。

ステップは、それまでに記録された履歴をすべて`histories`として読めます。名前ごとの操作のリストです。ワークフローのステップが記録する履歴は、初めから空のリストとしてあり、操作が記録されるたびに増えます。ジョブは同時に実行されるため、ほかのジョブを`needs`に並べ、[`always`](#always)を付けたジョブで読んでください。ほかのジョブがどう終わっても実行されます。[embedded](/ja/reference/actions/embedded)のジョブのステップは履歴を記録できません。

### `include`

`include`だけを持つ`steps`の要素は、指定したファイルのステップに置き換わります。大きなワークフローでは、ジョブのステップをそれぞれのファイルに分けられます。ジョブとその`needs`はワークフローのファイルに残るので、実行の順序は1か所で読めます。

```yaml fragment
name: API regression
vars:
  api_url: "{{API_URL ?? 'http://localhost:8080'}}"
defaults:
  http:
    url: "{{vars.api_url}}"

jobs:
- name: Users
  id: users
  steps:
  - include: steps/login.yml
  - include: steps/users.yml
  - name: Health
    uses: http
    with:
      get: /health
    test: res.code == 200

- name: Orders
  needs: [users]
  steps:
  - include: steps/login.yml
  - include: steps/orders.yml
```

ファイルにはステップのリストを書きます。

```yaml fragment
# steps/users.yml
- name: List users
  uses: http
  with:
    get: /users
  test: res.code == 200
- name: Create user
  id: user
  uses: http
  with:
    post: /users
  test: res.code == 201
  outputs:
    user_id: res.body.id
```

取り込んだステップは要素のあった位置に順に並び、その後はジョブのほかのステップと同じです。ワークフローとジョブの`defaults`が適用され、`outputs`はほかのステップと同じように読めます。`probe check`は、取り込んだステップで見つけた問題を、そのファイルと行で示します。

規則は次のとおりです。

- `include`には1つのファイルのパスを指定します。拡張子は`.yml`か`.yaml`である必要があります。ステップは書いた順に実行するので、ディレクトリやグロブは指定できません
- 相対パスは、Probeを実行した場所ではなく、`jobs`を書いたファイルのディレクトリから解決します
- 要素には`include`だけを書きます。取り込まれたファイルから、さらに取り込むことはできません
- ログインのステップのように、同じファイルを複数のジョブで取り込めます。ただしステップの`id`はワークフロー全体で一意である必要があるので、`id`を持つステップは1回だけ取り込むファイルに書くのがよいでしょう
- アンカーはファイルをまたいで共有されません。取り込むファイルのエイリアスは、そのファイルのアンカーを指す必要があります。共有したい値は`vars`や`defaults`に置きます
- `embedded`の`path`やローカルのアクションなど、取り込んだステップの中のほかのパスは、ステップをワークフローのファイルに書いた場合と同じように解決します

要素がファイルを取り込めないときは、最初のジョブの前に終了ステータス2で実行が止まります。

[`embedded`](/ja/reference/actions/embedded)は、ジョブファイルを1つのステップとして、渡した`vars`で実行し、`outputs`を返します。これに対して`include`は、ステップをジョブに直接書いたのと同じです。

## 式のコンテキスト

ステップの式から見えるのは次の名前だけです。

| 名前 | 型 | 説明 |
|---|---|---|
| `vars` | Object | ワークフローの変数にステップの`vars`をマージしたもの |
| `res` | Object | アクションのレスポンス |
| `req` | Object | 送信したリクエスト |
| `rt` | Object | レスポンスタイム。`rt.duration`（文字列）と`rt.sec`（秒、浮動小数点数） |
| `status` | Integer | アクションの終了ステータス。成功は`0` |
| `outputs` | Object | 先行ステップが公開した値 |
| `repeat_index` | Integer | ジョブ繰り返し時の現在のインデックス。0から始まり、`warmup`の回も数える |
| `notes` | Array | 先行ステップのアクションが人に向けて残したもの。[`notes`](#notes)を参照 |
| `histories` | Object | それまでにステップが記録した操作。履歴の名前ごと。[`history`](#history)を参照 |
| `job` | Object | ジョブのこの回のここまでの様子。`job.failed`はこのステップより前のステップが失敗したかどうか。[失敗したとき](#失敗したとき)を参照 |

このコンテキストに`env`、`jobs`、`steps`はありません。ワークフローの[`outputs`](#outputs)が読めるのは`vars`と`outputs`だけです。

### 失敗したとき

`job.failed`は、ジョブのこの回でステップが1つでも失敗するとtrueになります。
ログのように原因を探す手がかりを出すステップを、失敗したときだけ動かせます。

```yaml
name: Health with the log on failure
vars:
  api_url: "{{API_URL}}"

jobs:
  - name: Health
    steps:
      - name: Check the health
        uses: http
        with:
          method: GET
          url: "{{vars.api_url}}/health"
        test: res.code == 200
      - name: Check the version
        uses: http
        with:
          method: GET
          url: "{{vars.api_url}}/version"
        test: res.code == 200
      - name: Show the log
        skipif: "!job.failed"
        uses: shell
        with:
          cmd: cat /var/log/app.log
        test: status == 0
        echo: "{{ res.stdout }}"
```

- ステップは自分自身の失敗を見ません。`test`や`outputs`が読むのは、それより前のステップが失敗したかどうかです。
- [`iteration`](#iteration)のある回が失敗すると、それ以降の回では`true`になります。
- [`repeat`](#repeat)のジョブは、回ごとに`false`から始まります。
- [`fail_fast`](#fail_fast)のジョブでは、失敗の後のステップは`skipif`を読む前にスキップされます。`job.failed`は`fail_fast`のないジョブで使います。
- ジョブの`skipif`は、まだどのステップも動いていないので`false`を読みます。

### `notes`

アクションは、ステップの成否とは別に、人に向けたノートを残せます。
たとえばprobe-agentが試験の途中で気づいたことです。
Probeはノートをどこにも投稿しません。
投稿するのは後続のステップで、[github-notes](/ja/reference/actions/github-notes)や[slack](/ja/reference/actions/slack)のようにプルリクエストやチャットに投稿するアクションを使い、どのタイミングでどのノートを送るかをワークフローに書きます。

アクションはノートを`res.notes`に、オブジェクトのリストとして返します。

| フィールド | 型 | 必須 | 説明 |
|---|---|---|---|
| `level` | String | Yes | ノートが求める注意の度合い。`info`、`warning`、`critical`のいずれか |
| `body` | String | Yes | ノートの本文。Markdownで書き、空にはできない |
| `title` | String | No | ノートを表す1行 |

`level`はステップの成否とは独立しています。
成功したステップが`critical`のノートを残すこともあります。
リストでない`res.notes`と、上の形に合わない要素（`level`が`high`のものなど）は、警告を出したうえで除かれます。
ステップの成否は、それらが無かった場合と変わりません。

ステップは、そのステップに到達した時点で結果が確定しているすべてのステップのノートを、`notes`として読めます。
各要素には次のフィールドがあります。

| フィールド | 型 | 説明 |
|---|---|---|
| `job`、`job_id` | String | ジョブの名前とid |
| `step`、`index` | String、Integer | ステップの名前と、ジョブ内でのインデックス |
| `status` | String | ステップの結果。`passed`、`failed`、`untested`のいずれか |
| `level`、`title`、`body` | String | ノートのもの。`title`が無いノートでは`""` |
| `run` | Integer | [`repeat`](#repeat)するジョブのステップでは、ノートを取った回。`warmup`の回を除いて1から数える。それ以外のステップには無い |

要素は、ジョブが終わった順に関係なくワークフローに書かれたジョブの順に並び、ジョブの中ではステップの順、ステップの中ではアクションが返した順に並びます。
`title`と`body`では、[`secrets`](#secrets)の値と、Probeがほかの場所で隠している認証情報が、レポートと同じように伏せられます。
一方、ステップ自身の`test`や`outputs`から読む`res.notes`は、`res`のほかの値と同じく実際の値のままです。
ノートを残すアクションが無いワークフローでは、`notes`は空のリストです。

ジョブは並行して実行されるので、ステップから読めるのは、その時点で終わっているジョブのノートです。
すべてのノートを読むには、ほかのジョブを`needs`に挙げ、[`always`](#always)を付けたジョブで読みます。
こうすると、ほかのジョブの成否にかかわらずそのジョブが実行されます。

```yaml fragment
jobs:
  - name: Agent
    id: agent
    steps:
      - name: First-time shopper
        uses: agent
        with:
          targets:
            browser:
              url: https://staging.example.com/
          persona: Someone who has never used the site, on a phone
          goal: Find a gift under $30 and check out
        test: res.verdict == "pass"

  - name: Report
    needs: [agent]
    always: true
    steps:
      # すべてのノートを1件のコメントにまとめる
      - name: Comment on the pull request
        uses: github-comment
        with:
          notes: "{{ notes }}"
      # criticalのノートを1件ずつ投稿する
      - name: Post to Slack
        uses: slack
        iteration: "{{ filter(notes, .level == 'critical') }}"
        with:
          text: "*{{ vars.title }}* ({{ vars.job }} / {{ vars.step }})\n{{ vars.body }}"
```

`with`の値全体を`{{ notes }}`と書くと、リストは文字列にならず、そのまま渡ります。
`iteration`では、要素ごとに1回ずつステップが実行され、要素のフィールドを`vars`から読めます。

繰り返すジョブのステップは、最初に失敗した回のノートを残し、失敗した回が無ければ、そのステップが実行された回のうち番号が最後の回のノートを残します。
`async`で回が番号順に終わらなくても同じです。
`skipif`や、[`fail_fast`](#fail_fast)のジョブで先に失敗したことによってステップが飛ばされた回は、ノートを置き換えません。
そのステップの結果は、ジョブのすべての回が終わったときに確定します。
そのため、同じジョブのステップからはそのノートを読めず、後続のジョブからは読めます。
`repeat`が1回だけで、`warmup`も回をまたぐテストも無いジョブは、`repeat`の無いジョブと同じように実行されます。
そのノートも同じ扱いになり、`run`は付きません。

[`hello`](/ja/reference/actions/hello)のように受け取った値をそのまま`res`として返すアクションに、ノートを`notes`という名前で渡すと、そのアクション自身のノートとして再び残ります。
そうしたアクションには、別の名前で渡してください。
ノートを投稿するアクションは、受け取ったノートを自分の`res.notes`で返さないようにします。

### `http`の`res`

`res`の内容はアクションごとに異なります。`http`では以下が入ります。

| フィールド | 型 | 説明 |
|---|---|---|
| `res.code` | Integer | ステータスコード（例: `200`） |
| `res.status` | String | ステータス行（例: `"200 OK"`） |
| `res.headers` | Object | レスポンスヘッダー。キーは`Content-Type`のような正規形 |
| `res.body` | Any | レスポンスボディ。JSONならオブジェクトや配列に解析され、それ以外は文字列 |
| `res.rawbody` | String | 解析前のボディ。JSONとして解析したときに入ります |

```yaml
    test: |
      res.code == 200 &&
      res.headers["Content-Type"] contains "application/json" &&
      res.body.status == "ok" &&
      rt.sec < 1
```

他のアクションの`res`は[アクションリファレンス](/ja/reference/actions/variables)を参照してください。

## データ型

ワークフローファイルの値のうち、独自の書き方を持つものが2つあります。時間の長さと、コンテキストを参照する式やテンプレートです。

### Duration

Goのduration文字列か、秒数の数値で指定します。秒数には小数も使えます。数値はそのままでも引用符で囲んでも同じで、ステップの`timeout`と`wait`、repeatの`interval`、retryの`interval`と`initial_delay`のどれでも同じように読みます。

```yaml
timeout: "30s"
timeout: "5m"
interval: 10        # 10秒
interval: 1.5       # 1.5秒
wait: "0.5"         # 500ミリ秒
```

負の値、約292年より長い値、0より大きく1ナノ秒に満たない値はエラーになります。durationとして読めない値も同じです。0は有効な値で、待ち時間なしを表し、ステップの`timeout`では既定値のままになります。アクションの`timeout`も同じ形式で書きますが、各アクションのリファレンスに別の記載がない限り、0より大きい値が必要です。

### 式とテンプレート

**テンプレート式**は文字列の中に書き、評価結果で置き換わります。

```yaml
url: "{{vars.api_url}}/users/{{outputs.auth.user_id}}"
```

**ブール式**は波カッコなしでそのまま書きます。

```yaml
test: res.code == 200 && rt.sec < 2
skipif: vars.environment == "local"
```

`outputs`の値も式なので、波カッコは書きません。

評価できないテンプレートはエラーになり、エラーの文面が値に入ることはありません。定義されていない名前は nil として読まれエラーになりませんが、nil のフィールドを読むことや、構文として解釈できない式はエラーです。

| テンプレートの場所 | 起きること |
|---|---|
| ステップの`with`、`vars`、`name` | ステップは種類`template`で失敗し、アクションは実行されません。エラーには`with.headers.authorization`のように値の場所が示されます |
| ワークフローの`vars` | 最初のジョブの前に終了ステータス2でワークフローが止まります |
| ジョブの`name` | ジョブが失敗し、終了ステータスは2です |
| ステップの`echo` | 本文の代わりにエラーを表示し、ステップの結果は変わりません |

```yaml
# 先行するステップがoutputs.loginを出力していなければ、ステップは失敗する
headers:
  authorization: "Bearer {{outputs.login.token}}"

# 代わりの値を使う
headers:
  authorization: "Bearer {{outputs.login?.token ?? 'none'}}"
```

式の中で使える関数は[組み込み関数](/ja/reference/built-in-functions)を参照してください。

## バリデーション規則

- ワークフローには`name`が必要で、`jobs`は空でないリストである必要があります
- 各ジョブには`name`と1つ以上のステップが必要です
- 各ステップには`uses`が必要で、アクションを指している必要があります。Probeのアクション、外部アクション、`actions`で付けた名前のいずれかです。どれでもない場合は、スキップされるステップであっても、最初のジョブの前に終了ステータス2で実行が止まります
- `actions`の名前はProbeのアクションの名前であってはならず、コミットで固定した外部アクションかローカルのパスを指す必要があります
- `needs`は存在するジョブIDを指し、依存関係は循環していない必要があります
- `repeat.count`と`repeat.warmup`は0以上、`retry.max_attempts`は1以上である必要があります
- ワークフローの各出力には式が必要です

`probe check`は、受け付けないキー、解析できない式、公開される前に読む出力、どのステップも公開しない値を読むワークフローの出力とあわせて、これらをワークフローを実行せずに報告します。[CLIリファレンス](/ja/reference/cli-reference#check)を参照してください。

## ファイルのマージ

複数のファイルを別々の引数として、またはカンマ区切りで渡すと、順に連結されます。複数回定義されたトップレベルのキーは、最後のファイルの値になります。

```bash
probe base.yml production.yml
probe base.yml,production.yml
```

マージの規則は[ファイルマージ](/ja/guide/concepts/file-merging)を参照してください。大きなワークフローのステップをファイルに分けるには、マージではなく[`include`](#include)を使います。

## 関連項目

- **[CLI](/ja/reference/cli-reference)** - コマンドラインオプション
- **[組み込み関数](/ja/reference/built-in-functions)** - 式で使える関数
- **[環境変数](/ja/reference/environment-variables)** - Probeが読む環境変数
