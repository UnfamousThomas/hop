# hop

Jump to the right kubectl context, ssh host or tool by describing it. Every kind of target is a plugin, and you can install or write your own.

```console
$ hop api east live        # switch kubectl to the example-api on east, live
$ hop ssh redis dev 2      # ssh to a matching host
$ hop redis dev            # several match: a fuzzy picker opens, pre-filtered
$ hop api live -a kubectl -- get pods    # another action of the same target
$ hop -                    # back to the previous target
$ hop                      # open the picker
```

Words match in any order, through aliases you define. Exactly one match (or one clearly best match) runs immediately; anything else opens a picker. Dangerous targets (by default `env: live`) are shown in red and ask for confirmation first.

hop never rewrites your kubeconfig and never copies credentials. Switching a kube context is per shell: hop writes a tiny overlay file that holds only `current-context` and puts it first in `KUBECONFIG` for that terminal. kubectl, k9s, helm and friends just follow.

## Install

```sh
go install github.com/UnfamousThomas/hop/cmd/hop@latest   # or: make install
hop setup              # shell integration, and which plugins to install
```

Every release also has prebuilt archives (linux, macOS and windows; amd64 and arm64) with hop, the first-party plugins in `plugins/` and a checksum file. With those you need no Go for hop itself: `hop plugin install ./plugins/hop-kube` installs a plugin from the program. Installing a plugin by name (`hop plugin install kube`) builds it from source and needs Go.

`hop setup` adds a marked block to `~/.bashrc`, `~/.zshrc` or your PowerShell profile that defines a `hop` function (it is what lets hop change your current shell) and tab completion of the words that still narrow the result. Then it asks about each first-party plugin (`kube`, `ssh`, `docker`): install the ones that are missing, update the ones that are installed. `--plugins kube,ssh` installs without asking and `--no-plugins` skips the step. It is idempotent; `hop setup --dry-run` shows the block and `hop setup --uninstall` removes it. By hand:

```sh
eval "$(hop init bash)"                           # ~/.bashrc; zsh: hop init zsh, after compinit
hop init pwsh | Out-String | Invoke-Expression    # PowerShell profile
```

## Configure

```sh
hop config init          # example config for the installed plugins (--empty for a blank one)
hop config edit
hop config check         # validate and count the targets
hop import kube          # propose targets for your kubeconfig contexts
hop import ssh           # ... or for the hosts and tunnels in ~/.ssh/config
hop doctor               # find mistakes
```

Config lives in `~/.config/hop/config.yaml` (`hop config path`), plus any `conf.d/*.yaml` next to it. `HOP_CONFIG_DIR`, `HOP_STATE_DIR` and `HOP_PLUGIN_DIR` override the directories.

Besides `aliases`, `envs` and `safety`, every top-level key is a plugin. A plugin section has `defaults` (merged into every target) and `targets`:

```yaml
aliases:                      # canonical word -> things you may type instead
  example-api: [api]
  live: [l, prod]

safety:
  danger:                     # tag selectors; default is env: live|prod|production
    - env: live
  confirm: true

kube:
  targets:
    # a matrix expands to every combination, minus `exclude`
    - name: "{site}-{app}-{env}"
      context: "{site}-{app}-{env}"
      matrix:
        site: [east, west]
        app: [example-api, example-web]
        env: [dev, test, live]
      exclude:
        - site: west
          env: test

ssh:
  defaults:
    user: alice
    jump: jumphost.example.com
  targets:
    # `items` lists hosts: {item} is the host, {n} its number (1, 2, ...)
    - name: "example-redis-dev-{n}"
      host: "{item}"
      role: redis
      env: dev
      items:
        - cabernet1.example.com
        - sauvignon2.example.com

    # items under a name are a group: the name is {group}, numbering restarts
    - name: "example-db-{group}-{n}"
      host: "{item}"
      role: database
      env: "{group}"
      items:
        test:
          - tdb1.example.com
        live:
          - db1.example.com
          - db2.example.com

    # a port forward that stays open until you stop it
    - name: example-db-live-tunnel
      host: jumphost.example.com
      jump: none
      tunnel: true
      forwards:
        - 127.0.0.1:15432:db.example.com:5432
      env: live
      words: [tunnel]
```

On a target:

- `name`, `words`, `danger`, `matrix`, `rows`, `items` and `exclude` belong to hop. `name` defaults to the plugin's name field (the ssh `host`, the kube `context`).
- The plugin's own **fields** (`hop plugin info <name>` lists them) configure it: `host`, `jump`, `context`, ...
- **Every other key is a tag** (`env`, `app`, `role`, ...): searchable, used by `safety` selectors, shown in lists. A key that is neither a field nor a plain value is an error, so typos in nested settings do not go unnoticed.
- One entry becomes several targets: `matrix` (every combination of lists), `rows` (a list of mappings, for values that do not follow a pattern) and `items` (a list of plain values, or a mapping of group names to lists). `items` gives `{item}` and its number `{n}`, and for a mapping the group name as `{group}`. They multiply with each other and `exclude` removes combinations.
- Variables become tags, except `item`, `group` and those starting with `_`, which are only for templating. Templates use `{var}` or `${var}`; quote values that start with `{`.
- A target is searchable by its name, plugin, tags, `words` and the plugin's search fields (the ssh host, ...); compound values also match by their parts (`cabernet1` matches `cabernet` and `1`). Matching is exact, then prefix (2+ letters), then substring (3+ letters); words in the target's name count slightly more than words in its tags; a single letter only matches exactly or via an alias.

## Plugins

`exec` and `url` are built in; `kube`, `ssh` and `docker` are first-party plugins that live in this repository and are installed with `hop setup` or `hop plugin install`:

| Plugin | What it does | Actions |
| --- | --- | --- |
| `kube` | select a kubectl context in this shell | `use` (default), `kubectl` (run kubectl against it without switching) |
| `ssh` | ssh session, port forward or tunnel; hop builds the arguments, so jump hosts, keys and options come from the config | `connect` (default), `run` (remote command after `--`), `copy` (scp after `--`), `tunnel` (ad hoc forward after `--`) |
| `docker` | shell in a container, or follow its logs | `exec` (default), `logs` |
| `exec` (built in) | run any local command | `run` |
| `url` (built in) | open a web page | `open` |

**ssh tunnels.** A target with `tunnel: true` only forwards ports (`-N`) and stays open until you press Ctrl-C. Forwards are plain lists: `forwards` (local, `-L`), `remote_forwards` (`-R`) and `dynamic_forwards` (SOCKS, `-D`), each as `[bind:]port:host:port` (a space instead of the colon, as in ssh config, works too). hop adds `ExitOnForwardFailure=yes` whenever there are forwards and `ServerAliveInterval=30` for tunnels, unless you set them under `options`. `hop import ssh` reads `LocalForward`, `RemoteForward`, `DynamicForward`, `SessionType none` and the usual keep-alive options from your ssh config, so existing tunnel hosts become tunnel targets.

**scp.** `hop <words> -a copy -- src dst` runs scp with the same jump host, identity file and port as a `connect`; a path starting with `:` gets the host (and user, if set) spliced in front, so `hop api live -a copy -- mc :/usr/local/bin/mc` reads the same both directions (`hop api live -a copy -- :/etc/hosts .` copies back).

A one-off forward doesn't need any of that written down: `hop <words> -a tunnel -- 5432` behaves like `tunnel: true` with `forwards: [5432:localhost:5432]` for just this run, a bare port being shorthand for "this port on localhost at both ends" (the usual case: reach a service that's only bound to the remote machine's own loopback). Give a full `[bind:]port:host:port` instead for anything else, and any `forwards`/`remote_forwards`/`dynamic_forwards` already on the target stay in effect alongside it.

```sh
hop plugin list                  # built-in and installed plugins
hop plugin available             # first-party plugins you can install, and which are installed already
hop plugin info ssh              # fields, actions, commands, import arguments
hop plugin install kube ssh      # first-party plugins from github.com/UnfamousThomas/hop/plugins/hop-<name>
hop plugin install github.com/someone/hop-foo@v1.2.0   # any Go package named hop-<name> (needs Go)
hop plugin install ./hop-foo     # a directory (built with go build) or a program
hop plugin remove docker
hop plugin new mytool            # a working Go skeleton in ./hop-mytool
```

An installed plugin gets its own section in the config (`docker:`, `kube:`, ...) and shows up in the picker, in `hop list`, in `hop doctor` and in tab completion like any built-in. Plugins can offer:

- **a target type**: their own fields and actions (`hop <words> -a <action> [-- args]`);
- **import** (`hop import <plugin> [--arg name=value]`): discover targets, previewed before anything is written to `conf.d/<plugin>-import.yaml`;
- **doctor checks** (`hop doctor`);
- **commands** (`hop <command>` or `hop plugin run <plugin> <command>`);
- a **detail** text shown next to the name, search fields, and a **colour** for the type column of the picker.

### Writing a plugin

A plugin is a program named `hop-<name>`. hop starts it once per request, writes JSON to stdin and reads JSON from stdout (`hop-foo info`, `plan`, `validate`, `import`, `check`, `command`), so it can be written in any language. In Go, the `hopplugin` package does the protocol:

```go
package main

import (
	"context"

	"github.com/UnfamousThomas/hop/hopplugin"
)

type plug struct{}

func (plug) Info() hopplugin.Info {
	return hopplugin.Info{
		Name:        "hello",
		Description: "Say something.",
		Color:       "#ff8800",
		Fields:      []hopplugin.Field{{Name: "message", Required: true}},
		NameField:   "message",
		Actions:     []hopplugin.ActionInfo{{Name: "say", Default: true}},
	}
}

func (plug) Validate(context.Context, hopplugin.ValidateRequest) (hopplugin.ValidateResponse, error) {
	return hopplugin.ValidateResponse{}, nil
}

func (plug) Plan(_ context.Context, req hopplugin.PlanRequest) (hopplugin.Plan, error) {
	msg := hopplugin.Fields(req.Target.Fields).String("message")
	return hopplugin.Plan{Kind: hopplugin.KindExec, Argv: []string{"echo", msg}}, nil
}

func main() { hopplugin.Serve(plug{}) }
```

A plugin only **describes** what to do (`Plan`): run a command (`exec`), change environment variables of your shell (`env`), or open a URL (`open`). hop does the rest: it matches words, decides what is dangerous, asks for confirmation, records history and renders the shell changes. The `plugins/` directory has complete examples: `hop-docker` is the smallest and also shows a command, import and doctor checks; `hop-ssh` adds richer config and import; `hop-kube` returns an environment plan. `hop plugin new <name>` creates a skeleton.

#### Protocol

One process per request; a failing request exits non-zero and explains itself on stderr. The JSON types are the structs of the `hopplugin` package.

| Call | Request on stdin | Response on stdout |
| --- | --- | --- |
| `hop-foo info` | none | `Info`: name, fields (and which are required), `name_field`, `color` (ANSI 0-255 or `#rrggbb`, for the picker), `detail` template, `search_fields`, `env` it wants, actions, commands, `import` and `check` support, `protocol: 1` |
| `hop-foo validate` | `{targets: [...]}` | `{errors: [{target, message}]}` |
| `hop-foo plan` | `{target, action, args, danger, shell, state_dir, env}` | `Plan`: `kind` (`exec`, `env` or `open`), `argv`/`env`/`dir`, `set_env`/`unset_env`, `url`, `files`, `summary` |
| `hop-foo import` | `{args, existing, envs, aliases, env}` | `{targets: [config entries], notes}` |
| `hop-foo check` | `{targets, envs, danger_env, aliases, env}` | `{findings: [{level, subject, message}]}` |
| `hop-foo command <name> [args]` | the terminal is attached | none |

hop caches the answer of `info` next to the binary until the binary changes.

### What plugins can and cannot do

Plugins run with your privileges, so install only code you trust (`hop plugin install` says so and asks). Within that:

- hop loads external plugins only from its plugins directory (`hop plugin dir`), never from `PATH`, and a plugin cannot replace a built-in one.
- A plugin process gets a minimal environment (`PATH`, `HOME`, ...) plus the variables it declares in its `Info.Env`; nothing else of your environment is passed.
- Dangerous targets and confirmation are decided by hop's `safety` rules, not by plugins. The line printed before every action names the plugin that handled it.
- A plan is checked: files may only be written inside the plugin's own state directory, shell variables must have plain names and may not be `PATH`, `LD_PRELOAD` or hop's own `HOP_*` variables, and only `http(s)` URLs are opened.

## Commands

| Command | What it does |
| --- | --- |
| `hop [words...] [-- args]` | resolve and act (`-t PLUGIN`, `-a ACTION`, `-p` always pick, `-1` best match, `-n` dry run, `-y` skip confirmation) |
| `hop go [words...]` | same; use when a word clashes with a command name |
| `hop -` / `hop recent` | previous target / usage history |
| `hop list [words...]` | table of matches, or `--json` |
| `hop import <plugin>` | discover targets (preview, then confirm; `--arg name=value`, `--dry-run`, `--yes`) |
| `hop doctor` | validation and checks of every plugin in use |
| `hop plugin list\|available\|info\|install\|remove\|new\|run\|dir` | manage plugins |
| `hop prompt [--color]` | active target for your prompt, e.g. `PS1='$(hop prompt --color) \$ '` |
| `hop config path\|init\|edit\|check` | manage the configuration |
| `hop setup` / `hop init <shell>` | shell integration and plugin choice / print the integration script |

Exit codes: 0 ok, 1 error, 2 ambiguous without a terminal, 130 cancelled; commands run through ssh/exec keep their own.

## Development

```sh
make check      # vet, race tests, gofmt
make e2e        # builds hop and the plugins and uses them for real
make lint       # golangci-lint
make tidy       # go.mod and go.sum must be tidy
make vuln       # govulncheck
make build      # bin/hop
```

CI runs build, vet and race tests (unit, plugin and end-to-end) on Linux, macOS and Windows, a `go mod tidy` check, cross-compilation of hop and every plugin, golangci-lint and govulncheck. Dependabot keeps Go modules and the actions up to date. Pushing a `v*` tag builds the archives for linux, macOS and windows (amd64, arm64) with checksums and creates a GitHub release.

Layout: `hopplugin` (public SDK and wire protocol), `plugins/` (first-party plugins: `hop-kube`, `hop-ssh`, `hop-docker`), `e2e` (tests that run the built binary), and under `internal/`: `config` (sections, templates, starter files), `match` (words to targets), `plugin` (registry, external plugins, install), `builtin` (exec, url), `action` (checks a plan and runs it), `doctor`, `importer`, `kubecfg`, `history`, `picker` (bubbletea), `shell`, `cli` (cobra).
