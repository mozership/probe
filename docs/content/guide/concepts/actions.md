# Actions

Actions are the core execution units in Probe that perform actual work. Each one runs in a process of its own, which makes Probe extensible and modular. This guide explores the action system, built-in actions, and how Probe runs an action.

## Action System Overview

The action system in Probe provides:

- **Modularity**: Each action stands on its own, behind the same gRPC interface
- **Extensibility**: Custom actions can be added easily
- **Isolation**: Actions run in separate processes for stability
- **Standardization**: All actions follow the same interface

### Action Execution Flow

1. **Resolution**: Probe finds the action a step names, a built-in one or an external action resolved before the first job starts
2. **Start**: The action is started in a process of its own
3. **Communication**: Probe communicates with the action via gRPC
4. **Execution**: The action does the work of the step
5. **Response**: Results are returned to Probe for processing
6. **Cleanup**: The action's process is stopped once the step has its result

## Built-in Actions

Probe comes with several built-in actions that cover common use cases.

### HTTP Action

The `http` action is the most versatile and commonly used action for making HTTP/HTTPS requests.

#### Basic Usage

A GET request needs nothing but the URL.

```yaml
- name: Simple GET Request
  uses: http
  with:
    url: https://api.example.com/users
    method: GET
  test: res.code == 200
```

#### Complete HTTP Action Reference

Every field the action accepts, in one step.

```yaml
- name: Comprehensive HTTP Request
  uses: http
  timeout: 30s                                  # Optional: Request timeout
  with:
    url: https://api.example.com/users/123        # Required: Target URL
    method: POST                                  # Optional: HTTP method (default: GET)
    headers:                                      # Optional: Request headers
      Content-Type: "application/json"
      Authorization: "Bearer {{vars.api_token}}"
      X-Request-ID: "{{random_str(16)}}"
    body: |                                       # Optional: Request body
      {
        "name": "John Doe",
        "email": "john@example.com",
        "active": true
      }
  test: res.code == 200 && res.body.success == true
  outputs:
    user_id: res.body.user.id
    created_at: res.body.user.created_at
    response_time: (rt.sec * 1000)
```

#### HTTP Response Object

The HTTP action provides a rich response object:

```yaml
# Available response properties:
test: |
  res.code == 200 &&                    // HTTP status code
  (rt.sec * 1000) < 1000 &&                      // Response time in milliseconds
  len(res.rawbody) < 10000 &&         // Unparsed body size in bytes
  res.headers["Content-Type"] == "application/json" &&  // Response headers
  res.body.success == true &&            // Parsed JSON body (if applicable)
  res.rawbody contains "success"        // Unparsed body as text
```

#### Common HTTP Patterns

**API Authentication:**
```yaml
name: API authentication
vars:
  api_base_url: "{{API_BASE_URL}}"
  api_username: "{{API_USERNAME}}"
  api_password: "{{API_PASSWORD}}"

jobs:
- id: api-test
  name: api-test
  steps:
    - name: Authenticate
      id: auth
      uses: http
      with:
        url: "{{vars.api_base_url}}/auth/login"
        method: POST
        headers:
          Content-Type: "application/json"
        body: |
          {
            "username": "{{vars.api_username}}",
            "password": "{{vars.api_password}}"
          }
      test: res.code == 200
      outputs:
        access_token: res.body.access_token
        refresh_token: res.body.refresh_token

    - name: Make Authenticated Request
      uses: http
      with:
        url: "{{vars.api_base_url}}/protected/resource"
        method: GET
        headers:
          Authorization: "Bearer {{outputs.auth.access_token}}"
      test: res.code == 200
```

**File Upload:**
```yaml
- name: Upload File
  uses: http
  with:
    url: "{{vars.api_url}}/upload"
    method: POST
    headers:
      Content-Type: "multipart/form-data"
    body: |
      --boundary123
      Content-Disposition: form-data; name="file"; filename="test.txt"
      Content-Type: text/plain

      This is test file content
      --boundary123--
  test: res.code == 201
```

**GraphQL Queries:**
```yaml
- name: GraphQL Query
  uses: http
  with:
    url: "{{vars.graphql_endpoint}}"
    method: POST
    headers:
      Content-Type: "application/json"
      Authorization: "Bearer {{vars.graphql_token}}"
    body: |
      {
        "query": "query GetUser($id: ID!) { user(id: $id) { name email active } }",
        "variables": { "id": "{{vars.test_user_id}}" }
      }
  test: res.code == 200 && res.body.data.user != nil
  outputs:
    user_name: res.body.data.user.name
    user_email: res.body.data.user.email
```

### Shell Action

The `shell` action enables secure execution of shell commands and scripts within workflows. It provides comprehensive output capture, timeout protection, and environment variable support.

#### Basic Usage

A shell step needs nothing but the command.

```yaml
- name: Build Application
  uses: shell
  with:
    cmd: "npm run build"
    workdir: "/app"
    timeout: "5m"
  test: res.code == 0
```

#### Complete Shell Action Reference

Every field the action accepts, in one step.

```yaml
- name: Deploy Application
  uses: shell
  with:
    cmd: "./deploy.sh production"              # Required: Command to execute
    shell: "/bin/bash"                        # Optional: Shell to use (default: /bin/sh)
    workdir: "/deploy"                        # Optional: Working directory (absolute path)
    timeout: "15m"                           # Optional: Execution timeout (default: 30s)
    env:                                     # Optional: Environment variables
      DEPLOY_ENV: "production"
      API_KEY: "{{vars.production_api_key}}"
      BUILD_VERSION: "{{vars.version}}"
  test: res.code == 0 && res.stdout contains "Deploy successful"
  outputs:
    deploy_time: rt.duration
    deploy_log: res.stdout
```

#### Shell Response Object

The exit code and both output streams are available to the test.

```yaml
# Available response properties:
test: |
  res.code == 0 &&                         // Exit code (0 = success)
  res.stdout contains "success" &&        // Standard output
  res.stderr == "" &&                      // Standard error (empty = no errors)
  req.cmd == "npm run build" &&           // Original command
  req.shell == "/bin/bash"                // Shell used for execution
```

#### Common Shell Patterns

**Build and Test Pipeline:**
```yaml
jobs:
- id: build-and-test
  name: build-and-test
  steps:
    - name: Install Dependencies
      uses: shell
      with:
        cmd: "npm ci"
        workdir: "/app"
        timeout: "5m"
      test: res.code == 0

    - name: Run Tests
      uses: shell
      with:
        cmd: "npm test"
        workdir: "/app"
        env:
          NODE_ENV: "test"
          CI: "true"
      test: res.code == 0

    - name: Build Application
      uses: shell
      with:
        cmd: "npm run build"
        workdir: "/app"
        env:
          NODE_ENV: "production"
      test: res.code == 0
```

**System Health Monitoring:**
```yaml
- name: Check System Health
  uses: shell
  with:
    cmd: |
      echo "=== System Health Report ===" &&
      echo "CPU Usage: $(top -bn1 | grep Cpu | cut -d' ' -f2)" &&
      echo "Memory: $(free -h | grep Mem)" &&
      echo "Disk: $(df -h /)"
  test: res.code == 0
  outputs:
    health_report: res.stdout
```

#### Security Features

The shell action implements multiple security layers:

- **Shell Restriction**: Only allows approved shell executables
- **Path Validation**: Working directories must be absolute paths
- **Timeout Protection**: Prevents runaway processes
- **Environment Isolation**: Safe environment variable handling
- **Output Sanitization**: Secure capture of command output

### Hello Action

The `hello` action is primarily used for testing and demonstrations. It provides a simple way to verify that Probe can start and call an action.

```yaml
- name: Test Hello Action
  id: hello
  uses: hello
  with:
    message: "Test message"           # Echoed back on res
  echo: "{{res.message}}"
  outputs:
    greeting: res.message
```

**Hello Action Response:** the action takes no parameters of its own. Every key given in `with` comes back on `res`, and `status` is always `0`.

```yaml
test: status == 0 && res.message != nil
```

### SMTP Action

The `smtp` action delivers generated messages to an SMTP server, to measure and exercise delivery. The body is generated, and `length` sets its size.

```yaml
- name: Send Email Notification
  uses: smtp
  with:
    addr: "smtp.example.com:587"      # SMTP server host:port
    from: alerts@mycompany.com        # Envelope sender
    to: "admin@mycompany.com, team@mycompany.com"  # Recipients, separated by commas
    subject: "System Alert: {{vars.alert_type}}"       # Subject line
    session: 1
    message: 1
    length: 500
  test: res.code == 0 && res.sent > 0
  outputs:
    sent_count: res.sent              # Messages accepted by the server
```

The action has no parameters for authentication, and a connection that starts in TLS, as on port 465, is not supported, so it suits a server that accepts mail without logging in, such as one under test. `starttls` and `insecure_skip_tls` set how it uses `STARTTLS`. See the [SMTP action](/reference/actions/smtp) for every parameter.

## Advanced Action Usage

Beyond a single call, actions are used in combination: handling their failures, chaining them, and configuring them from values computed during the run.

### Error Handling in Actions

Implement robust error handling for action failures:

```yaml
name: Resilient HTTP check
vars:
  primary_url: "{{PRIMARY_URL}}"
  secondary_url: "{{SECONDARY_URL}}"
  smtp_host: "{{SMTP_HOST}}"

jobs:
- id: resilient-http-check
  name: resilient-http-check
  steps:
    - name: Primary Endpoint Check
      id: primary
      uses: http
      timeout: 10s
      with:
        url: "{{vars.primary_url}}/health"
        method: GET
      test: res.code == 200
      outputs:
        primary_healthy: res.code == 200
        primary_response_time: (rt.sec * 1000)

    - name: Secondary Endpoint Check
      id: secondary
      uses: http
      timeout: 15s
      with:
        url: "{{vars.secondary_url}}/health"
        method: GET
      test: res.code == 200
      outputs:
        secondary_healthy: res.code == 200
        secondary_response_time: (rt.sec * 1000)

    - name: Alert on Total Failure
      uses: smtp
      skipif: (outputs.primary?.primary_healthy ?? false) || (outputs.secondary?.secondary_healthy ?? false)
      with:
        addr: "{{vars.smtp_host}}:587"
        from: "alerts@company.com"
        to: "ops-team@company.com"
        subject: "CRITICAL: All endpoints down"
        session: 1
        message: 1
        length: 500
      test: res.code == 0 && res.sent > 0
      echo: |
        CRITICAL ALERT: All monitored endpoints are down

        Primary Endpoint: FAILED
        Secondary Endpoint: FAILED

        Time: {{unixtime()}}

        Immediate investigation required!
```

### Action Composition Patterns

Combine actions to create complex workflows:

```yaml
name: Comprehensive API testing
vars:
  api_url: "{{API_URL}}"
  client_id: "{{CLIENT_ID}}"
  client_secret: "{{CLIENT_SECRET}}"
  smtp_host: "{{SMTP_HOST}}"

jobs:
- id: comprehensive-api-test
  name: Comprehensive API Testing
  steps:
    # 1. Health check
    - name: Verify API Health
      id: health
      uses: http
      with:
        method: GET
        url: "{{vars.api_url}}/health"
      test: res.code == 200
      outputs:
        api_version: res.body.version
        database_connected: res.body.database.connected

    # 2. Authentication test
    - name: Test Authentication
      id: auth
      uses: http
      with:
        url: "{{vars.api_url}}/auth/token"
        method: POST
        headers:
          Content-Type: "application/json"
        body: |
          {
            "client_id": "{{vars.client_id}}",
            "client_secret": "{{vars.client_secret}}",
            "grant_type": "client_credentials"
          }
      test: res.code == 200
      outputs:
        access_token: res.body.access_token
        token_expires: res.body.expires_in

    # 3. Functional test
    - name: Test Core Functionality
      id: functional
      uses: http
      with:
        url: "{{vars.api_url}}/api/test"
        method: GET
        headers:
          Authorization: "Bearer {{outputs.auth.access_token}}"
      test: res.code == 200 && res.body.test_passed == true
      outputs:
        test_duration: (rt.sec * 1000)
        test_results: res.body.results

    # 4. Performance validation
    - name: Validate Performance
      uses: smtp
      skipif: (outputs.functional?.test_duration ?? 0) < 2000
      with:
        addr: "{{vars.smtp_host}}:587"
        from: "performance@company.com"
        to: "dev-team@company.com"
        subject: "Performance Alert: Slow API Response"
        session: 1
        message: 1
        length: 500
      test: res.code == 0 && res.sent > 0
      echo: |
        Performance Alert

        API Version: {{outputs.health.api_version}}
        Response Time: {{outputs.functional.test_duration}}ms
        Expected: < 2000ms

        Please investigate performance degradation.


    # 5. Success notification
    - name: Success Report
      uses: hello
      echo: |
        ✅ API Test Suite Completed Successfully

        Health Check: ✅ (v{{outputs.health.api_version}})
        Authentication: ✅ (expires in {{outputs.auth.token_expires}}s)
        Functionality: ✅ ({{outputs.functional.test_duration}}ms)
        Performance: ✅ (within acceptable limits)
```

### Dynamic Action Configuration

Configure actions dynamically based on runtime conditions:

```yaml
name: Adaptive monitoring
vars:
  config_service_url: "{{CONFIG_SERVICE_URL}}"
  service_url: "{{SERVICE_URL}}"

jobs:
- id: adaptive-monitoring
  name: adaptive-monitoring
  steps:
    - name: Determine Environment
      id: env
      uses: http
      with:
        method: GET
        url: "{{vars.config_service_url}}/environment"
      test: res.code == 200
      outputs:
        environment: res.body.environment
        notification_level: res.body.notifications.level
        smtp_config: res.body.smtp

    - name: Environment-Specific Health Check
      id: health
      uses: http
      with:
        method: GET
        url: "{{vars.service_url}}/health"
        timeout: "{{outputs.env.environment == 'production' ? '5s' : '30s'}}"
      test: res.code == 200
      outputs:
        service_status: res.body.status
        error_count: res.body.errors

    - name: Conditional Alert
      uses: smtp
      skipif: outputs.health?.error_count == 0
      with:
        addr: "{{outputs.env.smtp_config.host}}:{{outputs.env.smtp_config.port}}"
        from: "monitoring@company.com"
        to: "{{outputs.env.environment == 'production' ? 'ops@company.com, management@company.com' : 'dev@company.com'}}"
        subject: "{{outputs.env.environment == 'production' ? 'PRODUCTION' : 'NON-PROD'}} Alert: Service Errors Detected"
        session: 1
        message: 1
        length: 500
      test: res.code == 0 && res.sent > 0
      echo: |
        Service Error Alert

        Environment: {{outputs.env.environment}}
        Service Status: {{outputs.health.service_status}}
        Error Count: {{outputs.health.error_count}}

        {{outputs.env.environment == "production" ? "IMMEDIATE ACTION REQUIRED" : "Please investigate when convenient"}}
```

## Action Architecture Deep Dive

Every action runs in a process of its own. How Probe talks to an action, when it starts and stops, and how the built-in ones are run are described below.

### Communication with Actions

Probe uses gRPC to communicate with actions, providing:

- **Type Safety**: Strong typing with Protocol Buffers
- **Performance**: Efficient binary serialization
- **Cross-Language**: Actions can be written in any language supporting gRPC
- **Reliability**: Built-in error handling and timeouts

### Action Lifecycle

1. **Resolution**: Probe reads the `action.yml` of every external action before the first job starts, and fetches the executable of each one the guard of the run lets run; a step whose action the guard does not let run is refused without its executable, and a built-in one needs no resolving
2. **Per-Step Start**: An action is started when a step uses it
3. **Process Isolation**: Each action runs in its own process
4. **Per-Step Stop**: The process is stopped as soon as the step has its result, so no action is kept running between steps
5. **Cleanup**: Once the workflow is over, Probe starts each external action that asked for it once more, to remove what its steps left behind. See [Cleaning Up After a Run](#cleaning-up-after-a-run)
6. **Error Isolation**: An action that fails or exits fails its step, not Probe

### Built-in Action Management

The built-in actions are part of the Probe binary. Probe runs each one by starting its own executable again as `<executable> builtin-actions <name>`:

```bash
probe workflow.yml  # Starts the built-in actions its steps use

# No separate installation needed for built-in actions:
# http, shell, ssh, smtp,
# file, embedded, hello
```

## Action Best Practices

Whichever action a step uses, the same questions come up: how long to wait, what to do on failure, where the credentials come from, what to assert, and what to hand to the next step.

### 1. Timeout Configuration

Always set appropriate timeouts:

```yaml
# Good: Specific timeouts based on expected response time
- name: Quick Health Check
  uses: http
  timeout: 5s              # Quick ping should respond fast
  with:
    method: GET
    url: "{{vars.api_url}}/ping"

- name: Complex Query
  uses: http
  timeout: 60s             # Complex operations need more time
  with:
    method: GET
    url: "{{vars.api_url}}/complex-report"
```

### 2. Error Handling Strategy

Implement appropriate error handling:

```yaml
# Critical actions - fail fast
- name: Database Connectivity Check
  uses: http
  with:
    method: GET
    url: "{{vars.db_url}}/ping"
  test: res.code == 200

# Non-critical actions - continue on error
- name: Optional Analytics Update
  uses: http
  with:
    method: GET
    url: "{{vars.analytics_url}}/update"
  test: res.code == 200
```

### 3. Secure Configuration

Handle sensitive data properly:

```yaml
# Good: Use environment variables for secrets
- name: Authenticated Request
  uses: http
  with:
    method: GET
    url: "{{vars.api_url}}/secure"
    headers:
      Authorization: "Bearer {{vars.api_token}}"  # From vars

# Good: Use secure SMTP configuration
- name: Send Alert
  uses: smtp
  with:
    addr: "{{vars.smtp_host}}:25"
    from: "probe@example.com"
    to: "ops@example.com"
    session: 1
    message: 1
    length: 500
- name: Bad Example
  uses: http
  with:
    headers:
      Authorization: "Bearer secret-token-123"  # Never do this!
```

### 4. Response Validation

Validate action responses thoroughly:

```yaml
- name: Comprehensive API Test
  uses: http
  with:
    method: GET
    url: "{{vars.api_url}}/users"
  test: |
    res.code == 200 &&
    res.headers["Content-Type"] contains "application/json" &&
    res.body.users != nil &&
    len(res.body.users) > 0 &&
    (rt.sec * 1000) < 1000
  outputs:
    user_count: len(res.body.users)
    response_time: (rt.sec * 1000)
```

### 5. Meaningful Outputs

Define useful outputs for other steps:

```yaml
- name: User Creation Test
  uses: http
  with:
    url: "{{vars.api_url}}/users"
    method: POST
    body: '{"name": "Test User", "email": "test@example.com"}'
  test: res.code == 201
  outputs:
    created_user_id: res.body.user.id
    created_user_email: res.body.user.email
    creation_timestamp: res.body.user.created_at
    response_time: (rt.sec * 1000)
```

## Custom Actions (Advanced)

While Probe comes with powerful built-in actions, you can extend it with custom actions for specialized needs.

### Custom Action Interface

A custom action implements the `sdk.Action` interface:

```go
type Action interface {
    Run(with map[string]any) (map[string]any, error)
}
```

`with` holds the step's `with` parameters. The returned map becomes the step's `req`, `res`, `rt` and `status`, as with the built-in actions. A map in the result may be keyed by strings, numbers or booleans; the keys are sent as text, so `map[int]string{404: "not found"}` arrives as `{"404": "not found"}`. A map with any other kind of key, or two keys that read the same, such as `1` and `"1"`, fails the step with an action error rather than losing entries.

#### Knowing the Step and Keeping State

An action that needs to know the step it runs for, or to keep something from one step to the next, as the http action does for its trace header and its cookies, also implements `sdk.StepAction`:

```go
type StepAction interface {
    Action
    RunStep(call Call) (result, newState map[string]any, err error)
}

type Call struct {
    With    map[string]any    // the step's with parameters
    State   map[string]any    // the state the action left in the job
    Step    Step              // the step it runs for
    Guard   Guard             // what the run allows the action to do
    Actions map[string]string // the names the workflow gives its external actions
    Cleanups *Cleanups        // not nil under a Probe that cleans up once the run is over
    Processes *Processes      // the processes the action leaves running in the background
    Contract *Contract        // the check of the step against a contract, such as an OpenAPI document
    Prompter Prompter         // asks the person running the workflow; nil when no one is there
}

type Step struct {
    RunID   string // the run of probe, the same for every step
    JobID   string
    JobName string
    Index   int    // the position of the step in the job, from 0
    ID      string
    Name    string
    Repeat  int    // which run of a repeated job, from 0
    Attempt int    // which attempt of a retried step, from 1
}
```

Probe tells every such action about the step it runs for; what the action does with it is up to the action. `RunID` is the same for every step of a run, and for a job run by the embedded action.

`Guard` is the guard of the run, set by `--read-only`, `--allow-host` and `--allow-action`. An action keeps to it by returning `sdk.Refuse(...)` for what it does not allow, which fails the step with the kind `refused`; `Guard.ReadOnly`, `Guard.AllowsHost` and `Guard.CheckHost` tell what it allows. An external action declares the kinds of guard it keeps to in `guard` in its `action.yml`, and is refused under a kind it does not declare unless `--allow-action` names it. See [Guard](/guide/concepts/guard).

`Actions` holds the names the workflow gives its external actions under [`actions`](/reference/yaml-configuration#actions), each with the action it stands for in full, and a local one as an absolute path. Probe has already replaced the names in the workflow itself, so an action needs them only to run steps of its own, as the embedded action does for a job file.

`State` is the state the action left in the job, or nil when it left none. Probe keeps `newState` without reading it, and passes it to the action in the next step of the same job that uses it. The state takes the form a result takes, maps keyed by strings, lists and plain values, and one that cannot take it fails the step with an action error. A nil `newState` keeps the state as it was, and so does a step that fails with an action error or times out. Each job keeps the state of each action apart, and each run of a repeated job, and a job run by the embedded action, starts with none. The state is not shown in the output, so it may hold credentials.

#### Cleaning Up After a Run

An action runs in a process that is stopped as soon as its step is done, so what a step leaves behind for the steps after it, such as a container it started, outlives the action. An action that leaves something behind sets `cleanup: true` in its `action.yml` and also implements `sdk.Cleaner`:

```go
type Cleaner interface {
    Action
    Cleanup(call CleanupCall) error
}

type CleanupCall struct {
    RunID string // the run that is over, as Step.RunID named it
}
```

Probe calls `Cleanup` once the workflow is over, whether it passed, failed, or was ended by Ctrl+C, `SIGTERM` or `SIGHUP`:

- **Once for each action**, however many steps and jobs used it, and by whichever name. It is not called for an action no step ran.
- **With the run alone.** The action has to find what to remove by `RunID`, so its steps mark what they make with it, as a container takes a label. Two runs at the same time have different IDs, and neither removes what the other made.
- **After the processes the steps left running in the background are stopped**, and the action first used last, so that what a later step started is gone before what it may depend on.
- **With 30 seconds for each action.** A cleanup that fails or takes longer is told as a warning and changes neither the result nor the exit status of the run.

`Cleanup` must not fail for what is already gone. It can be called for a run in which the step left nothing, more than once for the same run, and, when a signal ends the run, while a step of the action is still running.

What the steps of a job run by the embedded action leave behind stays until the workflow that embeds the job is over, as it does for the jobs of the workflow itself.

`Call.Cleanups` is not nil under a Probe that cleans up, which calls `Cleanup` of an action whose `action.yml` sets `cleanup`. It is nil under a Probe from before there was a cleanup; an action that would leave something behind for good can return an error then. An action that runs steps of its own, as the embedded action does, names the external actions those steps ran with `Call.Cleanups.Add`, for Probe to call them.

An action that leaves a process running in the background, as the shell action does for `background: true`, starts it in a session of its own, so that it outlives the action, and tells Probe of it with `Call.Processes.Add(sdk.Process{PID: pid, Log: logFile})`, also when the step then fails. Probe stops the process group it leads once the workflow is over, or when Ctrl+C, `SIGTERM` or `SIGHUP` ends it, and removes the log file, if any. A Probe from before there were processes does not hear of them, and leaves them running.

An action that checks a step against a contract, as the http action does with `openapi`, tells Probe of the check with `Call.Contract.Report(sdk.ContractCheck{Matched: matched, Violations: violations})`, where `Violations` is empty when the contract allows the request and the response. Probe takes the check as the step's test: the step fails as `contract_request` or `contract_response` when there is a violation, even when its `test` holds, and a step without a `test` is checked by the contract alone. `Matched` is what the contract matched the step to, which `probe coverage` counts, or nil when it has nothing that matches. A Probe from before there were contracts to report does not hear of the check, and takes the step as unchecked. `probe check` does not know which keys of an external action ask for a check, and warns of such a step without a `test` that nothing checks it.

An action that checks what it is given, rather than calls something, returns `sdk.FailCheck("...")` when what it checked does not hold, as the consistency action does for a history that could not have happened. Probe takes it as a failed check of the step, of the kind `check`, as it takes a `test` that is false, and the run exits with status 1, as for a failed test, rather than 3, as for an error of an action, which tells of the environment rather than of what is tested. A step without a `test` is retried on a failed check, when it has `retry`. `sdk.IsCheckFailed` tells it from other errors. A Probe from before there were failed checks takes it as an error of the action.

An action that needs what only the person running the workflow can give, such as the one-time code a server asks for to log in, as the ssh action does, asks for it with `Call.Prompter.Prompt(ctx, sdk.Question{Text: "Verification code: ", Echo: false})`. Probe stops the spinner, asks at the terminal one question at a time however many jobs ask, and returns what was typed; `Echo` false keeps a secret from being shown as it is typed. `Call.Prompter` is nil when standard input is not a terminal, as in CI and under `probe serve`, and under a Probe from before there was a prompter; an action returns `sdk.ErrNoPrompter`, or an error that wraps it, then. An action that calls another through a `Caller` passes its prompter on to it.

A Probe that is killed outright, as by `SIGKILL`, calls nothing. An action can make up for that by removing what earlier runs left when a step of a later run starts.

The [container](/reference/actions/container) action is written this way: it labels each container with `Step.RunID`, and its `Cleanup` removes the containers of that label.

### External Actions

An action can also live outside Probe, in a repository of its own. Probe downloads the executable that serves it and runs it as it runs a built-in action. A step names the action by repository and commit:

```yaml
- name: Ask the API who I am
  uses: github.com/mozership/probe-graphql@<commit SHA>
  with:
    url: https://api.example.com/graphql
    query: '{ viewer { login } }'
  test: res.code == 200
```

The examples in these docs write `<commit SHA>` for the commit to pin, as the commit of a release changes with each release. `probe guide` prints the `uses` line of the latest release of an action, such as `probe guide graphql` for an official one, or `probe guide github.com/<owner>/<repo>` for any; see [`guide`](/reference/cli-reference#external-actions).

`uses` names an external action in one of two forms. A name without a slash is a built-in action.

| Form | Example |
|---|---|
| `github.com/<owner>/<repo>[/<dir>]@<commit>` | `github.com/mozership/probe-graphql@3f2a…` |
| A path starting with `./`, `../` or `/` | `./actions/greet` |

A remote action must be pinned to a full 40-character commit SHA. Tags and branches are refused, because they can be moved to other code after the workflow was reviewed. Only GitHub is supported for now. A local path is taken relative to the workflow file, or, in a job run by the [embedded](/reference/actions/embedded) action, relative to that job file.

Probe resolves every external action before the first job starts. A reference that cannot be resolved fails the run with exit code 2, and a download does not count against a step's timeout. Executables are kept under `probe/actions` in the user's cache directory (`~/.cache` on Linux, `~/Library/Caches` on macOS), so each is downloaded once. `action.yml` is read from GitHub on every run instead, because it holds the digest the executable is checked against, and a copy on disk could have been changed.

#### Naming an External Action

A workflow that uses an external action in several steps can give it a name once, under the top-level `actions`, and use the name in `uses` and in `defaults`:

```yaml
actions:
  graphql: github.com/mozership/probe-graphql@<commit SHA>

jobs:
- name: Who am I
  defaults:
    graphql:
      url: https://api.example.com/graphql
  steps:
  - name: Ask the API who I am
    uses: graphql
    with:
      query: '{ viewer { login } }'
    test: res.code == 200
```

The commit is then written in one place, which is the line to change for a newer release. A name cannot be that of a built-in action, and `--allow-action` takes the action in full, not the name. See [`actions`](/reference/yaml-configuration#actions) for the rules.

#### Published Actions

These external actions are published alongside Probe, each in a repository of its own. Each page describes its parameters and result. `probe guide <name>` prints the `README.md` of the action at its latest release, which describes that release, and starts with the `uses` line that pins it, as do the notes of each release. See [`guide`](/reference/cli-reference#external-actions).

| Action | What it does |
|---|---|
| [agent](/reference/actions/agent) | Tests an application from a task, or a persona and a goal, written in natural language: a model uses it through a real Chrome, an app, an API, a mailbox or a database, and another call of the model judges it from what they showed. It runs with models of Anthropic, OpenAI, xAI, Gemini or the Sakura AI Engine |
| [android](/reference/actions/android) | Drives an app on an Android emulator or device through adb: launches it, taps and types into it, waits for elements, reads their text and takes screenshots |
| [aws](/reference/actions/aws) | Calls AWS services and the services compatible with them, signing each request itself: reads and writes objects in S3, MinIO or Cloudflare R2, receives, sends and deletes messages in SQS, waiting for them with a long poll, and sends a request of your own to any other API of AWS |
| [browser](/reference/actions/browser) | Drives a real Chrome through chromedp: opens pages, reads and types into them, and takes screenshots. It was built into Probe up to v1.21.0 |
| [container](/reference/actions/container) | Starts a container for the steps after it, on a free port and optionally waiting until it is ready, and removes the containers of a run once the run is over. It runs `docker`, or another runtime such as Podman |
| [db](/reference/actions/db) | Runs SQL against MySQL, PostgreSQL and SQLite, and returns the rows it read or the count of rows it changed. Under `--read-only` it runs only a statement that reads, in a read-only transaction. It was built into Probe up to v1.41.0 |
| [dns](/reference/actions/dns) | Asks a DNS server for the records of a name, such as the addresses, the MX or the TXT records, and returns what it answered. A query writes nothing, so it runs under `--read-only`, and under `--allow-host` it asks only a server the run allows. It was built into Probe up to v1.44.0 |
| [github-notes](/reference/actions/github-notes) | Puts the [notes](/reference/yaml-configuration#notes) of a run on GitHub: in a comment on the pull request, the summary of the job, or an issue, and edits the same one on the next run |
| [graphql](/reference/actions/graphql) | Sends a GraphQL query over HTTP, and returns the `data` and `errors` of the response apart |
| [grpc](/reference/actions/grpc) | Calls gRPC and Connect services, streaming included, by reflection or from `.proto` files, and checks the calls against them. It was built into Probe up to v1.41.0 |
| [imap](/reference/actions/imap) | Runs IMAP commands against a mail server in one session: searches, fetches and flags messages, and creates, copies into and deletes mailboxes. Under `--allow-host`, it connects only to a server the run allows. It was built into Probe up to v1.43.0 |
| [ios](/reference/actions/ios) | Drives an app on an iOS simulator through XCUITest: launches it, taps and types into it, waits for elements, reads their text and takes screenshots. It runs on macOS, with Xcode |
| [jmap](/reference/actions/jmap) | Calls [JMAP](https://jmap.io/) methods: fetches the session, fills in the account of each call, and gathers the method errors, which come with HTTP 200, in `res.errors` |
| [mail-latency](/reference/actions/mail-latency) | Reads messages from a Maildir, computes the delivery latency of each one from its `Received` headers, and writes a CSV. It was built into Probe up to v1.21.0 |
| [redis](/reference/actions/redis) | Runs commands on a Redis or Valkey server and returns their replies, with the errors the server answered gathered in `res.errors`. Under `--read-only` it runs only commands known to only read |
| [slack](/reference/actions/slack) | Posts the [notes](/reference/yaml-configuration#notes) of a run, a text, or both to a Slack channel, by an Incoming Webhook or with a bot token |
| [slurm](/reference/actions/slurm) | Submits jobs to Slurm, waits for them to end and reads what they printed, cancels them, and reads the state of the partitions and the nodes. It runs the commands of Slurm with `--json` on a login node over SSH or on the host Probe runs on, or asks slurmrestd, and cancels the jobs of a run once the run is over |
| [websocket](/reference/actions/websocket) | Connects to a WebSocket server, sends and receives messages in order, and returns those it received. A receive takes the next message, a number of them, or every message until the server closes, optionally only those that match |

#### action.yml

The action's directory holds an `action.yml` that says which executable serves it:

```yaml
name: graphql
description: Send a GraphQL query over HTTP
guard: [read-only, allow-host]
params: [url, query, variables, operation_name, headers, timeout]
runs:
  using: binary
  url: https://github.com/mozership/probe-graphql/releases/download/<tag>/probe-graphql_{os}_{arch}
  checksums:
    darwin_amd64: <SHA-256 of probe-graphql_darwin_amd64>
    darwin_arm64: <SHA-256 of probe-graphql_darwin_arm64>
    linux_amd64: <SHA-256 of probe-graphql_linux_amd64>
    linux_arm64: <SHA-256 of probe-graphql_linux_arm64>
```

| Key | Description |
|---|---|
| `runs.using` | Must be `binary` |
| `runs.url` | Where the executable is downloaded from. `{os}` and `{arch}` become Go's `GOOS` and `GOARCH`, such as `linux` and `arm64` |
| `runs.path` | The executable, relative to the action's directory, with the same placeholders. Only a local action can use it |
| `runs.checksums` | SHA-256 digest of the executable for each `<os>_<arch>`, in lowercase hex |
| `guard` | The kinds of guard the action keeps to itself: `read-only`, `allow-host` or both. Probe takes the action at its word and runs it under a guard of those kinds. Without it, the action is refused under any guard unless `--allow-action` names it. See [Guard](/guide/concepts/guard) |
| `params` | The keys the action takes in `with`, for `probe check` to report a key it does not take. Without it, `with` is not checked; `[]` takes no key |
| `res` | The top-level fields of the `res` the action returns, such as `[code, body]`, for `probe check` to warn of a step that reads another. Without it, what a step reads of `res` is not checked; `[]` declares no field, so every read is warned of |
| `contracts` | The keys of `with` that ask the action to check a step against a contract, such as `[proto]` for one that checks a call against `.proto` files, for `probe check` to count a step that gives one as checked, as it counts a step with a `test`. Without it, such a step with no `test` is warned of as unchecked. A key must be one `params` lists, when there is `params` |
| `choices` | The values that the keys of `with` which take only some take, by the key, for `probe check` to report a value it does not take, such as `level: [info, warn]`. A key that takes them in any case is written as `{values: [info, warn], ignore_case: true}`. The values are strings, so quote a number; a step may write it unquoted, as it is compared as the text the action is given. `ignore_case` is the action's word that it takes a value in any case, which `probe check` does not test. A key must be one `params` lists, when there is `params`. A value that holds a template, and an empty one, are not checked, and a key left out takes any value |
| `cleanup` | `true` for an action that Probe is to call once the workflow is over, for it to remove what its steps left behind. Without it, the action is not called. See [Cleaning Up After a Run](#cleaning-up-after-a-run) |

`runs` takes exactly one of `url` and `path`. With `url`, a checksum for the running platform is required, and a download with another digest is refused. The digest is checked again each time the executable is started. The commit in `uses` fixes `action.yml`, and `action.yml` fixes the digest, so the commit decides exactly which executable runs.

A local action with `path` needs no checksum. Give one to have the executable checked as a remote one is.

#### Writing an External Action

The executable serves the action with `sdk.Serve`:

```go
package main

import (
    "fmt"
    "time"

    "github.com/hashicorp/go-hclog"
    "github.com/mozership/probe/sdk"
)

// Greet is served by an executable of its own.
type Greet struct {
    log hclog.Logger
}

func (g *Greet) Run(with map[string]any) (map[string]any, error) {
    start := time.Now()
    sdk.LogParams(g.log, "greet received parameters", with)

    name, _ := with["name"].(string)
    return map[string]any{
        "req":    with,
        "res":    map[string]any{"message": fmt.Sprintf("Hello, %s!", name)},
        "rt":     time.Since(start).String(),
        "status": 0,
    }, nil
}

func main() {
    sdk.Serve(func(log hclog.Logger) sdk.Action {
        return &Greet{log: log}
    })
}
```

The error `Run` returns is what the step's result and the files `--report` writes show, as it is, so word it for the person who reads why the step failed. An action that panics or exits before it returns fails its step with how its process exited and, for a panic, the panic message.

Probe shows the records the action logs by their levels:

- Warning: in every run. Log at this level what the user must see whatever the step's result says.
- Error: only with `-v`, since the error the action returns already says what they would.
- Debug and info: with `-v`, alongside the request and the response of the step, which Probe shows itself. Log at these levels what the action did that its result does not tell, such as a retry.
- Trace: only with `-vv`, along with how Probe starts, calls and stops the action's process. Log at this level what helps to debug the action itself, such as the parameters it received. `sdk.LogParams` and `sdk.LogOutcome` log the parameters, and the result or the error, at this level.

Each record is shown as `[LEVEL] <action>: <message>`, its fields under it as YAML-like lines, maps and lists laid out.

A string the action returns under `report` in its result is printed under the step, each line indented as the step's. Write in it what the reader of the run should see at a glance, such as a verdict and why. The `sdk` package has the marks Probe shows a status by, the icon with its color: `sdk.MarkSuccess` is a green `✓`, `sdk.MarkFailure` a red `✗`, `sdk.MarkNoTest` a blue `△`, `sdk.MarkSkipped` a blue `⏭`, `sdk.MarkWarning` a yellow `⚠︎` and `sdk.MarkInfo` a blue `⏺`, and `sdk.NoteLevelMark` is the mark of a level of the notes. A mark is colored when Probe prints to a terminal, which it tells the action by setting `PROBE_TTY` to `1`, or when `FORCE_COLOR` is `1`, and is its icon alone otherwise:

```go
fmt.Fprintf(&b, "%s %s\n", sdk.MarkSuccess, "the page shows the name")
fmt.Fprintf(&b, "%s %s\n", sdk.MarkFailure, sdk.MarkFailure.Paint("the name is not shown"))
```

Build the action against the `sdk` package of a current Probe. Probe tells an error the action returns apart from a lost connection by a mark the current `sdk` package puts on it; an error without the mark whose gRPC code is `Unavailable` makes Probe wait a moment to see whether the process exited.

Build it for every platform it supports, publish the executables, and commit an `action.yml` with their URLs and digests. Users then pin the commit that holds that `action.yml`. [mozership/probe-graphql](https://github.com/mozership/probe-graphql) does this with GoReleaser and a workflow that commits the digests after each release.

`probe manifest` writes the `action.yml` of a release. It reads the `action.yml` of the repository, puts the tag in `runs.url` and the digests of the checksums file in `runs.checksums`, and prints the result:

```bash
probe manifest "$GITHUB_REF_NAME" dist/checksums.txt > "$RUNNER_TEMP/action.yml"
cp "$RUNNER_TEMP/action.yml" action.yml
```

In a GitHub Actions run started by a tag, `GITHUB_REF_NAME` is that tag.

The name, the description, `guard`, `params`, `res`, `contracts`, `choices` and `cleanup` are kept as `action.yml` has them, so `action.yml` is the one place they are written in.

For a new action, `probe manifest init` prints the `action.yml` to start from. Give it the GitHub repository that will publish the action, fill in the description, `guard`, `params`, `res`, `contracts`, `choices` and `cleanup`, and commit it; the first release then puts its tag and digests in:

```bash
probe manifest init mozership/probe-greet > action.yml
```

See [`manifest`](/reference/cli-reference#manifest) for what both take.

The executables are built from modules whose licenses mostly ask to go with a copy in binary form. `probe licenses` prints the licenses of every module the action in the working directory is built from, and of the Go standard library, and fails when a module has no license file to pass on. With GoReleaser, write it before the build and publish it beside the executables, and add `THIRD_PARTY_LICENSES` to `.gitignore`. The release job needs `probe` on `PATH`, as it does for `probe manifest`, which [probe-action](https://github.com/mozership/probe-action) with `install-only: true` puts there:

```yaml
before:
  hooks:
    - sh -c "probe licenses > THIRD_PARTY_LICENSES"
release:
  extra_files:
    - glob: THIRD_PARTY_LICENSES
```

See [`licenses`](/reference/cli-reference#licenses) for what it prints.

While developing, point a local `action.yml` at the executable you build:

```yaml
runs:
  using: binary
  path: probe-greet
```

```yaml
- name: Say hello
  uses: ./greet
  with:
    name: probe
  test: res.message == "Hello, probe!"
```

#### Reading Parameters into a Struct

The `sdk` package reads the parameters of a step into a struct as the built-in actions read theirs, by the `map` tags of its fields:

| Function | What it does |
|----------|--------------|
| `sdk.DecodeParams(with, &req)` | Fills `req` from `with`. A field tagged `validate:"required"` must be given. A number field takes a number or a decimal string that fits it, and refuses a fraction or a value out of range; a bool field takes a bool, `0` or `1`, or a string such as `"true"`; a `map[string]string` field takes strings, numbers and bools as their text and `null` as an empty string, and refuses a list or a map. The error names the field |
| `sdk.EncodeResult(res)` | Turns a struct into the map `Run` returns, keyed by the same tags |
| `sdk.ParamNames(Req{})` | Lists the parameters a struct takes, in the order of its fields, such as for `params` in `action.yml` |
| `sdk.ParseTimeout(v)` | Reads a timeout as the built-in actions do: `"30s"`, a number of seconds, or a numeric string, and refuses anything else and zero |

```go
type Req struct {
    Name   string `map:"name" validate:"required"`
    Repeat int    `map:"repeat"`
}

type Res struct {
    Message string `map:"message"`
}

func (g *Greet) Run(with map[string]any) (map[string]any, error) {
    req := Req{Repeat: 1}
    if err := sdk.DecodeParams(with, &req); err != nil {
        return nil, err
    }
    res, err := sdk.EncodeResult(Res{Message: strings.Repeat("Hello, "+req.Name+"! ", req.Repeat)})
    if err != nil {
        return nil, err
    }
    return map[string]any{"req": with, "res": res, "status": 0}, nil
}
```

#### Calling an Action from an Action

An action that drives a target through the action of that target, as an agent drives an app through probe-ios, calls it with `sdk.Caller`. Each call is what a step of the workflow would be, for the step the calling action runs for:

```go
func (a *Agent) RunStep(call sdk.Call) (map[string]any, map[string]any, error) {
    caller := sdk.NewCaller(call, "")
    res, err := caller.Call(ctx, "ios", map[string]any{"app": "com.apple.Preferences", "actions": actions})
    if err != nil {
        return nil, nil, err // a Refused error refuses the step
    }
    tree := res.Result["res"]
    // ...
}
```

- **Names.** `uses` is read as a step's is: a name the workflow gives an action under [`actions`](/reference/yaml-configuration#actions), an external action, or an action of Probe. A local action that `actions` does not name is taken relative to the directory given to `NewCaller`.
- **Guard.** On the first call of an external action, what its `action.yml` declares under `guard` is put in the guard of the run, and an action that does not keep to the guard is refused with an `sdk.Refused` error, unless `--allow-action` names it. An action the guard refuses is not fetched.
- **Run.** The action is told the step of the calling action, so that `Step.RunID` is the run's.
- **State.** The caller keeps the state each action leaves, and gives it to the next call of that action, as a job does. Make one caller for a step, and call through it.
- **Cleanup.** An action whose `action.yml` sets `cleanup` is cleaned up once the run is over, once however many times it was called, as are the processes it leaves running.
- **Contract.** `CallResult.Contract` is the check the action made against a contract, such as the `openapi` of the http action. Probe does not take it as the test of the calling step; the calling action decides what it means.
- **Log.** The records of the action go to stderr, at their levels, and Probe shows them as it shows those of the calling action. The credentials of what the action was given and returned are hidden in them, although the step of the calling action was not given them.
- **Timeout.** Once the context of `Call` is done, the action is sent `SIGTERM`, and killed two seconds later. A call whose context is done while the action is being fetched returns at once.

An action of Probe is started from the probe that runs the calling action, which the CLI names in `PROBE_EXECUTABLE`. Under a Probe that does not set it, calling an action of Probe is an error that says so, and external actions can still be called.

### Building a Custom Action into Probe

A custom action can instead be built into Probe itself. Probe runs each built-in action in a process of its own, by starting its own executable again as `<executable> builtin-actions <name>`. Such an action therefore lives in your own build of Probe: a program that uses Probe as a library, serves your action under that subcommand, and hands the other names to the built-in actions.

```go
package main

import (
    "fmt"
    "os"
    "time"

    "github.com/hashicorp/go-hclog"
    "github.com/mozership/probe"
    "github.com/mozership/probe/sdk"
)

// Greet is a custom action, used as `uses: greet`.
type Greet struct {
    log hclog.Logger
}

func (g *Greet) Run(with map[string]any) (map[string]any, error) {
    start := time.Now()
    sdk.LogParams(g.log, "greet received parameters", with)

    name, _ := with["name"].(string)
    return map[string]any{
        "req":    with,
        "res":    map[string]any{"message": fmt.Sprintf("Hello, %s!", name)},
        "rt":     time.Since(start).String(),
        "status": 0,
    }, nil
}

func main() {
    // Probe runs every action by starting this executable again
    // as `<executable> builtin-actions <name>`.
    if len(os.Args) == 3 && os.Args[1] == sdk.BuiltinCmd {
        name := os.Args[2]
        if name == "greet" {
            sdk.Serve(func(log hclog.Logger) sdk.Action {
                return &Greet{log: log}
            })
            return
        }
        if serve, ok := probe.BuiltinAction(name); ok {
            serve()
            return
        }
        fmt.Fprintf(os.Stderr, "unknown action: %s\n", name)
        os.Exit(1)
    }

    p := probe.New(os.Args[1], false)
    if err := p.Do(); err != nil {
        fmt.Fprintln(os.Stderr, err)
    }
    os.Exit(p.ExitStatus())
}
```

Build it and run a workflow with the resulting binary in place of `probe`:

```yaml
- name: Say hello
  uses: greet
  with:
    name: probe
  test: res.message == "Hello, probe!"
```

## What's Next?

Now that you understand the action system, explore:

1. **[Expressions and Templates](/guide/concepts/expressions-and-templates)** - Learn dynamic configuration and testing
2. **[Data Flow](/guide/concepts/data-flow)** - Understand how data moves between actions
3. **[How-tos](/guide/how-tos/api-testing)** - See practical action usage patterns

Actions are the workhorses of Probe. Master the built-in actions and understand how Probe runs them to build powerful, extensible automation workflows.
