# Consistencyアクション

`consistency`アクションは、同時に動いたステップがサービスから見たものを検査します。各操作が開始から終了までのどこかの時点で効いたとして、レジスタやカウンタといったモデルが1つだけあれば、観測したすべての結果を返せる並び順が存在するかを確かめます。これを線形化可能性（linearizability）と呼びます。古いキャッシュ、遅れたレプリカ、失われた更新、二重に成立した予約のように、呼び出しが重なったときにだけ現れ、応答を1つずつテストしても見つからない不具合を見つけるのに使います。

サービスを呼ぶステップは[`history`](/ja/reference/yaml-configuration#history)で各試行を記録します。それらのジョブを`needs`にしたジョブで`consistency`のステップに履歴を渡して検査します。

## 基本的な構文

2つのジョブが値を書き込み、3つ目のジョブが読み込みます。4つ目のジョブは、読み込んだ値が「書き込みがある順に置き換えていった1つの値」から得られたものかを検査します。

```yaml
jobs:
- name: Writer A
  id: writer-a
  repeat:
    count: 20
  steps:
  - name: Write a
    uses: http
    with:
      url: http://localhost:8080
      put: /settings
      headers:
        content-type: application/json
      body:
        name: a-{{ repeat_index }}
    test: res.code == 200
    history:
      name: settings
      op: write
      value: a-{{ repeat_index }}
      ok: res.code == 200
- name: Writer B
  id: writer-b
  repeat:
    count: 20
  steps:
  - name: Write b
    uses: http
    with:
      url: http://localhost:8080
      put: /settings
      headers:
        content-type: application/json
      body:
        name: b-{{ repeat_index }}
    test: res.code == 200
    history:
      name: settings
      op: write
      value: b-{{ repeat_index }}
      ok: res.code == 200
- name: Reader
  id: reader
  repeat:
    count: 40
  steps:
  - name: Read
    uses: http
    with:
      url: http://localhost:8080
      get: /settings
    test: res.code == 200
    history:
      name: settings
      op: read
      value: "{{ res.body.name }}"
      ok: res.code == 200
- name: Verify
  needs: [writer-a, writer-b, reader]
  always: true
  steps:
  - name: The settings act as one value
    uses: consistency
    with:
      model: register
      history: "{{ histories.settings }}"
```

各ジョブは`repeat`の回数だけ実行されるので、3つのジョブの呼び出しが重なります。検査するジョブには`always: true`を付けます。タイムアウトした操作があるとそのジョブは失敗しますが、履歴を検査する価値が最も高いのはまさにそのときだからです。

## パラメータ

| キー | 必須 | デフォルト | 説明 |
|---|---|---|---|
| `model` | はい | | サービスが何として振る舞うべきか。`register`、`counter`、`set`のいずれか。[モデル](#モデル)を参照 |
| `history` | はい | | 検査する履歴。`histories`が返すもの: `"{{ histories.<name> }}"` |
| `initial` | いいえ | モデルによる | 操作の前の値。レジスタは`null`、カウンタは`0`、集合は`[]` |
| `time_limit` | いいえ | `1m` | 検査にかけてよい時間。`30s`のような期間で指定 |

## レスポンス

| フィールド | 型 | 説明 |
|---|---|---|
| `res.result` | String | `ok`。このアクションのステップは、履歴がありえるものだったときだけ成功するため |
| `res.operations` | Integer | 検査した操作の数 |
| `res.keys` | Integer | 操作を分けて検査したキーの数。キーがなければ`1` |
| `req.model` | String | 指定したモデル |
| `req.operations` | Integer | 渡された操作の数 |
| `status` | Integer | `0` |

このアクションのステップに`test`は要りません。履歴がどの順でもありえないとき、ステップは`test`がfalseになったときと同じく種類`check`で失敗し、1つの順に並べられない操作を示します。示すのは、検査が見つけた最も長い順と、その次に来られなかった操作です。

`time_limit`のうちに答えが出なかったときも、同じ種類で失敗します。長すぎて検査できない履歴は、正しいと示された履歴ではないためです。カウンタや集合の1つのキーで、終わらなかった操作が12を超えたときも同じです。それぞれが効いたかどうかわからないので、カウンタや集合が取りうる値は1つごとに倍になり、どんな時間の上限でも足りなくなるためです。レジスタは、どれが効いても値は1つなので、いくつあっても検査します。

履歴を検査できないときは、アクションのエラーとして失敗します。モデルにない操作、評価できなかった値、カウンタに文字列を足すようにモデルが受け取らない値がある場合です。

## モデル

| モデル | 操作 | 値 |
|---|---|---|
| `register` | `write`、`read` | writeが値を置き換え、readがその値を返す |
| `counter` | `add`、`read` | addが数を足し（負の数も可）、readが合計を返す。数はJSONが書く10進数として厳密に足すため、`0.1`と`0.2`を足した後の`0.3`の読み取りは成り立ち、浮動小数点数で足すと得られる`0.30000000000000004`は成り立ちません |
| `set` | `add`、`remove`、`read` | addが値を入れ、removeが取り出し、readが値をリストで返す（順は問わない） |

値はJSONとして比べます。`1`と`1.0`は同じで、キーの順が違うだけのオブジェクトも同じです。`NaN`のようにJSONにできない値は検査できません。

## 操作の記録のされ方

ステップの`history`は、ステップの試行を1つずつ記録します。`retry`の各試行、`repeat`の各回、`iteration`の各エントリが、それぞれ1つの操作です。

- 操作はアクションが動く直前に始まり、結果が返ったときに終わります。この区間にはアクションの起動も含まれるので、実際の呼び出しより少し広くなります。区間が広いと許される並び順が増えるので、不具合を見逃すことはあっても、ない不具合を報告することはありません。
- アクションが失敗した試行やタイムアウトした試行も、効いている可能性があります。そのため、終わらなかったwrite、add、removeは「開始後のどこかの時点で効いたか、まったく効かなかった」操作として検査します。終わったものの、サービスがエラーを返した書き込みのように`ok`がfalseになった操作も、同じ扱いです。
- 終わらなかったread、`ok`がfalseになったreadは値を返していないので、記録しません。
- `--read-only`や`--allow-host`のためにProbeが実行を拒否したステップは何も送っていないので、記録しません。アクションが実行した後に返した拒否は、エラーと同じく終わっていない操作として記録します。拒否したものが、リクエストを送った後のものかもしれないためです。httpアクションは、許可されていないホストへのリダイレクトを、そのもとのリクエストがサービスに届いた後に拒否します。

write、add、removeの値は試行の前に評価します。試行が終わるかどうかにかかわらず、書こうとした値はわかっているからです。readの値は試行の後に`res`から評価します。

## 例

### カウンタ

同時に入った注文が在庫を減らしても、減った分が失われないことを確かめます。

```yaml
jobs:
- name: Order
  id: order
  repeat:
    count: 20
  steps:
  - name: Take one
    uses: http
    with:
      url: http://localhost:8080
      post: /items/42/take
    test: res.code == 200
    history:
      name: stock
      op: add
      value: -1
      ok: res.code == 200
- name: Count
  id: count
  repeat:
    count: 20
  steps:
  - name: Read the stock
    uses: http
    with:
      url: http://localhost:8080
      get: /items/42
    test: res.code == 200
    history:
      name: stock
      op: read
      value: "{{ res.body.stock }}"
      ok: res.code == 200
- name: Verify
  needs: [order, count]
  always: true
  steps:
  - name: No order is lost
    uses: consistency
    with:
      model: counter
      initial: 100
      history: "{{ histories.stock }}"
```

### キーごとの値

キーごとに値を持つサービスでは、`key`で操作がどの値に対するものかを指定します。キーごとに分けて検査するので、長い履歴でも検査できるようになります。

```yaml
- name: Write a user's name
  uses: http
  with:
    url: http://localhost:8080
    put: /users/{{ vars.id }}
    headers:
      content-type: application/json
    body:
      name: "{{ vars.name }}"
  iteration:
  - id: u1
    name: a
  - id: u2
    name: b
  test: res.code == 200
  history:
    name: users
    op: write
    key: "{{ vars.id }}"
    value: "{{ vars.name }}"
```
