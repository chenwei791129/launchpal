# LaunchPal

A modern GUI for managing macOS LaunchAgents.

## Features

- 🎯 Manage LaunchAgents with an intuitive interface
- 👁️ View user-level and system-level services
- 📊 View service status in real-time
- ▶️ Start/Stop user services with one click
- ⚡ Run Now (Kickstart) — run a User Service immediately, loading it first if needed. With Admin Mode enabled, Run Now also works for loaded System Services; use **Start** for an unloaded System Service. If the service is shown as Running, LaunchPal asks before replacing its process.
- 📋 View service logs (stdout/stderr) with ANSI color rendering (16-color SGR sequences are shown as colored text instead of raw `[31m` escape codes); services without a configured log path or a not-yet-created log file show a clear placeholder instead of a generic error
- Automatically [rotate User Service logs](#user-log-rotation) without restarting services
- 🧹 Clear stdout / stderr logs from the Logs tab (one-click in-place truncate; system daemons fall back to the privileged helper only when the file is not user-writable)
- 🔄 Auto-refresh the Logs tab (`tail -f`-style): an optional toggle reloads the current stream every 2 seconds; it turns itself off when a load has no path, is not found, or fails, and stays independent of Auto-scroll
- 📏 A persistent info row under the stdout/stderr toggle shows the resolved log path (middle-truncated, full path on hover) and the file size (`512 B` / `2.4 MB` / `1.1 GB`); it appears for user, system, and Apple system services, shows `—` when the file does not exist, and refreshes alongside the log content
- 🔎 Filter service lists by Status (Running / Loaded / Unloaded / Unknown) and Type (Socket / Scheduled / KeepAlive / RunAtLoad / None) with multi-select dropdowns; options within a dropdown combine with OR, and Status, Type and the search box combine with AND. Available on the User, System, and Apple System pages
- ➕ Create and configure new services
- ⏰ Schedule services with Calendar Interval or Fixed Interval
- Configure **Abandon Process Group** independently of scheduling to let other processes in the job's process group keep running after the job exits
- 🔌 Configure **Socket Activation** (`Sockets` + `inetdCompatibility`): launchd listens on a TCP port and starts one process per connection for programs that support inetd mode, such as `sshd -i`. Socket settings the form cannot represent (Unix sockets, multiple listeners, Bonjour, …) are shown as read-only and kept unchanged
- 📅 Cron-style range (`9-17`) and enumeration (`1,3,5`) syntax, with automatic expansion up to 50 calendar entries and a preview of upcoming calendar runs
- 🌐 Configure environment variables for services
- ✏️ Edit existing service configurations or clone a User Service under a new label
- 🧬 Preserve advanced launchd keys on edit — keys LaunchPal has no UI for (e.g. `ProcessType`, `Nice`, `MachServices`, resource limits) are kept verbatim when you update a service, instead of being dropped
- 🔍 Browse system services (read-only) with heuristic status detection (no elevation required); ambiguous matches are flagged with an info icon
- 🔐 **Admin Mode** — manage `/Library/LaunchDaemons` system services with a single authorization per session (no persistent root process; helper exits when LaunchPal does)
- 📄 Inspect plist files with syntax highlighting
- 📂 Reveal plist files in Finder with one click
- 💾 Automatic backup before modifications
- 🔍 Side-by-side diff preview before restoring a backup (binary plists are auto-converted to XML)

## Screenshots

### Main Interface
<p align="center">
  <img src="docs/screenshots/main.png" alt="LaunchPal Main Interface" width="800">
</p>

### System Services
<p align="center">
  <img src="docs/screenshots/system_service.png" alt="System Services View" width="800">
</p>

### Service Logs
<p align="center">
  <img src="docs/screenshots/logs.png" alt="Service Logs" width="800">
</p>

### Plist Inspector
<p align="center">
  <img src="docs/screenshots/inspect.png" alt="Plist Inspector" width="800">
</p>

## System Requirements

- **macOS 13 Ventura or later.**

This is a hard requirement, not a recommendation. LaunchPal is built with a Go toolchain that marks its binaries as requiring macOS 13, and dyld refuses to load them on anything older — there is no flag or workaround that makes the app run on macOS 12 Monterey or earlier.

## Installation

### Homebrew (Recommended)

```bash
brew install --cask chenwei791129/apps/launchpal
```

Or add the tap first:

```bash
brew tap chenwei791129/apps
brew install --cask launchpal
```

> **Note:** LaunchPal is not code-signed. The quarantine attribute is automatically removed during Homebrew installation so macOS Gatekeeper will not block the app.

### Download

Download the latest release from the [Releases](https://github.com/chenwei791129/launchpal/releases) page.

### IMPORTANT: Unsigned Application

LaunchPal is currently **not signed with an Apple Developer certificate**. macOS will block unsigned applications from running by default.

After downloading the `.dmg` file, open it and drag **LaunchPal.app** to the **Applications** folder. Then remove the quarantine attribute before running it:

```bash
xattr -dr com.apple.quarantine /Applications/launchpal.app
```

Alternatively, you can try right-clicking the app and selecting "Open" from the context menu, which may prompt you to allow the unsigned app to run.

### Building from Source

If you prefer to build from source:

```bash
# Clone the repository
git clone https://github.com/chenwei791129/launchpal.git
cd launchpal

# Install dependencies
make setup

# Build the application
make build

# The app will be in build/bin/launchpal.app
```

When testing frontend build configuration, regenerate the embedded assets with `pnpm --dir frontend run generate` before running `make test`. The tests use the existing `frontend/.output/public` and do not regenerate it.

## User log rotation

**Automatically rotate log files** defaults on for new User Services with a log path. Existing services stay opted out until enabled in Edit. Copies inherit the preference, not the paths. Stopping or unloading a service keeps its rules. Deleting it or turning rotation off preserves logs and archives. Paths shared by stdout, stderr or multiple jobs rotate once: **every writer is affected, even a service that opted out**. The last opt-in going away removes the job, binary and rules.

One LaunchAgent checks hourly while you are logged in, even with LaunchPal closed. Files at least 10 MB (10 × 1024² bytes) are compressed beside the original; the newest five LaunchPal archives are kept per file, e.g. `app.log.launchpal-20270101T010000Z.gz` (UTC). This is **not a hard size limit**. Copytruncate preserves open descriptors, but **concurrent writes can still be lost**. Busy writers may postpone rotation. Allow enough disk space for both files. A failed truncate may leave duplicate data.

Use absolute paths inside your home folder, with a user-owned parent that is not group/world writable. Use regular, single-link, readable and writable files; symlinks, LaunchAgents, LaunchPal state and reserved archive names are excluded. Archive storage needs extended attributes. System and Apple System rotation are not available.

Logs shows the last check, last rotation and state: **Pending** before a recent check, **Healthy** after a successful check, **Failed** on an error, **Disabled** without a rule. If setup fails the service change still stands; fix the path or permissions and enable rotation again. Open **Settings → User Log Rotation** to sync the bundled executable or uninstall for all User Services. No administrator authorization is needed.

### Removing the app

Uninstall rotation in Settings first. If the app is already gone, reinstall it to use Settings or, as the affected user, verify the following paths belong to LaunchPal, then remove only its job and state. A job that is already unloaded does not need bootout.

```sh
launchctl bootout "gui/$(id -u)/com.launchpal.rotator"
rm -f "$HOME/Library/LaunchAgents/com.launchpal.rotator.plist"
rm -f "$HOME/Library/Application Support/LaunchPal/rotation/"{launchpal-rotator,rules.json,status.json}
rmdir "$HOME/Library/Application Support/LaunchPal/rotation"
```

Logs and archives remain in their original folders. See [copytruncate](docs/adr/0005-copytruncate-user-service-logs.md) and [installation](docs/adr/0006-install-the-user-log-rotator.md) for recovery and security limits.

## Admin Mode

LaunchPal can manage system services under `/Library/LaunchDaemons` via an optional **Admin Mode**:

1. Open **Settings** → **Admin Mode** → **Enable Admin Mode**.
2. macOS prompts once for your password (or Touch ID) and launches a root-privileged helper process.
3. While Admin Mode is enabled, the **System Services** page lets you Start / Stop / Restart / Edit / Delete / Create daemons.
4. Click **Disable Admin Mode** (or quit LaunchPal) to stop the helper process. The protected executable can remain on disk, but no privileged process stays running.

**Why session-scoped?** LaunchPal is unsigned and cannot register a persistent privileged helper. Authorize once per Admin Mode session rather than for each operation, without keeping a root daemon running. The helper also exits if LaunchPal crashes or after five minutes without RPC activity. If the session ends while LaunchPal is open, re-enable Admin Mode in Settings to continue.

**Scope of Admin Mode writes**: daemon plist writes are limited to `/Library/LaunchDaemons/`. Apple System Services remain read-only. Log operations routed through the privileged helper have their own allowed directories. When deleting a System Service, its log files are kept unless you select **Also delete log files**. A log cleanup failure is reported separately and does not undo the service deletion.

**Helper launch integrity**: because LaunchPal is unsigned, it protects the root-privileged helper against tampering with a root-owned trust anchor. The first time you enable Admin Mode, the helper installs a copy of itself at `/Library/Application Support/LaunchPal/launchpal-privhelper`, owned `root:wheel` with mode `0755` — a location no non-root process can write. Every subsequent enable launches that protected copy directly, so a helper planted in the (user-writable) app bundle can never be run as root once the protected copy exists. As defense-in-depth, the SHA-256 of the packaged helper is pinned into the app binary at build time and checked before a bundle copy is ever launched (first install or a legitimate app update); the pin only gates the bundle copy and is never required to launch the protected copy. This requires no extra prompts — provisioning happens inside the same one-per-session authorization, and `brew install` never asks for `sudo`. Residual risk: the very first enable (and the first enable after each app update) still runs the bundle copy once — this bootstrap window cannot be fully closed without a paid Apple Developer signing identity.

## Known Limitations

- User services (`~/Library/LaunchAgents`) can be managed without authorization.
- Modifying System Services requires an active Admin Mode session.
- If a calendar expression is invalid or exceeds the expansion limit, it does not replace the last valid schedule. The error does not block saving the form, so correct the expression before saving.
- Apple system services (`/System/Library/LaunchDaemons`) are always read-only.
- Some system services may require Full Disk Access permission to view.
- Editing a system daemon requires LaunchPal to read its existing plist to preserve advanced (unmodeled) keys; without Full Disk Access that read fails and the edit falls back to writing only the keys shown in the form.
- A `Disabled` key in a service plist is preserved on edit (LaunchPal does not model it), so editing a disabled service keeps it disabled. There is no in-app control to clear `Disabled`; use `launchctl enable` to re-enable such a service.

## License

MIT License - see [LICENSE](LICENSE) file for details.

## Star History

<a href="https://www.star-history.com/?repos=chenwei791129%2Flaunchpal&type=date&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=chenwei791129/launchpal&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=chenwei791129/launchpal&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=chenwei791129/launchpal&type=date&legend=top-left" />
 </picture>
</a>
