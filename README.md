# Go MSDK

Go library for composing Microships applications. The `configs` package loads [MSA 0.4.0, format 3](https://github.com/microships/msa/tree/v0.4.0) bindings for Entry and Exit. The [rate limit component](#rate-limits) controls admissions per key. [Timeouts](#timeouts) bound the time available for an operation. [Retry](#retry) repeats selected failures within that budget. A [circuit breaker](#circuit-breaker) pauses calls to an unhealthy dependency.

[Compose HTTP adapters](#compose-http-adapters) · [Load configuration](#load-at-startup)

## Install v0.2.0

From an application module using Go 1.25 or newer, install the configuration package. All flow components and HTTP adapters belong to the same module.

```sh
go get github.com/microships/go-msdk/configs@v0.2.0
```

## Try the examples

Run these commands from the SDK repository root. The factory example prints the adapter selected for each environment. The breaker example simulates an unhealthy dependency in memory.

```sh
MSA_ENV=local go run ./examples/factory
MSA_ENV=stage go run ./examples/factory
MSA_ENV=local go run ./examples/http_key
go run ./examples/breaker
go vet ./...
go test -race ./...
go doc ./configs
```

## Compose HTTP adapters

Build components once at startup and share them for the lifetime of the routes or dependency.

### Incoming requests

Wrap any `http.Handler` after authentication. See the [complete example](examples/http_key/main.go) for imports and environment settings.

```go
limiter, err := ratelimit.New(policy)
if err != nil { return err }
budget, err := timeout.New(duration)
if err != nil { return err }

limit := middleware.RateLimit(limiter, keygen.BySubject())
deadline := middleware.Timeout(budget)
protect := middleware.Chain(limit, deadline)
mux.Handle("GET /users/{id}", protect(readUser))
```

`Chain(a, b)(handler)` runs in request order, equivalent to `a(b(handler))`. For a single middleware use `limit(readUser)` directly. Sharing the same limiter across routes shares their budgets. Use separate limiters for independent budgets.

Have authentication set `keygen.WithAttributes` before admission. Choose `BySubject()` for one budget per user, `BySubjectAndDevice()` for a separate budget per pair, or `ByRemoteIP()` for the direct peer. The [configurable example](examples/http_key/main.go) uses an ordered key specification for custom groupings.

### Outgoing calls

Wrap a replay-safe function with signature `func(context.Context) (*http.Response, error)`. Each attempt must create its own request and body.

```go
retryHTTP := httpretry.New(retryPolicy, httpretry.Rule{Statuses: []int{503}})
breakerHTTP := httpbreaker.New(breaker, httpbreaker.Rule{Statuses: []int{502, 503}})
read := retryHTTP(breakerHTTP(send))

response, err := read(ctx)
```

The breaker sees each attempt. With these rules an open circuit stops the retry loop. Each adapter copies its status list. Use concurrency-safe callbacks and close the final response body. The [retry](examples/retry/main.go) and [breaker](examples/breaker/main.go) examples load rules from JSON. The original `httpretry.Do` and `httpbreaker.Do` remain available.

## Load at startup

```go
import "github.com/microships/go-msdk/configs"

// In the composition root
app, err := configs.Load(".", "")
if err != nil {
    return err
}
store, err := userStore(app.Exit)
if err != nil {
    return err
}
// Inject store into Core. Give entry factories app.Entry.
```

[The factory example](examples/factory/main.go) builds a plan for SQLite in local and memory in stage. It opens no database. Each factory calls `exits.Get("userStore")`, checks `port.Contract`, switches on `port.Adapter.Name` and reads only its own parameters.

| API | Result |
| --- | --- |
| `configs.Load(root, env)` | `*Config, error` for literal plugs |
| `configs.LoadWithPolicy(root, env, allow)` | Same snapshot with authorized input resolution |
| `configs.LoadPorts(configs.Exit, env)` | Fresh load from the working directory, returning only the requested zone |
| `app.Entry.Get(key)`, `app.Exit.Get(key)` | `Port, bool` with zone, key, contract and adapter |
| `ports.Len()` | Number of ports in this zone |
| `app.Variable(name)` | Public file value and presence flag |
| `port.Adapter.Params.Text/Integer/Float/Boolean(key)` | `string`, `int64`, `float64` or `bool` with a success flag |

The port index supports concurrent reads. Pass the same `Ports` value to every factory in a zone. A lookup returns a copy of the port metadata with read-only parameter access.

## Trusted input policy

The production example declares two references. Keep this allowlist in trusted application code. The host should also check that the release is the one it intends to run.

```go
func allow(r configs.Reference) bool {
    if r.Name != "users" || r.Version != "1.0.0" || r.Env != "production" ||
        r.Zone != configs.Exit || r.Port != "userStore" || r.Adapter != "mysql" {
        return false
    }
    return (r.Param == "host" && r.Variable == "USERS_HOST" && !r.Secret) ||
        (r.Param == "password" && r.Variable == "USERS_PASSWORD" && r.Secret)
}

// app, err := configs.LoadWithPolicy("examples/users", "production", allow)
```

See [the configuration tests](configs/configs_test.go) for isolated process and private file examples.

## Binding model

The identity of a port is `(zone, pKey)`. The same key can appear in both zones. A contract may have several compatible implementations, and one implementation can support several contracts. The selected environment supplies exactly one plug for each port.

```text
(zone, pKey, environment) -> (adapter name, typed parameters)
(exit, userStore, local)  -> (sqlite, { path = "users.db" })
(exit, userStore, stage)  -> (memory, {})
```

The [MSA binding equation](https://github.com/microships/msa/blob/v0.4.0/msd/intro.md#L254) maps directly to the SDK. For `exit.userStore` the lookup is `app.Exit.Get("userStore")`.

| MSA term | SDK representation | Local example |
| --- | --- | --- |
| Direction `d` | `app.Exit` | `exit` |
| Port key `pKey` | Lookup argument | `userStore` |
| Port value `pValue` | `port.Adapter` | Selected adapter and parameters |
| Adapter key `aKey` | `port.Adapter.Name` | `sqlite` |
| Adapter parameters `aValue` | `port.Adapter.Params` | `path = "users.db"` |

The factory uses `pKey` directly. It needs no separate factory key. A rate limit key identifies a bucket at request time and is independent of this startup lookup.

A dedicated factory per port is a convenient application convention. The factory knows its port key. The plug chooses the adapter. The application registers constructors, checks implementation-specific constraints, manages resources and injects the resulting interface into Core.

```mermaid
flowchart LR
  P[ports.toml] --> L[Load and validate]
  A[adapters.toml] --> L
  E["plugs/&lt;env&gt;.toml"] --> L
  L --> I[Authorize and resolve inputs]
  I --> C[Config]
  C --> F[Port factory]
  F --> D[Concrete adapter]
  D -->|implements| K[Core interface]
```

## Files and lifetime

Pass the project root that contains [`.mship/`](examples/users/.mship). Each load reads the manifest, selected public settings and both inventories, catalogs and plug files. Empty zones use empty TOML files. The SDK validates command declarations without executing them.

| File under `.mship/` | Purpose |
| --- | --- |
| `mship.toml` | Release identity, format and optional default environment |
| `variables/<env>.env` | Required public engine settings |
| `config/<zone>/ports.toml` | Contracts and entry transport or exit operations |
| `config/<zone>/adapters.toml` | Compatible implementations and parameter types |
| `config/<zone>/plugs/<env>.toml` | Adapter selection and flat parameters |
| `secrets/<env>.env` | Optional, read only for authorized private inputs missing from the process |

Environment precedence is the explicit argument, process `MSA_ENV`, manifest `env`, then `local`. Empty selectors are skipped. Valid names are `local`, `stage` and `production`. The older `prod` spelling is rejected.

Load once per startup attempt. Lookups perform no disk or environment reads. An existing snapshot is independent of subsequent changes. Call the loader again to create a new snapshot. The SDK has no global cache, background watcher or automatic retry.

## Values and failures

- Read both settings files as UTF-8 `NAME=value`. Values are literal after the first equals sign. Public engine settings stay separate from plug references. The host selects allowed engine overrides from the process and validates them.
- Exact scalar types are `string`, `integer`, finite `float`, `boolean` and `secret`. Accessors never coerce values. Check the accessor result before construction.
- `$NAME` requests a scoped input. `$$price` yields the literal `$price`. Expansion happens once. Public string references read only authorized process values. Secrets require a reference. A present process value overrides the private file, including an empty value that fails validation.
- Missing plugs, incompatible contracts or transports, unknown parameters, type mismatches, denied references and missing or empty referenced inputs abort the load. No partial configuration is returned. Keep resolved values out of logs.
- Use trusted project directories. Run `mua vet --all` in the application to validate every environment and HTTP routing, including origin and route collisions. The library binds the selected environment. It does not send requests, launch commands, open databases or test supplier readiness.

## Rate limits

Create one limiter per rule at startup. The **policy** defines a maximum number of admissions per rolling window. The **key** selects a separate budget on each call. For example, a login handler could use the peer IP and a read handler could use the authenticated subject. Two limiters keep separate histories even for the same key.

| Input | Meaning |
| --- | --- |
| Limit | Positive maximum admissions for each key |
| Window | Positive lifetime of one admission |
| Max keys | Positive maximum distinct keys with live tickets per limiter |

Use stable, bounded keys chosen by the host. An empty key places all its callers in one shared budget. Each limiter keeps state in memory within one process. A restart resets it and replicas have separate budgets.

Import `github.com/microships/go-msdk/components/flow/ratelimit`.

```go
// At startup
reads, err := ratelimit.New(ratelimit.Policy{
    Limit: 2, Window: 10 * time.Second, MaxKeys: 1_000,
})
if err != nil {
    return err
}

// In a request handler
decision, err := reads.TryAcquire(key)
if err != nil {
    return err
}
if !decision.Allowed {
    // Reject the request. decision.RetryAfter gives the earliest retry.
    return errTooManyRequests
}
// Run the operation. decision.Remaining is the available budget.
```

Use `reads.Wait(ctx, key)` when work may wait for admission. It returns an allowed decision or an error. Supply a context deadline to bound waiting. Both methods return `ratelimit.ErrCapacity` immediately if admitting a new key would evict live tickets.

Run the [public settings example](examples/ratelimit/main.go) from the repository root.

```sh
MSA_ENV=local go run ./examples/ratelimit
MSA_ENV=stage go run ./examples/ratelimit
MSA_ENV=local READ_USER_LIMIT=1 go run ./examples/ratelimit
```

The host reads `READ_USER_LIMIT`, `READ_USER_WINDOW_MS` and `READ_USER_MAX_KEYS` from [public settings](examples/users/.mship/variables). The named process overrides take precedence. The example allows two reads in ten seconds per user locally and four in thirty seconds in stage. The third immediate read by user 42 is therefore denied locally. User 7 still has a fresh budget.

### How a slot becomes available

With a limit of two and a ten-second window, the active interval at time *t* is *(t − 10 s, t]*.

| Time | Attempt for A | Live admission times for A | Remaining | Earliest retry on denial |
| --- | --- | --- | --- | --- |
| 0 s | Allowed | 0 | 1 | — |
| 3 s | Allowed | 0, 3 | 0 | — |
| 7 s | Denied | 0, 3 | 0 | 3 s |
| 10 s | Allowed | 3, 10 | 0 | — |

Each admission stays in its key's queue for the full window, even if the work finishes earlier. Denials add nothing. A second queue records admission order across keys. The next attempt removes expired tickets and empty keys, including those belonging to inactive callers. There is no background cleanup task. Each ticket enters and leaves once. Space is bounded by the limit times the maximum number of keys, plus key storage.

Waiting callers sleep outside the lock until the oldest relevant ticket expires. They compete again on wake. The retry delay is an estimate, with no reservation or FIFO guarantee. Cancellation while sleeping consumes no ticket. For HTTP responses, round a positive retry duration up to whole seconds for `Retry-After`.

## Composite keys and HTTP admission

Compile a [key specification](examples/http_key/key.json) at startup. A field names a dimension and selects an extractor from a registry owned by the application. The order in the array is the order in the key.

```json
[
  { "name": "user", "source": "subject" },
  { "name": "device", "source": "device_id" }
]
```

With local defaults the first two phone requests by user 42 succeed, the third returns 429 and the desktop request succeeds. Remove the second field and run again. The desktop request now shares the phone's budget. For simultaneous per-user and per-device limits, create two independent policies. Checking two policies sequentially can consume the first ticket even if the second policy denies admission.

Run the [net/http example](examples/http_key/main.go) with `go run ./examples/http_key`. It sends four in-memory requests. Change the budget without editing code with `READ_USER_LIMIT=1 go run ./examples/http_key`.

```go
sources := keygen.Sources()
generator, err := key.New(spec, sources)
if err != nil {
    return err
}
handler := middleware.RateLimit(limiter, generator)(next)
```

Use `keygen.WithAttributes(r, attrs)` before calling the handler. The built-in IP extractor reads the address and port in `r.RemoteAddr`. Add a custom `key.Extractor[*http.Request]` to the source map before compiling. Each extractor returns a string and a presence flag. Extractors must support concurrent calls.

For non-HTTP inputs use `key.New[T]` with a registry for your input type. Call `generator.Generate(input)` and pass `k.Encoded()` to `limiter.TryAcquire` after checking the error.

| Built-in source | Value |
| --- | --- |
| `subject` | Verified authenticated subject |
| `device_id` | Verified device identifier |
| `route` | Stable operation name or route template |
| `method` | HTTP method |
| `remote_ip` | TCP peer IP without port, with IPv4-mapped addresses normalized |

Supply the first three attributes through trusted authentication and routing code. The built-ins ignore forwarding and identity headers. A proxy can cause several clients to share one peer IP. Use a trusted proxy-aware extractor if required.

- Each generator retains the selected extractors in order. Input values live only for a single call. Empty specifications, duplicate names and unknown sources fail at construction.
- The compact UTF-8 JSON array contains only the ordered values, for example `["42","phone"]`. Both SDKs use the escaping of Go's `encoding/json.Marshal`. Use a dedicated limiter per specification. Keys can contain private identifiers, so keep encoded values out of logs.
- Missing or empty values and keys exceeding 4096 encoded bytes return HTTP 400 before admission. A full window returns 429 with `Retry-After` rounded up to seconds. Unavailable limiter capacity returns 503. Rejections use `Cache-Control: no-store`. The adapter forwards admitted requests without reading the body.

## Timeouts

Create a [policy](components/flow/timeout/timeout.go) once and start a fresh deadline for each operation. The earlier of the parent deadline and the configured duration wins. Manual cancellation of the parent also propagates.

```go
// At startup
policy, err := timeout.New(2 * time.Second)
if err != nil {
    return err
}

// In a handler
ctx, cancel := policy.Context(r.Context())
defer cancel()
user, err := store.ReadUser(ctx, id)
```

Use `timeout.Run(parent, policy, work)` when the work has signature `func(context.Context) (T, error)`. It releases the timer, skips already canceled calls and discards late results. Check `errors.Is(err, context.DeadlineExceeded)` or `errors.Is(err, context.Canceled)`. Operation errors pass through while the context is active.

Cancellation is cooperative. Run executes synchronously and waits for the function to return. Pass the derived context to each downstream call. A database write already in progress can still commit.

For bounded HTTP responses, `middleware.Timeout(policy)(next)` wraps Go's `http.TimeoutHandler`. It sets the request context deadline, buffers the response and returns 503 on timeout. Use a separate approach for streaming or upgraded connections. Place the rate limit outside this wrapper to reject excess calls before starting a handler.

Run the [example](examples/timeout/main.go) from the project root. The host reads `READ_USER_TIMEOUT_MS` from public settings or the process. With a 100 ms budget the 10 ms call succeeds and the 300 ms call expires. At 500 ms both succeed.

```sh
MSA_ENV=local go run ./examples/timeout
MSA_ENV=local READ_USER_TIMEOUT_MS=500 go run ./examples/timeout
```

## Retry

Create a policy at startup and pass the operation and retry rule at the call site. A maximum of three retries means at most four calls, including the first attempt. Zero retries still performs the first call. Each invocation starts its own counter. Success, an unselected failure or exhaustion returns the last result immediately.

| Backoff | Delay before retry number *n*, starting at 1 | Example with 100 ms initial and 500 ms cap |
| --- | --- | --- |
| Linear | min(cap, step × n) | 100, 200, 300, 400, 500 ms |
| Exponential | min(cap, initial × 2^(n − 1)) | 100, 200, 400, 500, 500 ms |
| Full jitter | Uniform sample from zero up to the base delay, excluding the upper bound | Wrap either strategy or a custom function |

The built-ins cap the delay before arithmetic can overflow. A zero base delay is immediate. Supply a custom function of the retry number to implement another schedule.

Import `github.com/microships/go-msdk/components/flow/retry`. The [component](components/flow/retry/retry.go) works with operations that receive a context. An enabled policy requires a backoff function.

```go
policy := retry.Policy{
    MaxRetries: 3,
    Backoff: retry.FullJitter(retry.Exponential(100*time.Millisecond, 2*time.Second)),
}
ctx, cancel := context.WithTimeout(parent, 5*time.Second)
defer cancel()
result, err := retry.Run(ctx, policy, read, func(err error) bool {
    return errors.Is(err, ErrBusy)
})
```

For custom values, use `retry.RunWhen` and return a `retry.Decision`. The classifier runs only when retries remain. Release resources owned by a result before requesting another attempt. The context interrupts backoff and prevents the next call. Pass it to the underlying I/O to cancel active work.

The [HTTP adapter](adapters/http/httpretry/retry.go) accepts a fresh request function, an explicit status list and an optional transport error predicate.

```go
rule := httpretry.Rule{
    Statuses: []int{429, 502, 503, 504},
    OnError: func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) },
}
response, err := httpretry.Do(ctx, policy, rule, send)
```

The adapter closes intermediate response bodies before sleeping. The caller owns the final body, including a final 503. Run `go run ./examples/retry` from the repository root to try a [simulated read](examples/retry/main.go).

### Choosing retryable calls

The [example policy](examples/retry/policy.json) is application configuration. Edit the status list, retry count, strategy, delays and jitter independently. The example simulates a temporary transport failure, then HTTP 503 and finally 200. Removing 503 from the list stops it at the second call. The application chooses the error predicate in code.

- Only repeat operations that are safe to replay. For writes, establish idempotency before enabling retries and reuse the same idempotency key across attempts. Rebuild request bodies each time.
- Only the listed responses and explicitly selected transport errors trigger retries. For selected statuses a valid `Retry-After` in seconds or HTTP date sets a minimum wait. An invalid hint falls back to the configured schedule.
- The server minimum can exceed the local backoff cap. Set an overall deadline so the retry loop cannot outlive the caller's budget. An attempt timeout alone leaves the total duration unbounded by that timeout.

## Circuit breaker

Share one breaker per dependency or operation across callers. The [example policy](examples/breaker/policy.json) trips after two selected failures in ten seconds. It uses a short 250 ms cooldown so the example runs quickly. The host chooses these values and the failure classifier.

| Setting | Meaning |
| --- | --- |
| `failure_threshold` | Count of qualifying failures that trips the circuit |
| `window_ms` | Rolling interval for completed failures, excluding the exact left boundary |
| `open_for_ms` | Fixed time to block new calls after each trip |
| `statuses` | HTTP status codes classified as failures by the adapter |

```mermaid
stateDiagram-v2
  Closed --> Open: threshold reached
  Open --> HalfOpen: fixed cooldown elapsed
  HalfOpen --> Closed: healthy probe
  HalfOpen --> Open: failed probe
  HalfOpen --> HalfOpen: inconclusive probe
```

Failures need not be consecutive. A healthy response while closed leaves recent failures in the window. The call that trips the breaker receives its actual result. While open, calls fail immediately without invoking the operation. After the cooldown the next caller runs a single probe. Other callers are rejected until the probe finishes. A healthy probe clears the failure history. A failed probe starts another cooldown of the same duration. A canceled or neutral probe makes room for another probe.

The breaker uses a monotonic clock and checks elapsed time on demand. State is process-local. Already running operations continue after a trip, but their late results cannot alter the next generation. Use a timeout on the operation so a stalled probe can finish or be canceled.

Import `github.com/microships/go-msdk/components/flow/circuitbreaker` as `cb` and `github.com/microships/go-msdk/adapters/http/httpbreaker` for HTTP calls.

```go
breaker, err := cb.New(cb.Policy{
    FailureThreshold: 5,
    Window: 10 * time.Second,
    OpenFor: 30 * time.Second,
})
if err != nil {
    return err
}
rule := httpbreaker.Rule{
    Statuses: []int{502, 503, 504},
    OnError: func(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) },
}
response, err := httpbreaker.Do(ctx, breaker, rule, send)
```

Use `cb.Run(ctx, breaker, work, isFailure)` for ordinary errors or `cb.RunWhen` to classify results as `Success`, `Failure` or `Ignore`. A canceled parent context does not count against the dependency. The operation must honor cancellation. A blocked call returns `cb.ErrOpen`. The caller owns any returned HTTP response body.

Run `go run ./examples/breaker` for a [network-free simulation](examples/breaker/main.go).

### Classification and retry order

The HTTP adapter counts only selected statuses and transport errors. Other 2xx and 3xx responses signal health. Unselected errors and other statuses, including a typical 400, are neutral. The transport-independent component has no HTTP or gRPC codes.

Put the breaker inside retry to count each attempt. Exclude open-circuit rejections from the retry predicate. Put the breaker outside retry to classify only the final result of each logical operation. The retry schedule and the fixed open duration are independent.

## License

[MIT](LICENSE). Include the copyright and permission notices when distributing copies or substantial portions.
