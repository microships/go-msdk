# Go MSDK

Go library for composing Microships applications. The `configs` package loads [MSA 0.4.0, format 3](https://github.com/microships/msa/tree/v0.4.0) bindings for Entry and Exit.

## Try the example

Use Go 1.25 or newer. Run from this checkout.

```sh
MSA_ENV=local go run ./examples/factory
MSA_ENV=stage go run ./examples/factory
go vet ./...
go test -race ./...
go doc ./configs
```

To use this unreleased checkout from another module, point Go at its local directory.

```sh
go mod edit -replace github.com/microships/go-msdk=/absolute/path/to/go-msdk
go get github.com/microships/go-msdk/configs
```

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

## License

[MIT](LICENSE). Include the copyright and permission notices when distributing copies or substantial portions.
