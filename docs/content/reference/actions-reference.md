# Actions Reference

Every step names an action in `uses`. Each action has its own page below, with
its parameters, the `res` object it returns, and worked examples. The rules that
hold for all of them are at the end of this page.

## Built-in actions

- **[http](/reference/actions/http)** - Make HTTP/HTTPS requests and validate responses
- **[shell](/reference/actions/shell)** - Execute shell commands and scripts securely
- **[ssh](/reference/actions/ssh)** - Run commands on a remote host over SSH
- **[smtp](/reference/actions/smtp)** - Send email notifications and alerts
- **[file](/reference/actions/file)** - Read a file, or check that one has come or gone, and write, append to or delete one
- **[embedded](/reference/actions/embedded)** - Run another workflow as a step
- **[hello](/reference/actions/hello)** - Simple test action for development and debugging

## External actions

These are published alongside Probe, each in a repository of its own. A step names one by repository and commit, and Probe downloads it the first time a workflow uses it. See [External Actions](/guide/concepts/actions#external-actions). Their pages are not built into Probe: `probe guide <name>` reads the description of each from its repository, at its latest release, and with a workflow file, at the commit the workflow pins.

- **[agent](/reference/actions/agent)** - Test an application from a task written in natural language, with a model that uses it through a real Chrome, an app or an API
- **[android](/reference/actions/android)** - Drive an app on an Android emulator or device through adb
- **[aws](/reference/actions/aws)** - Call AWS services, such as S3 and SQS, and any API of AWS, signed with Signature Version 4
- **[browser](/reference/actions/browser)** - Drive a real Chrome with chromedp
- **[container](/reference/actions/container)** - Start a container for the steps of a run, and remove it once the run is over
- **[db](/reference/actions/db)** - Execute SQL on MySQL, PostgreSQL and SQLite
- **[dns](/reference/actions/dns)** - Ask a DNS server for the records of a name, and return what it answered
- **[github-notes](/reference/actions/github-notes)** - Put the notes of a run on GitHub: a pull request comment, the job summary or an issue
- **[graphql](/reference/actions/graphql)** - Send a GraphQL query over HTTP
- **[grpc](/reference/actions/grpc)** - Call gRPC and Connect services, by reflection or from `.proto` files
- **[imap](/reference/actions/imap)** - Run IMAP commands against a mail server, to search, fetch and flag messages and manage mailboxes
- **[ios](/reference/actions/ios)** - Drive an app on an iOS simulator through XCUITest
- **[jmap](/reference/actions/jmap)** - Call JMAP methods
- **[mail-latency](/reference/actions/mail-latency)** - Measure delivery latency from a Maildir
- **[redis](/reference/actions/redis)** - Run commands on a Redis or Valkey server
- **[slack](/reference/actions/slack)** - Post the notes of a run, or a text, to a Slack channel
- **[slurm](/reference/actions/slurm)** - Submit, wait for and cancel Slurm jobs, and read the state of partitions and nodes
- **[websocket](/reference/actions/websocket)** - Send and receive messages over a WebSocket connection

## Action Error Handling

A step fails when its `test` is false or when the action itself returns an error. The remaining steps of the job still run, the job is marked failed, and jobs that list it in `needs` are skipped.

There is no switch to ignore a failure. When a check should not fail the workflow, record its result as an output instead of asserting it.

```yaml
steps:
  - name: Required check
    uses: http
    with:
      method: GET
      url: "{{vars.api_url}}/health"
    test: res.code == 200

  - name: Optional check
    id: optional
    uses: http
    with:
      method: GET
      url: "{{vars.api_url}}/experimental"
    outputs:
      available: res.code == 200
      detail: 'res.code >= 400 ? res.status : ""'

  - name: Report
    uses: hello
    echo: "Experimental endpoint: {{outputs.optional.available ? \"available\" : outputs.optional.detail}}"
```

Use `retry` for a transient failure and `timeout` for a step that may hang:

```yaml
  - name: Flaky endpoint
    uses: http
    timeout: 10s
    retry:
      max_attempts: 3
      interval: 2s
    with:
      method: GET
      url: "{{vars.api_url}}/flaky"
    test: res.code == 200
```

## Performance Considerations

- Jobs without a `needs` relation run in parallel, so independent checks do not queue behind each other.
- `rt.sec` and `rt.duration` measure the action's round trip, not the whole step. Every step runs its action in a process of its own, so the round trip of an `http` step includes connecting.
- A large response body is held in memory; a binary body is written to a file and reported as `res.filepath`.
- `repeat` with `async: true` starts a run of a job every `interval`, without waiting for the one before, which sends requests at a steady rate. It is for taking samples, not for load tests; see [Performance Testing](/guide/how-tos/performance-testing#load-tests).

```yaml
vars:
  api_url: "{{API_URL}}"
jobs:
  - name: Ping at 10 requests a second
    repeat:
      count: 50
      interval: 100ms
      async: true
    steps:
      - name: Ping
        uses: http
        timeout: 2s
        with:
          method: GET
          url: "{{vars.api_url}}/ping"
        test: res.code == 200 && rt.sec < 0.5
```

## See Also

- **[YAML Configuration](/reference/yaml-configuration)** - Complete YAML syntax reference
- **[Built-in Functions](/reference/built-in-functions)** - Expression functions for use with actions
- **[SSH Action](/reference/actions/ssh)** - Running commands on a remote host
- **[Concepts: Actions](/guide/concepts/actions)** - Action system architecture
- **[How-tos: API Testing](/guide/how-tos/api-testing)** - Practical HTTP action examples
