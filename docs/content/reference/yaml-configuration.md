# YAML Configuration Reference

This page documents every key Probe reads from a workflow file, the expression context each field is evaluated in, and the validation rules that apply.

## Workflow Structure

The skeleton below shows every property a workflow file can carry and where each one belongs.

```yaml fragment
name: string                  # Required: workflow name
description: string           # Optional: what the workflow does
vars:                         # Optional: workflow variables
  key: value
secrets:                      # Optional: environment variables to hide in output
  - NAME
defaults:                     # Optional: default `with` values per action, for every job
  http:
    url: string
actions:                      # Optional: names for external actions
  name: string
outputs:                      # Optional: values a run gives whoever ran it
  name: expression
jobs:                         # Required: a list of jobs
  - name: string              # Required: job name
    id: string                # Optional: job id, used by needs
    needs: [job-id, ...]      # Optional: job dependencies
    always: boolean           # Optional: run even when a needed job failed
    skipif: expression        # Optional: skip the job when true
    fail_fast: boolean        # Optional: skip the steps after one that failed
    defaults:                 # Optional: default `with` values per action
      http:
        url: string
    repeat:                   # Optional: run the job repeatedly
      count: integer
      interval: duration
      async: boolean
      warmup: integer
      test: expression        # Optional: assertion over the runs
      baseline_test: expression # Optional: assertion against an earlier run
    steps:                    # Required: a list of steps
      - name: string          # Optional: step name
        id: string            # Optional: step id, to read its outputs through
        uses: string          # Required: action name, or a name given under actions
        with:                 # Optional: action parameters
          key: value
        test: expression      # Optional: assertion
        echo: string          # Optional: text added to the report
        vars:                 # Optional: step variables
          key: value
        outputs:              # Optional: values published for later steps
          key: expression
        skipif: expression    # Optional: skip the step when true
        wait: duration        # Optional: wait before running the step
        timeout: duration     # Optional: step timeout
        iteration:            # Optional: run the step once per entry;
          - key: value        # a list, or a template that comes to one
        retry:                # Optional: retry on failure
          max_attempts: integer
          interval: duration
          initial_delay: duration
```

`jobs` is a **list**, not a mapping. A workflow that writes `jobs:` as a mapping of job ids fails to load.

There is no top-level `env` key. Environment variables are read through `vars`.

## Top-Level Properties

Six properties sit at the root of a workflow file alongside `jobs`: what to call it, what it does, the values it starts with, which of those values must not be shown, the `with` values its steps share, and the names it gives to external actions.

### `name`

**Type:** String (required)  
**Description:** Name of the workflow, shown at the top of the report.

```yaml
name: "API Health Check"
```

### `description`

**Type:** String (optional)  
**Description:** Longer explanation of what the workflow does.

```yaml
description: |
  Checks the production API:
  - endpoint availability
  - response times
```

### `vars`

**Type:** Object (optional)  
**Description:** Variables available to every job and step as `vars.<name>`.

`vars` is the only place where environment variables are visible, and they are referenced by their bare name. Values are evaluated once, before the first job starts.

```yaml
vars:
  # Read an environment variable
  api_url: "{{API_URL}}"

  # With a fallback
  timeout: "{{REQUEST_TIMEOUT ?? '30s'}}"

  # Computed at load time
  run_id: "{{random_str(8)}}"

  # Nested values are supported
  auth:
    user: "{{API_USER}}"
```

A var can be given when the workflow is run, as `probe --var api_url=http://localhost:8080 workflow.yml`: the value is used as it is in place of what is written here, and the vars that read it see it. See [`--var`](/reference/cli-reference#--var), and [`--env-file`](/reference/cli-reference#--env-file) for reading the variables the environment lacks from a file.

Expressions inside a step cannot read environment variables directly - there is no `env` in the expression context. Put the variable in `vars` and read `vars.<name>`.

A var can read another var as `vars.<name>`, wherever the other one is written in the block. Each var is evaluated after the vars it reads, so a value computed once, such as a random password, is the same in every var built from it:

```yaml
vars:
  http_port: "{{HTTP_PORT ?? '18080'}}"
  base: "http://localhost:{{vars.http_port}}"
  password: "{{PASSWORD ?? random_str(24)}}"
  basic_auth: "Basic {{encode_base64('alice:' + vars.password)}}"
```

A var that reads itself, directly or through other vars, stops the workflow before the first job starts with an error naming the chain, such as `vars: circular reference: a -> b -> a`. A name that is not a var reads as nil, so `vars.<name> ?? 'default'` gives the default. A var that reads `vars` by a key known only when it runs, as `vars[KEY]`, is evaluated after all the others. A var that calls `template`, such as one built from a template file, is evaluated after all the vars that do not, since what the template reads is known only when it runs. When the template reads another var that calls `template` and has not been evaluated yet, that var is evaluated first, and a cycle between them stops the workflow as one between other vars does.

The templates in a list are evaluated as those in a map are, at any depth, so `ports: ["{{vars.http_port}}"]` holds the port.

A var whose template cannot be evaluated, such as `{{nothing.here}}`, which reads a field of nil, stops the workflow before the first job starts with exit status 2. The error names the var and the template, as `vars.a: {{nothing.here}}: cannot fetch here from <nil>`. A var that reads one that failed is not evaluated, so its error is not repeated.

### `secrets`

**Type:** Array of strings (optional)  
**Description:** Names of environment variables whose values must not appear in anything Probe prints or writes.

```yaml
secrets:
  - API_TOKEN
  - DB_PASSWORD
vars:
  api_token: "{{API_TOKEN}}"
  db_password: "{{DB_PASSWORD}}"
```

Wherever the value of a listed variable would appear, Probe writes `<secret:NAME>` instead. That covers the report on the terminal, step names, `echo`, the request and response shown for a failed step, `--verbose` output, the log records of actions, and the files written by `--report`. The value is also hidden in the escaped forms it takes when it is quoted in an error message or encoded as JSON. Steps, tests and outputs still see the real value; only what is shown changes.

A name that is not set, or set to an empty string, has nothing to hide and is skipped. A value shorter than 4 characters, such as `1`, `ok` or `dev`, is masked only where it is a whole value, such as a header or a field of a request or a response that holds nothing else, and not inside other text: replacing it wherever it appears would cut it out of unrelated words, which makes the output unreadable and gives the value away by the letters missing from them. Probe prints a warning to stderr once for each such secret, naming it but not showing its value, as `[WARN] the secret PIN is shorter than 4 characters, so it is masked only where it is a whole value; use a value of at least 4 characters`. Give such a credential a longer value if it must stay out of the output.

Independently of `secrets`, the values of the `Authorization`, `Proxy-Authorization`, `Cookie` and `Set-Cookie` headers are always shown as `<redacted>`. A token obtained while the workflow runs, such as one returned by a login step and sent in a later request, is never listed in `secrets`, but it travels in one of these headers. Probe learns these values as an action is about to send or has received them, and hides them from then on, including in the action's own log records. The token of an `Authorization` or `Proxy-Authorization` value, what follows its scheme as in `Bearer <token>`, is hidden on its own too, wherever it is told without the scheme, such as in the response that returned it.

The same goes for credentials passed to an action: the value of any `password`, `key_passphrase`, `secret_access_key`, `session_token` or `credentials` field, at any depth of `with`, is shown as `<redacted>`, and so is the password in a `dsn` or a `url`, such as `redis://user:password@host`, while the rest of the URL stays visible. A password written straight into a step therefore does not appear in `--verbose` output or an action's log records, even though it is not listed in `secrets`, nor does one written in a job file the [embedded](/reference/actions/embedded) action runs, when the job returns it in its outputs. A credential learned this way that is shorter than 4 characters is, for the same reason as a short secret, not masked inside other text, such as a log record, but it is still shown as `<redacted>` under its header or field name, as the password of a URL, and where it is a whole value, whatever its length. When the template of such a value cannot be evaluated, the error names the value, as `with.password`, but does not say why, since the template and the error may each quote the credential. A `url` is treated so only when the template is in its user info, as in `redis://app:{{vars.pw}}@host`; the error of a template elsewhere in a `url` is shown.

The password of any URL in what Probe shows or writes is shown as `<redacted>` as well, whatever its length and wherever the URL comes from: `postgres://app:pw@db/main` in a driver's error, or `https://x-access-token:abc@github.com/o/r` in a response body, comes out as `postgres://app:<redacted>@db/main` and `https://x-access-token:<redacted>@github.com/o/r`. The password is what follows the first colon of the user info, up to the last `@` before the host, so that a password holding an `@` is hidden whole. A password holding an unescaped `/`, `?` or `#` is not recognized, since the host is taken to end there: write it percent-encoded, as `%2F`, `%3F` and `%23`, as a URL requires anyway. The values of the parameters `password`, `passwd`, `pass`, `pwd`, `secret`, `client_secret`, `token`, `access_token`, `refresh_token`, `id_token`, `api_key`, `apikey`, `X-Amz-Security-Token`, `X-Amz-Signature`, `X-Goog-Signature` and `sig`, and of those named like the credential headers and fields above, are hidden the same way, whatever the case of their names, in the query of a URL and in its fragment, where the OAuth implicit flow returns `#access_token=…`: `jdbc:postgresql://db/app?user=app&password=pw` comes out as `jdbc:postgresql://db/app?user=app&password=<redacted>`. Parameters are separated by `&`, also as JSON writes it, `\u0026`, and as HTML does, `&amp;`. A value ends at the next of them, at a `#`, or at the space or quote after the URL. Parameters separated by `;`, as in `jdbc:sqlserver://host;password=pw`, are not recognized. The user name, the host, the other parameters and the rest of the URL stay visible, and a value listed in `secrets` that stands in a URL is still shown as `<secret:NAME>`. A URL whose `://` or `@` is percent-encoded, as in a form body, is not recognized as one.

### `defaults`

**Type:** Object (optional)  
**Description:** Default `with` values for the steps of every job, keyed by action as a job's [`defaults`](#defaults-1) are.

A connection that every job uses, such as a base URL or a DSN, is written once here rather than in each job:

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
      - name: List users          # sent to the default url, with both headers
        uses: http
        with:
          get: /users
        test: res.code == 200
```

The closest value wins: what a step writes in `with`, then the `defaults` of its job, then those of the workflow. Objects are merged key by key, so the step above sends the `accept` header of the workflow and the `authorization` header of its job. A template in a default is evaluated when the step runs, with the step's own `vars` and `outputs`.

The defaults of a workflow do not reach a job file run by the [embedded](/reference/actions/embedded) action, which is a file of its own with its own `defaults`.

### `actions`

**Type:** Object of strings (optional)  
**Description:** Names for the [external actions](/guide/concepts/actions#external-actions) the workflow uses. A step's `uses` and a key of `defaults`, of a job or of the workflow, can then be the name in place of the repository and commit.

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

The commit an action is pinned to is written once, so a newer release is a change to one line.

- A name is letters, digits, `_` and `-`, and starts with a letter or a digit.
- A name cannot be that of an action of Probe, such as `http` or `shell`: what `uses: http` runs does not depend on the workflow. A workflow that gives such a name fails to load.
- The value names an external action as `uses` does: `github.com/<owner>/<repo>[/<dir>]@<commit>` with a full 40-character commit SHA, or a local path starting with `./`, `../` or `/`. It is not a template, and it cannot be another name.
- A step can still name an action in full, and the `defaults` written by the name apply to it too. One `defaults` cannot hold both the name and the action it stands for.

Probe replaces each name by its action as it loads the workflow, so everything else sees the action in full. In particular, `--allow-action` takes the action, not the name: a workflow cannot choose what a name the person running Probe has allowed stands for.

A job file run by the [embedded](/reference/actions/embedded) action is read by the names of the workflow that embeds it, so its steps and its `defaults` can use them too. See [Named External Actions](/reference/actions/embedded#named-external-actions).

### `outputs`

**Type:** Object of expressions (optional)  
**Description:** Values a run gives whoever ran it, by name, such as a program that runs the workflow and reads its report.

Each value is an expression, as the [`outputs`](#outputs-1) of a step are, and is evaluated once every job is over. It reads `vars`, the vars of the run, and `outputs`, what the steps of every job published, and nothing else.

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

- They are evaluated however the run went: a step publishes its outputs whether its test passed or not, and the exit status tells how the run ended.
- An output that comes to nil is not given, such as one read with `?.` from a step that did not publish it.
- An output that cannot be evaluated, such as one that reads a field of a step that did not publish, is not given either. A warning says why, unless the output reads what no step published while a job did not run to its end, as when it failed or was skipped or the run was narrowed with [`--job`](/reference/cli-reference#--job), which may be why. Neither changes how the run ends.
- An output without an expression, or with one that does not parse, stops the workflow before its first job, with exit status 2.
- They are written to the `json` report as `outputs`. The values of the [`secrets`](#secrets) and the passwords of URLs in them are masked, as in the rest of the report, but no value is hidden by the name it is given, such as `password`. A value JSON cannot hold, such as NaN, is written as its text. See [`--report`](/reference/cli-reference#--report).

The outputs of the steps stay as they are: only those named here leave the run.

## Jobs

`jobs` is a list of job definitions. A job groups the steps that run in sequence, and declares what it depends on.

### Job Properties

A job definition takes the properties below.

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `name` | String | Yes | Job name, shown in the report. Supports template expressions |
| `id` | String | No | Identifier used by another job's `needs`. Generated automatically when omitted |
| `needs` | Array | No | Ids of jobs that must finish first |
| `always` | Boolean | No | Run once the jobs in `needs` are over, even when one of them failed |
| `steps` | Array | Yes | The steps to run |
| `skipif` | Expression | No | Skip the whole job when the expression is true |
| `fail_fast` | Boolean | No | Skip the steps after one that failed |
| `defaults` | Object | No | Default `with` values, keyed by action name |
| `repeat` | Object | No | Run the job repeatedly |

There is no `if`, `continue_on_error` or `timeout` at the job level. A job that has to run after a failure is one with [`always`](#always).

The templates of a job's `name` read `vars` and `outputs`, and nothing else. The name is evaluated as the job starts, so `outputs` holds what the jobs that finished before it published, such as those in its `needs`. A name it does not read, as `{{res.code}}`, keeps the job from running.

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

Jobs without dependencies start in parallel. `needs` refers to job **ids**, so a job that others depend on needs an explicit `id`.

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

A job is skipped when a job it `needs` failed or was skipped for the same reason. With `always: true`, it runs once every job in `needs` is over, however each ended. That is what a job that removes what the others made needs: left without it, a failed run leaves its test database or its files behind, and the next run finds them.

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

- The job still waits for every job in `needs`, a repeated one for all of its runs. List every job whose work it undoes, so that it does not run beside one of them.
- The run fails as it would have without it: `always` changes which jobs run, not the exit status.
- An output a failed or skipped job did not publish reads as nil, so write the steps to work without it, as `DROP DATABASE IF EXISTS` does.
- A job that needs the one with `always` is held to how that one ends, as it is to any other job.
- `skipif` still applies: a job with both is skipped when its expression is true.

#### `skipif`

A boolean expression. The job is skipped when it evaluates to true.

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

The steps of a job run one after another, and a step runs whether or not the one before it failed. That suits steps that check separate things, each of which is worth its own line in the report. When the later steps work on what an earlier one made, they fail because it did, and the one failure that matters is buried under those that follow from it. With `fail_fast: true`, the steps after a failed one are not run, and are reported as skipped:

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

      - name: Insert an order          # skipped when the table was not created
        uses: db
        with:
          query: INSERT INTO orders (total) VALUES (?)
          params: [100]
        test: res.rows_affected == 1
```

- A step fails when its `test` is false, its action returns an error, or a response breaks its contract. A step without a `test` that nothing checks does not fail, so it stops nothing.
- A skipped step does not wait for its `wait`, and its `outputs` are not published.
- The remaining entries of an [`iteration`](#iteration) are skipped as well, once one of them fails.
- Each run of a job with [`repeat`](#repeat) starts over: a failure skips the rest of that run only. A run in which a step was not run counts as neither a success nor a failure of it, and is told beside them, as `1/3 success (33.3%), 2 skipped`.
- Other jobs are not affected, except through [`needs`](#needs), as by any failed job. Steps that must run after a failure, such as a cleanup, belong in a job with [`always`](#always).

#### `defaults`

Default parameters merged into the `with` of every step in the job that uses the matching action. A value set on the step wins, and a value set here wins over the [`defaults` of the workflow](#defaults), which every job shares. The key is what a step writes in `uses`: the name of a built-in action, an external action in full, or a name given under [`actions`](#actions).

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
          get: /health        # resolved against the default url
        test: res.code == 200
```

The `http` action requires a method. Either set `method` explicitly, or use the shorthand key `get` / `post` / `put` / `delete` / `patch`, whose value is a full URL or a path resolved against `url`.

```yaml
      - name: Explicit method
        uses: http
        with:
          url: "{{vars.api_url}}/health"
          method: GET
```

#### `repeat`

`repeat` runs the whole job again on an interval, which is what turns a test into a monitor.

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `count` | Integer | Yes | Number of runs. Capped by `PROBE_MAX_REPEAT_COUNT` (default 10000) |
| `interval` | Duration | No | Wait from the end of one run to the start of the next. With `async`, the time from the start of one run to the start of the next, and required |
| `async` | Boolean | No | Start each run without waiting for the one before to end |
| `warmup` | Integer | No | Number of runs before the `count`, which are counted in nothing. Together with `count`, capped by `PROBE_MAX_REPEAT_COUNT` |
| `test` | Expression | No | Checked once every run is over, against the runs of the steps. When given, it alone decides whether the job passed. See [Test over the Runs](#test-over-the-runs) |
| `baseline_test` | Expression | No | Checked once every run is over, against the runs of the steps and those of the run given by [`--baseline`](/reference/cli-reference#--baseline). Skipped when there is none. See [Test against an Earlier Run](#test-against-an-earlier-run) |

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

The `warmup` runs come first, and are run as any other, `interval` and `async` included, but are left out of the result: a run in which a step failed does not fail the job, though a job that cannot start, such as for a name that cannot be evaluated, fails in a warmup run as in any other, and the counts and the [response times](/reference/cli-reference#--report) are those of the `count` runs after them. They give the service the time to fill its caches and pools before the runs that are measured.

Each run's steps read the outputs that the earlier steps of the same run published, also when `async` runs them at the same time. The jobs after it read each output as the latest run that published it left it, so a step the last run skipped keeps the value of the run before.

##### Test over the Runs

Without `repeat.test`, a run in which a step fails fails the job. `repeat.test` is checked once every run is over, against what the runs of each step came to, and decides alone whether the job passed:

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

The expression reads `vars`, the workflow variables, and `steps`, the runs of each step of the job by its `id`, or by `step_0` and so on for a step without one:

| Field | Type | Description |
|-------|------|-------------|
| `runs` | Integer | The runs counted: `success`, `failure` and `skipped` together |
| `success` | Integer | The runs in which the step passed, or was skipped by its own `skipif` |
| `failure` | Integer | The runs in which its test failed or its action returned an error |
| `skipped` | Integer | The runs in which it was not run, after a step that failed in a [`fail_fast`](#fail_fast) job, or for an [`iteration`](#iteration) without an entry |
| `success_rate` | Float | `success` divided by `runs`, from 0 to 1 |
| `rt` | Object | The times its action took in the runs in which it returned one, in seconds, as `rt.sec` is: `min`, `mean`, `p50`, `p90`, `p95`, `p99` and `max`. `nil` when it returned none |

The percentiles are by nearest rank, as the [response times](/reference/cli-reference#--report) of the report are. The runs of `warmup` are counted in none of them. A step with an [`iteration`](#iteration) is counted over all of its entries.

With `repeat.test`, the runs are counted and fail nothing by themselves:

- A run in which a step fails does not fail the job, and the step is reported as passed, with its failed runs counted in its `repeat`.
- The job passes when the test is true, and fails when it is false, cannot be evaluated or is not a boolean. A false test tells which condition is false, and what it compared, as a step's test does.
- The exit status is that of the test: 1 when it failed, whatever the runs failed for.
- A job whose [`skipif`](#skipif) skipped every run counted is skipped, and the test is not checked. When it skipped only some, the test is checked against the runs that ran.

##### Test against an Earlier Run

`repeat.baseline_test` compares the runs to those of an earlier run, the report given by [`--baseline`](/reference/cli-reference#--baseline). It is checked once every run is over, after `repeat.test`, and reads what that test reads and, under `baseline.steps`, the steps of the same job in the earlier run, by their `id`:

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

A step under `baseline.steps` has fewer fields than one under `steps`, as the report records fewer:

| Field | Type | Description |
|-------|------|-------------|
| `runs` | Integer | The runs counted |
| `success` | Integer | The runs in which the step passed |
| `success_rate` | Float | `success` divided by `runs`, from 0 to 1 |
| `rt` | Object | The times of the step in seconds, with the same fields as under `steps`, from the response times of the report. `nil` when it has none |

A job matches the job of the same `id`, and a step the step of the same `id`. A step with an [`iteration`](#iteration) is several steps of one `id` in the report: `runs` and `success` are those of them all, but their times cannot be put together from the percentiles, so `rt` is `nil`.

The test is skipped, and the job passes by it, when no `--baseline` was given, when the earlier run has none of a step that the test reads under `baseline.steps`, or none of the times that it reads under `rt`. The workflow therefore runs as it is with and without `--baseline`. A skipped test tells why, as `skipped: the baseline has no step search`. Whether the earlier run has what the test reads is known before it runs only when the step and the field are written in it, so a step or a field read by a key known only when it runs, as `baseline.steps[vars.id]`, is refused as the workflow is loaded, with exit status 2.

When it is checked, the job passes only when it holds, and the exit status is that of the test, as for `repeat.test`. It does not change how a failed run is taken: without `repeat.test`, a run in which a step fails still fails the job. `baseline` can be read only by this test, and `probe check` reports a `baseline_test` that reads a step or a field that `baseline.steps` does not have.

## Steps

A step is one action invocation plus what surrounds it: the condition that decides whether it runs, the test that decides whether it passed, and the outputs it leaves for later steps.

### Step Properties

A step definition takes the properties below.

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `uses` | String | Yes | Action to run: a built-in such as `http` or `shell`, or an [external action](/guide/concepts/actions#external-actions) |
| `name` | String | No | Step name, shown in the report |
| `id` | String | No | Identifier that namespaces this step's `outputs` |
| `with` | Object | No | Action parameters |
| `test` | Expression | No | Assertion. The step fails when it is false |
| `echo` | String | No | Text added to the report |
| `vars` | Object | No | Variables local to the step |
| `outputs` | Object | No | Values published for later steps and jobs |
| `skipif` | Expression | No | Skip the step when true |
| `wait` | Duration | No | Wait before running the step |
| `timeout` | Duration | No | Step timeout (default 5m). An action still running then is stopped, and the step fails |
| `iteration` | Array or template | No | Run the step once per entry, exposed as `vars` |
| `retry` | Object | No | Retry the step on failure |
| `history` | Object | No | Record each attempt as an operation in a history; see [`history`](#history) |

The key is `uses`, not `action`, and the conditional key is `skipif`, not `if`.

An entry of `steps` can also stand for the steps of another file, with [`include`](#include).

#### `outputs`

Values published for use by later steps and jobs. Each is read by its name, as `outputs.token`, and, when the step has an `id`, through it as well, as `outputs.auth.token`. Give the step an `id` when another step publishes the same name, so that each value can be read. The step's own `test` and `echo` read them too; with [`retry`](#retry), the `test` of each attempt reads the outputs of that attempt.

Each value is an expression, not a template, so it is written without <span v-pre>`{{ }}`</span>.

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

Later steps read them either namespaced by step id or by the output name alone:

```yaml
      headers:
        Authorization: "Bearer {{outputs.auth.token}}"
        X-User: "{{outputs.user_id}}"
```

An id containing a hyphen is not a valid identifier in an expression, so it has to be read with brackets:

```yaml
    echo: "{{outputs['create-user'].user_id}}"
```

#### `retry`

`retry` repeats a single step until its test passes or the attempts run out.

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `max_attempts` | Integer | Yes | Total attempts, at least 1. Capped by `PROBE_MAX_ATTEMPTS` (default 10000) |
| `interval` | Duration | No | Wait between attempts |
| `initial_delay` | Duration | No | Wait before the first attempt |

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

Runs the step once per entry. Each entry's keys are exposed through `vars`.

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

In place of a list written in the workflow, `iteration` takes one template that comes to a list of objects. It is evaluated when the step is reached, with the workflow's and the step's `vars` and the `outputs` published so far, so the entries can be cases kept in a file or what an earlier step found:

```yaml
steps:
  # one run for each case of the file, which can grow without the workflow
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

  # one run for each row the step above read
  - name: "Order {{vars.id}} has a total"
    uses: http
    iteration: "{{ outputs.orders.rows }}"
    with:
      get: "/orders/{{vars.id}}"
    test: res.body.total == vars.total
```

- The value is one `{{ }}` template and nothing else; text around it, or two templates, would come to text, and the workflow fails to load.
- Each entry is an object, whose keys the step reads as `vars`. A list of anything else, such as strings, fails the step; turn it into objects with `map`, as `"{{ map(vars.paths, ({path: #})) }}"`.
- A template that cannot be evaluated, or that does not come to a list, fails the step without running it.
- A list without entries skips the step, which is reported as skipped: there is nothing to run it with. An `iteration` written as an empty list, `[]`, runs the step once, as a step without `iteration` does.
- The entries are taken as they are: a `{{ }}` in a value of an entry is not evaluated. The step's own `vars` are evaluated for the template, and again for each entry, as they are for each entry of a list written in the workflow; a var that calls `random_str` is another value each time.
- An iteration takes up to 1,048,576 entries; a longer list fails the step.
- In a job with [`repeat`](#repeat), the template is evaluated in each run and may come to another number of entries in each. Each entry is counted by its place in the list, and the steps after it as themselves. A run in which the list has no entry counts as neither a success nor a failure of the step, as a run a [`fail_fast`](#fail_fast) job did not run it in does.

#### `history`

`history` records each attempt of the step as an operation on a value of the service under test, under a name, so that a later step can check, with the [consistency](/reference/actions/consistency) action, that what every job saw could have happened in some order.

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `name` | String | Yes | The history the operation goes in, read as `histories.<name>` |
| `op` | String | Yes | `read`, `write`, `add` or `remove` |
| `value` | Any | No | The value written, added or removed, evaluated before the attempt; or the value read, evaluated from the result, so that it can read `res` |
| `key` | Any | No | What the value is of, such as a user's id, evaluated before the attempt. Operations of different keys are checked apart |
| `ok` | Expression | No | Whether the operation took effect, from the result, as `res.code == 200`. Defaults to whether the action returned |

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

A template in `value` and `key` keeps the type of what it gives, as `"{{ res.body.count }}"` gives a number.

Each attempt is one operation, with when it started and when it ended, and with the job, step, run of a [`repeat`](#repeat) and attempt of a [`retry`](#retry) it was. One that took effect has ended. One whose `ok` is false, one that timed out, and one whose action failed may or may not have taken effect, and are recorded as not ended: a write, an add or a remove may have taken effect at any time after it started, or never. A read that did not end is left out, as it saw nothing. A `value` or `key` that cannot be evaluated, and an `ok` that is not a boolean, fail the step.

A step reads every history recorded so far as `histories`, a map from each name to its list of operations. A history a step of the workflow records in is there from the start, as an empty list until an operation is recorded in it. Jobs run at once, so read them in a job that `needs` the others, with [`always`](#always), so that it runs however they ended. A step of an [embedded](/reference/actions/embedded) job cannot record a history.

### `include`

An entry of `steps` that has only `include` is replaced by the steps of the file it names. A large workflow can keep the steps of its jobs in files of their own, while the jobs, and what each `needs`, stay in the workflow file, where the order they run in is read in one place.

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

The file holds a list of steps:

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

The steps take the place of the entry, in order, and are then steps of the job like any other: the `defaults` of the workflow and of the job apply to them, their `outputs` are read as those of any step, and `probe check` tells what it finds in them by that file and line.

The rules:

- `include` takes the path of one file, which must end in `.yml` or `.yaml`. A directory or a glob is not taken, as the order of the steps is written.
- A relative path is from the directory of the file that writes `jobs`, not from where Probe is run.
- The entry has `include` alone, and an included file cannot include.
- A file can be included by more than one job, as steps that log in can be. A step `id` must still be one of its own in the workflow, so a step with an `id` is better written in a file included once.
- Anchors are not shared between files. An alias in an included file must name an anchor of that file. Share values through `vars` and `defaults` instead.
- Other paths in an included step, such as the `path` of `embedded` or a local action, are read as if the step were written in the workflow file.

What keeps an entry from including its file stops the run before its first job, with exit status 2.

Unlike [`embedded`](/reference/actions/embedded), which runs a job file as one step of its own, with the vars it is given and the outputs it returns, `include` is the same as writing the steps in the job.

## The Expression Context

Inside a step, an expression sees exactly these names:

| Name | Type | Description |
|------|------|-------------|
| `vars` | Object | Workflow variables merged with the step's own `vars` |
| `res` | Object | The action's response |
| `req` | Object | The request as it was sent |
| `rt` | Object | Response time: `rt.duration` (string) and `rt.sec` (float seconds) |
| `status` | Integer | Action exit status, `0` on success |
| `outputs` | Object | Outputs published by earlier steps |
| `repeat_index` | Integer | Current index when the job repeats, from 0, the `warmup` runs included |
| `notes` | Array | What the actions of earlier steps left for people; see [Notes](#notes) |
| `histories` | Object | The operations steps have recorded so far, by the name of their history; see [`history`](#history) |
| `job` | Object | The run of the job so far: `job.failed` is whether a step before this one failed; see [After a Failure](#after-a-failure) |

There is no `env`, `jobs` or `steps` in this context. The [`outputs`](#outputs) of the workflow read only `vars` and `outputs`.

### After a Failure

`job.failed` is true once a step of the job has failed in the run. A step that shows what helps to find why, such as a log, can then run only when one did:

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

- A step does not see its own failure: its `test` and `outputs` read whether a step before it failed.
- An entry of an [`iteration`](#iteration) that failed counts for the entries after it.
- Each run of a job with [`repeat`](#repeat) starts with `false`.
- In a job with [`fail_fast`](#fail_fast), the steps after a failure are skipped before their `skipif` is read, so `job.failed` is for a job without it.
- The `skipif` of a job reads `false`, as none of its steps has run.

### Notes

An action can leave notes for people, besides whether its step passed: what probe-agent finds on the way, for example. Probe does not post them anywhere. A later step does, with an action that posts to a pull request or a chat, such as [github-notes](/reference/actions/github-notes) or [slack](/reference/actions/slack), at the time and with the notes the workflow chooses.

An action leaves them in `res.notes`, a list of objects:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `level` | String | Yes | How much attention the note asks for: `info`, `warning` or `critical` |
| `body` | String | Yes | The note, in Markdown. Not empty |
| `title` | String | No | A line naming the note |

The level is apart from the status of the step: a step that passed can leave a critical note. A `res.notes` that is not a list, and an entry that is not a note as above, such as one with a level of `high`, are left out with a warning; the step passes or fails as it would without them.

A step reads, as `notes`, the notes of every step whose result is final when it is reached. Each entry has:

| Field | Type | Description |
|-------|------|-------------|
| `job`, `job_id` | String | The name and the id of the job |
| `step`, `index` | String, Integer | The name of the step and its index in the job |
| `status` | String | The status of the step: `passed`, `failed` or `untested` |
| `level`, `title`, `body` | String | Those of the note; `title` is `""` when it has none |
| `run` | Integer | For a step of a job with [`repeat`](#repeat), the run the notes are of, from 1 without the `warmup` runs. Absent otherwise |

The entries follow the jobs in the order of the workflow, whatever order they end in, the steps of a job in their order, and the notes of a step in the order the action returned them. The values of [`secrets`](#secrets), and the credentials Probe hides elsewhere, are hidden in `title` and `body` as they are in the report; `res.notes` in the step's own `test` and `outputs` keeps the real values, as the rest of `res` does. A workflow whose actions leave no notes reads an empty list.

Jobs run at once, so a step sees the notes of the jobs that are over by then. To see them all, read them in a job that `needs` the others, with [`always`](#always), so that it runs however they ended:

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
      # Every note, in one comment
      - name: Comment on the pull request
        uses: github-comment
        with:
          notes: "{{ notes }}"
      # Each critical note, one message at a time
      - name: Post to Slack
        uses: slack
        iteration: "{{ filter(notes, .level == 'critical') }}"
        with:
          text: "*{{ vars.title }}* ({{ vars.job }} / {{ vars.step }})\n{{ vars.body }}"
```

`{{ notes }}` as the whole of a value in `with` gives the list as it is, not as text, and `iteration` runs the step once for each entry, with its fields as `vars`.

A step of a repeated job leaves the notes of its first failing run, or when none failed, of the last run by number that it ran in, also when `async` ends the runs in another order. A run that skipped the step, by its `skipif` or after a failure in a [`fail_fast`](#fail_fast) job, does not replace the notes of the runs before it. Its result is final once every run of the job is over, so the steps of the job itself do not see them; the jobs after it do. A job with a `repeat` of one run, with no `warmup` and no test over its runs, runs as a job without `repeat` does, and so do its notes, which have no `run`.

An action that returns what it is given as its `res`, as [`hello`](/reference/actions/hello) does, leaves the notes again as its own when it is given them as `notes`; give them to such an action under another name. An action that posts notes should not return them in its `res.notes`.

### The `res` Object for `http`

Each action defines its own `res`. For `http` it holds the following.

| Field | Type | Description |
|-------|------|-------------|
| `res.code` | Integer | Status code, such as `200` |
| `res.status` | String | Status line, such as `"200 OK"` |
| `res.headers` | Object | Response headers, keyed by canonical name such as `Content-Type` |
| `res.body` | Any | Response body. Parsed into an object or array when the response is JSON, otherwise the raw string |
| `res.rawbody` | String | The unparsed body, present when the body was parsed as JSON |

```yaml
    test: |
      res.code == 200 &&
      res.headers["Content-Type"] contains "application/json" &&
      res.body.status == "ok" &&
      rt.sec < 1
```

Other actions publish their own `res` fields; see the [Actions Reference](/reference/actions-reference).

## Data Types

Two kinds of value in a workflow file have their own syntax: durations, and the expressions and templates that read the context.

### Duration

A duration is either a Go duration string or a number of seconds, which may have a fraction. A number may be written bare or quoted, and is read the same way in a step's `timeout` and `wait`, a repeat's `interval`, and a retry's `interval` and `initial_delay`.

```yaml
timeout: "30s"
timeout: "5m"
interval: 10        # 10 seconds
interval: 1.5       # 1.5 seconds
wait: "0.5"         # 500 milliseconds
```

A duration cannot be negative, longer than about 292 years, or above zero and shorter than a nanosecond; such a value is an error, as is one that is not a duration at all. Zero is a duration: it waits for nothing, and leaves a step's `timeout` at its default. An action's `timeout` takes the same forms, but must be above zero unless the action's reference says otherwise.

### Expressions and Templates

A **template expression** appears inside a string and is replaced by its value:

```yaml
url: "{{vars.api_url}}/users/{{outputs.auth.user_id}}"
```

A **boolean expression** is written bare, without braces:

```yaml
test: res.code == 200 && rt.sec < 2
skipif: vars.environment == "local"
```

`outputs` values are expressions too, so they take no braces.

A template that cannot be evaluated is an error, never text in the value. A name that is not defined reads as nil and is not an error, but reading a field of nil is, as is an expression that does not parse:

| Where the template is | What happens |
|---|---|
| A step's `with`, `vars` or `name` | The step fails with the kind `template`, and the action does not run. The error names the value, as `with.headers.authorization` |
| A workflow's `vars` | The workflow stops before the first job, with exit status 2 |
| A job's `name` | The job fails, with exit status 2 |
| A step's `echo` | The error is shown in place of the text, and the step's result does not change |

```yaml
# Fails the step when no earlier step published outputs.login
headers:
  authorization: "Bearer {{outputs.login.token}}"

# Falls back instead
headers:
  authorization: "Bearer {{outputs.login?.token ?? 'none'}}"
```

See [Built-in Functions](/reference/built-in-functions) for what can be called inside an expression.

## Validation Rules

- `name` is required at the workflow level, and `jobs` must be a non-empty list.
- Every job needs a `name` and at least one step.
- Every step needs a `uses`, and it must name an action: one of Probe, an external action, or a name given under `actions`. One that names none stops the run before its first job, with exit status 2, even in a step that would be skipped.
- A name under `actions` must not be that of an action of Probe, and must stand for an external action pinned to a commit or at a local path.
- A job's `needs` must refer to ids that exist, and the dependency graph must be acyclic.
- `repeat.count` and `repeat.warmup` must be zero or greater, and `retry.max_attempts` at least 1.
- Every output of the workflow needs an expression.

`probe check` reports these without running the workflow, together with keys a workflow does not take, expressions that do not parse, outputs read before they are published and outputs of the workflow that read what no step publishes. See the [CLI Reference](/reference/cli-reference#check).

## File Merging

Several files can be combined by passing them as separate arguments or comma-separated. They are concatenated in order, and a top-level key defined more than once takes the value from the last file:

```bash
probe base.yml production.yml
probe base.yml,production.yml
```

See [File Merging](/guide/concepts/file-merging) for the merge rules. To keep the steps of a large workflow in files of their own, use [`include`](#include) rather than merging.

## See Also

- **[CLI Reference](/reference/cli-reference)** - Command-line options
- **[Actions Reference](/reference/actions-reference)** - Action parameters and responses
- **[Built-in Functions](/reference/built-in-functions)** - Expression functions
- **[Environment Variables](/reference/environment-variables)** - Variables Probe reads
