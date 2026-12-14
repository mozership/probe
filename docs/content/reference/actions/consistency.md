# Consistency Action

The `consistency` action checks what steps running at the same time saw of a service: whether there is an order of their operations, each taking effect at a moment between its start and its end, in which a single copy of a model, such as a register or a counter, gives every result that was seen. This is linearizability. Use it to find what a test of each response cannot: a stale cache, a lagging replica, a lost update, or a reservation taken twice, which show only when calls overlap.

The steps that call the service record their attempts with [`history`](/reference/yaml-configuration#history), and a step of `consistency`, in a job that needs theirs, is given the history to check.

## Basic Syntax

Two jobs write a value while a third reads it, and a fourth checks that the reads could have come from one value that the writes replaced in some order:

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

Each job is run as many times as `repeat` says, so the calls of the three jobs overlap. The job that checks has `always: true`: an operation that timed out fails its job, and that is when the history is most worth checking.

## Parameters

| Key | Required | Default | Description |
|---|---|---|---|
| `model` | Yes | | What the service is meant to act as: `register`, `counter` or `set`. See [Models](#models) |
| `history` | Yes | | The history to check, as `histories` gives it: `"{{ histories.<name> }}"` |
| `initial` | No | the model's | The value before any operation: `null` for a register, `0` for a counter, `[]` for a set |
| `time_limit` | No | `1m` | How long the check may take, as a duration such as `30s` |

## Response

| Field | Type | Description |
|---|---|---|
| `res.result` | String | `ok`, as a step of the action passes only when the history could have happened |
| `res.operations` | Integer | The number of operations checked |
| `res.keys` | Integer | The number of keys they were checked by; `1` when they have none |
| `req.model` | String | The model given |
| `req.operations` | Integer | The number of operations given |
| `status` | Integer | `0` |

A step of the action needs no `test`. It fails, with the kind `check`, as a step whose `test` is false does, when the history could not have happened in any order, and tells which operations cannot be put in one: the longest order the check found, and the operation that could not come next. It fails in the same way when the check does not come to an answer within `time_limit`, as a history too long to check is not one shown to be correct, and when more than 12 operations of one key of a counter or a set did not end: each may have taken effect or not, so the values the counter or the set may hold double with each, which no time limit is enough for. A register holds one value whichever took effect, and is checked with any number. It fails as an error of the action when the history cannot be checked: an operation the model does not have, a value that could not be evaluated, or a value the model does not take, such as text added to a counter.

## Models

| Model | Operations | Value |
|---|---|---|
| `register` | `write`, `read` | A write replaces the value, which a read gives |
| `counter` | `add`, `read` | An add adds a number, which may be below zero, and a read gives the sum. Numbers are summed exactly, each as the decimal JSON writes it, so a read of `0.3` after adds of `0.1` and `0.2` holds, and one of `0.30000000000000004`, which a sum in a floating point number gives, does not |
| `set` | `add`, `remove`, `read` | An add puts a value in, a remove takes it out, and a read gives the values as a list, in any order |

Values are compared as JSON: `1` and `1.0` are the same, as are objects whose keys come in another order. A value that is not JSON, such as `NaN`, cannot be checked.

## How Operations Are Recorded

A step's `history` records each attempt of the step: each attempt of a `retry`, each run of a `repeat` and each entry of an `iteration` is an operation.

- An operation starts just before the action runs and ends when its result comes back. The span includes the start of the action, so it is a little wider than the call: a wider span allows more orders, so it may hide a fault, but it cannot report one that is not there.
- An attempt whose action failed or timed out may still have taken effect, so a write, an add or a remove that did not end is checked as one that may take effect at any moment after its start, or never. One that ended but that `ok` says was not done, such as a write the service answered with an error, is checked the same way.
- A read that did not end, or that `ok` says was not done, gave no value, and is not recorded.
- A step that Probe refuses to run, under `--read-only` or `--allow-host`, sent nothing, and is not recorded. A refusal that an action returns once it has run is recorded as an operation that did not end, as an error is, since what it refused may come after a request was sent: the http action refuses a redirect to a host that is not allowed after the request that led to it reached the service.

The value of a write, an add or a remove is evaluated before the attempt, as it is known whether or not the attempt ends, and the value of a read from `res` after it.

## Examples

### A Counter

Stock taken by orders placed at the same time is never lost:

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

### A Value for Each Key

`key` names the value an operation is of, for a service that keeps one for each key. The operations of each key are checked apart, which makes a long history checkable:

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
