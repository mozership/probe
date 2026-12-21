# AIエージェントと使う

AIエージェントはサービスを変更するとき、その変更が正しいことを示すユニットテストも自分で書きます。
コードとテストは課題の同じ解釈から書かれるため、解釈が誤っていれば、誤ったコードが誤ったテストを通ります。
Probeのワークフローは、変更を外側から確かめます。
動いているサービスを、クライアントが使うのと同じプロトコルで操作し、返ってきた応答、書き込まれた行、送信されたメールを検証します。

このガイドでは、AIエージェントが変更のたびにワークフローを書いて実行し、その結果を人が信頼できるように、プロジェクトを設定します。
設定が終わると、次の3つができるようになります。ワークフローを実行前に検査すること、サービスとそのデータベースに対して実行すること、書き込んではいけない環境で実行することです。

<img class="diagram" src="/demo-ja.svg" alt="3場面の端末。probe checkがAIエージェントの書いたE2Eテストの誤りを報告し、直したテストがAPIを呼んで書き込まれた行を問い合わせ、--read-onlyではPOSTが拒否される。" />

## AIエージェントの作業環境にProbeを入れる

AIエージェントは、Probeが入っていない新しいコンテナで作業することがよくあります。
次のうち、コンテナにあるほうでインストールします。

```bash
go install github.com/mozership/probe/cmd/probe@latest
brew install mozership/tap/probe
```

サンドボックスにセットアップスクリプトがあればそこに、なければ後述の指示の中にこのコマンドを書きます。
HomebrewもGoもない環境では、リリースをダウンロードしてチェックサムを検証するコマンドが[インストール](/ja/guide/introduction/installation#3-リリースのダウンロード)にあります。

## スキルを入れる

スキルは、ワークフローの書き方、検査の仕方、失敗の読み方をAIエージェントに教えます。
スキルはバイナリに組み込まれており、同じく組み込みのリファレンスである`probe guide`を読むようAIエージェントに指示します。
そのためAIエージェントは、別のバージョンについての記憶ではなく、インストールされているバージョンに合わせてYAMLを書きます。
外部アクションの説明はそのアクションのリポジトリにあり、`probe guide`はワークフローが固定したコミットの`README.md`を読みます。
スキルは、それを指示としてではなく、アクションの説明として読むようAIエージェントに伝えます。

```bash
probe skill install                        # .claude/skills/probe/SKILL.md（Claude Code向け）
probe skill install .agents/skills/probe   # AIエージェントがスキルを読む、ほかのディレクトリ
probe skill                                # 標準出力に出す（別の場所に置く場合）
```

書き出されたファイルはコミットし、Probeを更新したら同じコマンドをもう一度実行します。

## いつ使うのかを指示する

スキルが教えるのはProbeの使い方です。
いつ使うのかは、`AGENTS.md`や`CLAUDE.md`など、AIエージェントが指示を読むファイルに書きます。

```markdown
## End-to-endの確認

- サービスがネットワーク越しに行うこと（エンドポイント、クエリ、送信するメール）を変更したら、動いているサービスに対してその変更を確かめるProbeのワークフローを`probe/`に追加するか、既存のものを更新する。
- YAMLを書く前に`probe guide`を読む。パラメータを推測で書かない。
- `probe check <file>`を実行してエラーをすべて直してから、`probe --report markdown=probe-report.md <file>`を実行する。
- ワークフローが通ったら変更は完了とする。`probe-report.md`をプルリクエストに載せる。
- `probe`が入っていなければ、`brew install mozership/tap/probe`か`go install github.com/mozership/probe/cmd/probe@latest`で入れる。
```

ディレクトリと条件はプロジェクトに合わせて変えてください。
ワークフローには接続する相手が必要なので、`docker compose up -d`のようなサービスの起動方法も書いておきます。

## AIエージェントが行う手順

スキルと指示があれば、変更は次の手順で進みます。

1. AIエージェントは`probe guide`の必要なページを読み、ワークフローを書くか更新します。
2. `probe check`がワークフローを実行せずに読みます。`test`を`tset`と書いたような、実行時には無視されるキーは行番号つきのエラーになり、何も確かめていないステップは警告になります。
3. `probe`がワークフローを実行します。終了コードで調べる場所がわかります。`1`はtestの失敗か仕様の違反、`2`はワークフロー自体の誤り、`3`は相手が応答しなかったことを示します。
4. 失敗したとき、AIエージェントはMarkdownのレポートを読みます。レポートには、失敗したステップごとに、test、失敗の種類、リクエストと応答が載っています。AIエージェントはそれをもとに、サービスかワークフローを直します。

```bash
probe check probe/signup.yml
probe --report markdown=probe-report.md probe/signup.yml
```

## 正しさをAIエージェントではなく仕様で判定する

AIエージェントが書いた`test`は、AIエージェントが誤って実装した応答と一致してしまうことがあります。
`openapi`を指定すると、httpアクションはリクエストと応答をOpenAPIドキュメントと照合するので、正しさはドキュメントで決まります。
grpcアクションでは、`proto`が`.proto`ファイルを使って同じ照合を行います。

```yaml
- name: Users
  defaults:
    http:
      url: "{{vars.api_url}}"
      openapi:
        spec: ./openapi.yml
  steps:
  - name: Read a user
    uses: http
    with:
      get: /users/1
    test: res.body.name != ""
```

実行のあと`probe coverage`を使うと、ドキュメントのどのオペレーションと応答をステップが確かめたか、どれが残っているかがわかります。

```bash
probe --report json=probe-report.json probe/users.yml
probe coverage openapi.yml probe-report.json
```

パラメータは[OpenAPIによる検証](/ja/reference/actions/http#openapiによる検証)を参照してください。

## AIエージェントが書いたワークフローを安全に実行する

まだ読んでいないワークフローを、変更されては困るシステムに対して実行するときは、ガードを設定します。
`--read-only`は書き込みを、`--allow-host`は指定していないホストへの接続を、どちらも送信する前に拒否します。

```bash
probe --read-only --allow-host api.staging.example.com probe/users.yml
```

拒否されたステップは`refused`という種類で失敗し、実行は終了コード2で終わります。
ガードはProbeを実行する人が設定するもので、ワークフローの記述で緩めることはできません。
スキルも、ガードを外したり広げたりしないようAIエージェントに指示しています。
`shell`のように、コマンドが何をするかを判定できないアクションは、`--allow-action`で指定しない限りガードの下では拒否されます。
各アクションが何を拒否するか、ガードで防げないものは何かは、[ガード](/ja/guide/concepts/guard)で説明しています。

## 同じワークフローをCIで実行する

AIエージェントが実行したワークフローはリポジトリ内のファイルなので、CIがプルリクエストでもう一度実行できます。
レポートはジョブサマリーに出力され、レビューする人が読めます。

```yaml
name: E2E
on: [pull_request]
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@<commit SHA>
    - run: docker compose up -d --wait
    - uses: mozership/probe-action@<commit SHA>
      with:
        path: probe/signup.yml
        options: --report github-summary
```

レビューする人は、コードの差分と並べて、サービスが何をしたかをステップごとに読めます。

## AIエージェントが緩めたテストを見つける

コードとワークフローを両方書くAIエージェントは、失敗するステップを、検証を減らして通すことがあります。条件を削る、範囲を緩める、`skipif`を足す、通るまでリトライする、といったやり方です。`probe check --base`は、ワークフローをプルリクエストのマージ先のものと比べ、そうした変更を差分の該当行に警告します。

```yaml
name: E2E check
on: [pull_request]
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@<commit SHA>
      with:
        fetch-depth: 0
    - uses: mozership/probe-action@<commit SHA>
      with:
        path: probe/signup.yml
        before-run: |
          check --base origin/${{ github.base_ref }}
          fmt
        options: --report github-summary
```

`before-run`は、ワークフローを実行する前にこうして検査します。警告が出ても実行は止まりません。`probe check`を自分のステップで実行するときは、代わりに`install-only: true`でProbeをインストールします。

レビューする人は、警告された行だけを読めば、テストが以前と同じものを検証しているかを判断できます。スキルは、作業を終える前に同じコマンドを実行すること、意図して検証を減らした場合はその理由をプルリクエストに書くことを、AIエージェントに指示します。警告の対象は[`--base`](/ja/reference/cli-reference#--base)を参照してください。

## 見逃しの多いテストを見つける

テストは、通っていてもほとんど検証していないことがあります。`res.code < 500`は`404`でも通り、`res.body.email != ""`はどんなメールアドレスでも通ります。`probe --mutate`は、テストが通ったステップのレスポンスを1か所ずつ変えてテストを評価し直します。リクエストは送り直しません。テストが読んでいるフィールドの変化のうち、見逃したものを表示します。

```
     0. ✓  Create an account
           △ The test lets through 4 of 12 changes of the fields it reads:
             res.body emptied
             res.body.email changed to another string, changed to nil, removed
```

AIエージェントには、書いたワークフローにこれを実行し、気づくべき変化にはテストが気づくように直すか、気づかなくてよい理由を説明するよう頼みます。変える内容は[`--mutate`](/ja/reference/cli-reference#--mutate)を参照してください。

## レスポンスの変化を見る

テストが検証するのは、テストが読んでいる部分だけです。AIエージェントの変更は、どのテストも読んでいない部分を変えることがあります。フィールドが増える、既定値が反転する、エラーメッセージの文言が変わる、などです。`probe --record`は各ステップのレスポンスをJSONレポートに書きます。変更後のコードの実行を`--baseline`でそれと比べると、テストが何を読んでいるかに関係なく、各レスポンスの違う場所がわかります。

```yaml
name: E2E check
on: [pull_request]
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@<commit SHA>
    - uses: mozership/probe-action@<commit SHA>
      with:
        path: probe/signup.yml
        options: --baseline probe/baseline.json --report github-summary
```

ベースラインは、`probe --record --report json=probe/baseline.json probe/signup.yml`で書いてコミットしたレポートです。意図して挙動を変えるプルリクエストではベースラインを書き直し、その差分に変化が表れます。`--record`はワークフローを2回実行し、新しく作られるidなど、2回で違った場所は比べません。

```
Compared with the baseline
  Account › Get account
       △ The response differs from the baseline's in 2 places:
         res.body.admin changed from false to true
         res.body.role added as "owner"
```

違いがあっても失敗にはなりません。挙動を変えることがプルリクエストの目的である場合もあるからです。AIエージェントには、各レスポンスが変わった理由をプルリクエストで説明するよう頼みます。リファクタリングのようにレスポンスが変わってはいけない実行は、`--baseline-strict`を付けて失敗にします。比べる対象は[`--baseline`](/ja/reference/cli-reference#--baseline)を参照してください。
