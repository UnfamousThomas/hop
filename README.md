# hop

Jump to the right kubectl context, ssh host or tool by describing it.

```console
$ hop nm adr live          # switch kubectl to number management on adr, live
$ hop ssh som redis dev 2  # ssh to a matching host
$ hop redis dev            # several match: a fuzzy picker opens, pre-filtered
$ hop -                    # back to the previous target
$ hop                      # open the picker
```

Words match in any order, through aliases you define. Exactly one match (or one clearly best match) runs immediately; anything else opens a picker. Dangerous targets (by default `env: live`) are shown in red and ask for confirmation first.

hop never rewrites your kubeconfig and never copies credentials. Switching a kube context is per shell: hop writes a tiny overlay file that holds only `current-context` and puts it first in `KUBECONFIG` for that terminal. kubectl, k9s, helm and friends just follow.

## Install

```sh
go install github.com/UnfamousThomas/hop/cmd/hop@latest   # or: make install
```

Add the shell integration (it is what lets `hop` change your current shell):

```sh
hop setup            # adds a marked block to ~/.bashrc, ~/.zshrc or your PowerShell profile
hop setup --dry-run  # show what it would add
hop setup --uninstall
```

`hop setup` is idempotent and detects your shell from `$SHELL` (`--shell`, `--file` override). Or do it by hand:

```sh
# ~/.bashrc or ~/.zshrc (zsh: after compinit)
eval "$(hop init bash)"      # or: eval "$(hop init zsh)"
```

```powershell
# PowerShell profile
hop init pwsh | Out-String | Invoke-Expression
```

This defines a `hop` function that wraps the binary and adds tab completion of the words that still narrow the result.

## Configure

```sh
hop config init          # example config (use --empty for a blank one)
hop config edit
hop import kube          # propose targets for your kubeconfig contexts
hop doctor               # find mistakes
```

Config lives in `~/.config/hop/config.yaml` (`hop config path`), plus any `conf.d/*.yaml` next to it. Override the directories with `HOP_CONFIG_DIR` and `HOP_STATE_DIR`.

```yaml
aliases:                       # canonical word -> things you may type instead
  numbermanagement: [nm]
  live: [l, prod]

safety:
  danger:                      # tag selectors; default is env: live|prod|production
    - env: live
  confirm: true

defaults:
  ssh: {user: alice, identity_file: ~/.ssh/id_ed25519, jump: bastion.example.com}

targets:
  # kube: a matrix expands to every combination (minus `exclude`)
  - type: kube
    name: "{site}-{app}-{env}"
    matrix: {site: [east, west], app: [billing], env: [dev, live]}
    kube: {context: "{site}-{app}-{env}"}      # namespace: optional override

  # ssh with irregular host names: list them as rows
  - type: ssh
    name: "redis-{env}-{n}"
    tags: {app: payments, role: redis}
    rows:
      - {env: dev, n: 1, _host: cabernet1.example.com}
      - {env: dev, n: 2, _host: sauvignon2.example.com}
    ssh: {host: "{_host}"}                     # jump, port, options, forwards, command, tunnel

  # a port forward, a local command, a URL
  - {type: ssh, name: db-tunnel, tags: {env: live}, words: [tunnel],
     ssh: {host: bastion.example.com, jump: none, tunnel: true, forwards: ["127.0.0.1:15432:db:5432"]}}
  - {type: exec, name: psql-live, tags: {env: live}, exec: {command: [psql, -h, 127.0.0.1, -p, "15432", app]}}
  - {type: url, name: grafana-live, tags: {env: live}, url: "https://grafana.example.com"}
```

- A target is searchable by its name, type, every tag value and `words`; compound values also match by their parts (`cabernet1` matches `cabernet` and `1`).
- Variables from `matrix`/`rows` become tags, except those starting with `_`. Templates use `{var}` or `${var}`; quote values that start with `{`.
- Matching is exact, then prefix (2+ letters), then substring (3+ letters). Words in the target's name count slightly more than words in its tags. A single letter only matches exactly or via an alias.
- Types: `kube` (switch context in this shell), `ssh` (hop builds the ssh arguments itself), `exec` (argv or `shell:`), `url` (open in the browser).

## Commands

| Command | What it does |
| --- | --- |
| `hop [words...]` | resolve and act (`-t TYPE`, `-p` always pick, `-1` best match, `-n` dry run, `-y` skip confirmation) |
| `hop go [words...]` | same; use when a word clashes with a command name |
| `hop -` / `hop recent` | previous target / usage history |
| `hop list [words...]` | table of matches, or `--json` |
| `hop import kube` | propose targets for kubeconfig contexts without one (preview, then confirm; writes `conf.d/kube-import.yaml`) |
| `hop doctor` | missing contexts, contexts whose name says dev but whose cluster is live, missing binaries |
| `hop prompt [--color]` | active target for your prompt, e.g. `PS1='$(hop prompt --color) \$ '` |
| `hop config path\|init\|edit\|check` | manage the configuration |
| `hop init <shell>` | shell integration and completion |
| `hop setup` | add the shell integration to your startup file (`--uninstall`, `-n`) |

Exit codes: 0 ok, 1 error, 2 ambiguous without a terminal, 130 cancelled; commands run through ssh/exec keep their own.

## Development

```sh
make check      # vet, race tests, gofmt
make lint       # golangci-lint
make build      # bin/hop
```

Layout: `internal/config` (schema, templates), `match` (words to targets), `action` (target to command), `kubecfg`, `doctor`, `history`, `picker` (bubbletea), `shell`, `cli` (cobra).
