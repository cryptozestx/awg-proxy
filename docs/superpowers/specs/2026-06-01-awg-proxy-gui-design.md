# AWG Proxy GUI Design (macOS)

## Goal

Add a `gui` subcommand to the existing `awg-proxy` binary that opens a native macOS window for managing AmneziaWG tunnels built on top of the existing `tunnel` mode. The GUI must let a non-technical user:

1. Toggle the proxy on and off with a single button.
2. See whether the proxy is currently enabled via a color indicator.
3. Maintain a list of bypass rules (`exclude_ip`, `exclude_cidr`, `exclude_domain`) — add them manually or import them from a `.rules` file.
4. Import an AmneziaWG `.conf` file as the active configuration.

The deliverable is a single `awg-proxy-gui.app` bundle whose only executable is the existing `awg-proxy` binary with one extra subcommand. No new top-level binaries, no separate helper processes.

## Non-Goals For This Version

- Multiple simultaneous tunnels.
- Modes other than `tunnel` (no `server`, `shell`, `run`, `app` in the GUI).
- Tray icon or menubar widget.
- Auto-start on login (LaunchAgent) — separate task.
- Built-in `.conf` editor (import only).
- Code signing and notarization — distribution story, not a build dependency.
- Windows or Linux GUI targets.

## Architecture (one binary, two runtime processes)

A new subcommand `gui` is added to the existing CLI in `cmd/awg-proxy/main.go`. The same `awg-proxy` binary is shipped inside a Wails-generated `.app` bundle. **It is the only executable in the bundle.**

At runtime there are two distinct processes, both launched from the same on-disk binary:

```
user double-clicks awg-proxy-gui.app
└─ Contents/MacOS/awg-proxy gui           (process A: user, Wails event loop)
                                            │ spawns on "Enable"
                                            ▼
                              Contents/MacOS/awg-proxy tunnel -c ... --rules ...
                                          (process B: root, via osascript elevation;
                                           runs the existing tunnel mode end-to-end)
```

- **Process A (the GUI)** runs as the logged-in user. It owns the Wails event loop, reads/writes files in `~/Library/Application Support/awg-proxy/`, and shows the window. It does not need, and does not have, root.
- **Process B (the worker)** is a transient root process. It is created by `osascript -e 'do shell script "..." with administrator privileges'`, which Apple Events-elevates the embedded shell command. The shell command re-execs the same `awg-proxy` binary with the `tunnel` subcommand. Process B owns the TUN device, routes, and DNS changes.
- The GUI tracks Process B by PID (read from a marker file the elevated shell writes before it returns control). Stopping the tunnel is `kill -INT <pid>` from the GUI process.

This satisfies the "one binary" requirement: the bundle ships a single Mach-O executable. The two-process split is the only viable way to do privileged networking on macOS without giving the GUI itself root (which breaks Keychain, accessibility, and other user-context features).

When invoked from a terminal as `awg-proxy shell|run|app|server|tunnel`, behavior is byte-for-byte identical to the current implementation.

## File Layout

```
cmd/awg-proxy/
├── main.go                          (modified: branch on opts.Command == "gui")
└── (no new files)

internal/
├── app/
│   ├── app.go                       (modified: route to runGUIMode)
│   ├── cli.go                       (modified: accept "gui" command, no required flags)
│   └── gui_mode.go                  (new: Wails app setup, bindings)
└── guictl/                          (new, fully unit-tested)
    ├── doc.go
    ├── state.go                     StateStore: ~/Library/Application Support/awg-proxy/state.json
    ├── rules.go                     RulesStore: rules.conf read/write/validate/deduplicate
    ├── worker.go                    WorkerManager: start/stop the elevated tunnel subprocess, PID tracking
    ├── elevate.go                   Elevation: osascript-AppleEvents wrapper
    └── *_test.go

gui/                                  (new Wails project root, sibling of cmd/)
├── wails.json
├── main.go                          Wails App struct with bound methods
├── app.go                           bindings (GetState, ImportConfig, GetRules, AddRule, ...)
├── build/
│   ├── Info.plist
│   └── appicon.png
└── frontend/
    ├── index.html
    ├── package.json
    └── src/                         (Svelte components: StatusIndicator, PowerButton, ...)
```

Wails build command produces `gui/build/bin/awg-proxy-gui.app/Contents/MacOS/awg-proxy` (the only binary in the bundle) and embedded frontend resources.

## Frontend ↔ Backend Contract

The Wails `App` struct in `gui/main.go` exposes the following methods. They are called from the frontend via the auto-generated `wailsjs/go/main/App` bindings.

```go
type State struct {
    ConfigPath   string     `json:"configPath"`
    ConfigName   string     `json:"configName"`
    RulesCount   int        `json:"rulesCount"`
    Running      bool       `json:"running"`
    RunningSince *time.Time `json:"runningSince,omitempty"`
}

type Rule struct {
    ID    string `json:"id"`    // stable: "domain:*.example.*", "ip:1.2.3.4", "cidr:10.0.0.0/8"
    Type  string `json:"type"`  // "domain" | "ip" | "cidr"
    Value string `json:"value"`
}

type ImportResult struct {
    Added   int      `json:"added"`
    Skipped int      `json:"skipped"`
    Errors  []string `json:"errors,omitempty"`
}

func (a *App) GetState() (State, error)
func (a *App) PickConfigFile() (string, error)                 // Wails native file dialog
func (a *App) ImportConfig(src string) error                   // copy + parse + persist
func (a *App) GetRules() ([]Rule, error)
func (a *App) AddRule(r Rule) error                            // validate + append
func (a *App) RemoveRule(id string) error
func (a *App) PickRulesFile() (string, error)
func (a *App) ImportRules(src string) (ImportResult, error)    // parse + merge + dedup
func (a *App) StartProxy() error                               // osascript + tunnel.Run goroutine
func (a *App) StopProxy() error                                // cancel ctx
func (a *App) GetLogs() (string, error)                        // last N lines
```

Wails events emitted to the frontend:
- `proxyStateChanged` — payload `{ running: bool, since?: string }`
- `logAppended` — payload `{ line: string }`

## Storage

Base directory: `~/Library/Application Support/awg-proxy/`

| File            | Format                                                  | Purpose                                  |
| --------------- | ------------------------------------------------------- | ---------------------------------------- |
| `state.json`    | JSON: `{ "configPath": "...", "configImportedAt": "..." }` | Which config is active                  |
| `current.conf`  | Same format as input `.conf`                            | Imported config (original can be moved)  |
| `rules.conf`    | Same format as `tunnel.rules` (existing parser reads it)| Exclude rules in `key = value` syntax    |

`rules.conf` is byte-compatible with the CLI's `--rules` flag. Reusing the existing `tunnel.LoadRules` parser means we do not maintain a parallel format.

Rules are global, not per-config. The user explicitly chose this in brainstorming.

## Lifecycle: Power On / Power Off

Process A (GUI, as user) drives everything. Process B (worker, as root) is a short-lived child.

```
StartProxy (Process A):
  1. If State.ConfigPath is empty → return error "Import a configuration first"
  2. If already running → return error "Already running"
  3. Validate rules.conf by calling tunnel.LoadRules(rulesPath) → if error, return to UI
  4. Resolve absolute path of the awg-proxy binary:
       self, _ := os.Executable()
     (This is the .app/Contents/MacOS/awg-proxy we are running from.)
  5. Compose the elevated shell command:
       cmd = fmt.Sprintf(
         `nohup %q tunnel -c %q --rules %q </dev/null >%q 2>&1 & echo $! > %q; wait $!`,
         self, currentConf, rulesConf, workerLog, workerPidFile,
       )
     where workerLog and workerPidFile are inside
     ~/Library/Application Support/awg-proxy/.
  6. Run osascript:
       osascript -e 'do shell script "<cmd>" with administrator privileges
                    with prompt "awg-proxy wants to configure the VPN tunnel."'
  7. After osascript returns, read workerPidFile → got the worker's PID.
     If file is missing or empty → elevation was cancelled or shell errored,
     return error to UI.
  8. emit event proxyStateChanged{running:true, since: now}
  9. Start a poller goroutine: every 2s, check that PID is still alive
     (syscall.Kill(pid, 0)). If dead → mark stopped, emit event.
  10. Tail workerLog into a ring buffer (read at most every 1s, last 500 lines)
      and emit logAppended events.
  11. return nil to UI immediately (StartProxy is non-blocking from the UI's POV)

StopProxy (Process A):
  1. If not running → return error "Not running"
  2. syscall.Kill(workerPID, SIGINT)   // tunnel.Run handles SIGINT and rolls back
  3. wait up to 5s for the PID to exit (poller detects this for free)
  4. if still alive after 5s → syscall.Kill(workerPID, SIGKILL) as last resort
  5. emit event proxyStateChanged{running:false}
  6. delete workerPidFile
  7. return nil

Window close / Cmd+Q:
  - Wails OnShutdown hook → if running, StopProxy() (synchronous, 5s timeout)
    → return nil → Wails exits the event loop → process A exits
```

The `nohup ... & echo $! > pid; wait $!` pattern is required because osascript's `do shell script` blocks until the embedded shell exits. The trailing `wait` keeps the shell (and therefore osascript) alive until the worker exits, which is when we want process B's lifetime to be observable. `nohup` and the explicit stdin/stdout/stderr redirections ensure process B survives the elevated shell's parentage and does not block on a tty.

## Elevation: `osascript` with `with administrator privileges`

Privileged work happens in Process B. The GUI process (Process A) never holds root.

```go
// in internal/guictl/elevate.go
type Elevation struct {
    osascript string  // path; default "osascript"
}

func NewElevation() *Elevation { return &Elevation{osascript: "osascript"} }

// RunElevated executes `shellCmd` in a root-elevated Apple Events shell.
// Returns when the embedded shell exits. If the user cancels the password
// prompt, returns an error wrapping osascript's exit code (typically 1).
func (e *Elevation) RunElevated(ctx context.Context, shellCmd, prompt string) error {
    script := fmt.Sprintf(
        `do shell script %q with administrator privileges with prompt %q`,
        shellCmd, prompt,
    )
    cmd := exec.CommandContext(ctx, e.osascript, "-e", script)
    return cmd.Run()
}
```

The password is not captured or stored. macOS keeps the authorization in a per-session cache keyed by the requesting app; subsequent `do shell script` calls in the same GUI process do not re-prompt until the auth token expires (default ~5 minutes of inactivity).

`Info.plist` must include:
- `NSAppleEventsUsageDescription` = "Required to configure the VPN tunnel (network routes, DNS)."

`Process B`'s command line is the standard CLI invocation, so it benefits from every existing tunnel feature (verbose flag, signal handling, etc.) without any code change.

## Rules Management

| UI action        | Behavior                                                                                                                              |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Add manually     | Form: type dropdown {Domain, IP, CIDR} + value text field. On submit: validate (reuse `netip.ParseAddr`, `netip.ParsePrefix`, `dnsruntime.ValidateDomainPattern`), append line to `rules.conf`, refresh list. |
| Remove           | Identify line by `type+value` (stable ID), delete the corresponding line.                                                             |
| Import from file | File picker (.rules, .conf, any text) → call `tunnel.LoadRules(path)` for parsing → merge into existing rules with set-based dedup → rewrite `rules.conf`. Report counts `{added, skipped, errors}`. |
| Export (optional v2) | Save As… → copy `rules.conf` to chosen path.                                                                                     |

Validation errors for individual rules (e.g., bad CIDR) are returned per-rule to the UI. Successful rules in a bulk import are still applied; only the bad ones are reported.

## Configuration Import

```
ImportConfig(src):
  1. Open src, run config.Parse() → if error, return wrapped error to UI
  2. If state.json already has a configPath → confirm overwrite in UI (handled by frontend)
  3. Copy src → ~/Library/Application Support/awg-proxy/current.conf (mode 0600)
  4. state.json: { configPath: <abs path of current.conf>, configImportedAt: now }
  5. Return nil
```

The copy step means the user's original file is not locked. They can chmod it or move it freely after import. The file mode `0600` matches the CLI's expectation that `.conf` files contain private keys.

## UI Layout

Single window, no tabs, fixed minimum size 560×640.

```
┌─────────────────────────────────────────────────────────────┐
│  ● AWG Proxy                          [Импорт .conf]    ⚙  │
├─────────────────────────────────────────────────────────────┤
│                                                              │
│  Статус: ● Включён · с 14:32 · current.conf                  │
│                                                              │
│  ┌──────────────┐                                            │
│  │   ⏻  ВЫКЛ    │   Туннель маршрутизирует IPv4-трафик      │
│  └──────────────┘                                            │
│                                                              │
├─────────────────────────────────────────────────────────────┤
│  Правила исключения              [+ Добавить] [Импорт…]      │
│  ┌──────────────┬────────────────────────────┬────────────┐  │
│  │ Тип          │ Значение                   │            │  │
│  ├──────────────┼────────────────────────────┼────────────┤  │
│  │ domain       │ *.delimobil.*              │ Удалить    │  │
│  │ ip           │ 203.0.113.10               │ Удалить    │  │
│  │ cidr         │ 198.51.100.0/24            │ Удалить    │  │
│  └──────────────┴────────────────────────────┴────────────┘  │
│                                                              │
├─────────────────────────────────────────────────────────────┤
│  Лог (последние 100 строк):                  [Очистить]      │
│  [14:32:01] [awg-proxy] Configuration parsed successfully.   │
│  ...                                                         │
└─────────────────────────────────────────────────────────────┘
```

Status dot colors:
- Green `#22c55e` — running
- Red `#ef4444` — stopped, or error
- Gray `#9ca3af` — transitioning (start in progress)

Font: system-ui (SF Pro on macOS). Layout via CSS flex; no external UI framework needed (Tailwind optional).

## Error Handling Matrix

| Scenario                                   | UI behavior                                                                       |
| ------------------------------------------ | --------------------------------------------------------------------------------- |
| Config not imported, user clicks "Enable"  | Toast: "Import a configuration first", button disabled when no config            |
| Invalid `.conf` during import              | Modal with the parser's error message                                            |
| Invalid rule on add                        | Inline error under the input field                                                |
| Invalid rules in imported file             | Result panel: "Added N, skipped M, errors: [list]"                                |
| Elevation cancelled by user                | Toast: "Administrator password required", state stays stopped                     |
| Tunnel process exits unexpectedly          | `proxyStateChanged{running:false}` + log shows stderr                             |
| `rules.conf` is corrupted                  | `StartProxy` returns parse error before any system changes are made               |
| Window closed while running                | OnShutdown hook sends SIGINT to Process B, waits up to 5s for it to exit, then GUI exits |

## Why `tunnel.Run` Does Not Need Any Refactor

Because Process B is just the existing `awg-proxy tunnel` CLI invocation, the GUI reuses the entire tunnel-mode code path with zero changes. The existing `signal.Notify(SIGINT, SIGTERM)` inside `tunnel.Run` still works: when the GUI sends `SIGINT` to Process B's PID, Process B's signal handler fires and `tunnel.Run` does its normal cleanup (rollback routes, restore DNS, close TUN, exit).

The only CLI-level change is at the dispatcher: `awg-proxy gui` is added as a new top-level subcommand. The existing tunnel-mode code is untouched.

## Testing Strategy

Unit tests (most do not require macOS):

- `internal/guictl/state_test.go` — `StateStore` round-trips, missing dir creation, atomic writes.
- `internal/guictl/rules_test.go` — `RulesStore` add/remove/dedup/import with real `tunnel.LoadRules` for parsing; corrupt-file handling.
- `internal/guictl/elevate_test.go` — `Elevation.RunElevated` with a fake `osascript` binary on PATH (table-driven: success, user-cancel, osascript-missing).
- `internal/guictl/worker_test.go` — `WorkerManager` with a fake `osascript` whose embedded shell command echoes a known PID; verifies PID file read, SIGINT path, PID-alive polling.
- `internal/app/cli_test.go` — extend to assert `gui` is accepted and does not require a config path.
- `internal/app/gui_mode_test.go` — verifies that `Runtime.Run` with `Command == "gui"` returns a specific sentinel (so the Wails main can be tested without launching a window).

E2E manual checklist in `CONTRIBUTING.md` (or a new `docs/manual-tests.md`):

1. Launch app, no config — button disabled.
2. Import `my_vpn.conf` — name appears, button enabled.
3. Add three rules (domain, ip, cidr) — they appear in the table and `rules.conf` is updated.
4. Click "Enable" — macOS prompts for password, indicator turns green within 10s.
5. `curl https://ipinfo.io/json` from terminal — exit IP matches VPN server.
6. Click "Disable" — indicator turns red within 5s; DNS restored; original system routes verified.
7. Quit app while running — tunnel is cleanly torn down; no leaked routes.
8. Import a `.rules` file with one duplicate and one malformed line — added=N−1, skipped=1, errors=[…].

## Build and Distribution

```bash
# install Wails CLI (one-time)
go install github.com/wailsapp/wails/v2/cmd/wails@latest

# build the .app
wails build -platform darwin/universal -clean -project gui
# → gui/build/bin/awg-proxy-gui.app
```

`gui/wails.json` (key fields):

```json
{
  "name": "awg-proxy-gui",
  "outputfilename": "awg-proxy",
  "frontend:install": "npm install",
  "frontend:build": "npm run build",
  "info": {
    "companyName": "Amnezia",
    "productName": "AWG Proxy",
    "productVersion": "1.0.0"
  }
}
```

`gui/build/Info.plist` (key fields):

```xml
<key>CFBundleExecutable</key><string>awg-proxy</string>
<key>CFBundleIdentifier</key><string>ai.amnezia.awgproxy</string>
<key>CFBundleName</key><string>AWG Proxy</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSAppleEventsUsageDescription</key>
<string>Required to request administrator privileges for VPN tunnel setup.</string>
```

Code signing is not in scope for v1. A "Distribution" section in the README will document the manual `codesign --deep --sign "Developer ID" ...` and `notarytool` steps.

## Open Questions Deferred

- Should the GUI auto-start at login? (No, v1.)
- Should there be a "Reconnect" button if the tunnel dies? (No for v1, since the use case is "I clicked Disable, click Enable again".)
- Should the rules table support inline editing of values? (No for v1, remove + add.)
