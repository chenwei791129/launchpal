# 6. Install one fixed, unprivileged rotator per user

**Status:** Accepted

## Context

Checks must run independently of the GUI. Applications can move, upgrade or disappear. Neither an app-bundle path in a persistent job nor a GUI timer meets this requirement.

## Decision

Bundle a Go command alongside the app and helper in the same build, DMG and Homebrew cask. On first use, install it at ~/Library/Application Support/LaunchPal/rotation/launchpal-rotator (0700) and register com.launchpal.rotator in the current GUI domain. The LaunchAgent supplies only the fixed executable and a 3600-second interval. It does not launch a shell, accept path arguments, run at login or keep a process alive. Compare the installed executable with the bundled one by local SHA-256 on startup and sync atomically. This is change detection, **not** code authentication.

Use a directory lock shared by the CLI and GUI. Store version 1 rules and status separately (0600, synced temporary file then rename). Rules map routing names to the expected label and stdout/stderr paths. Absence means opt-out, including pre-upgrade services. Copy transfers the preference but derives fresh paths. Reconcile after successful mutations including restore, never after stop. Disarm by removing rules before removing the agent and executable. Do not roll back a saved service on setup failure.

This is a **user-only** trust boundary. Reject root execution. Require clean absolute destinations inside the user's home, excluding application state, LaunchAgents and reserved archive names. Reject symlinks at every component; pin the parent with openat, require a user-owned directory without group/world write and regular single-link user files. Only prune matching UTC names carrying the LaunchPal extended attribute. Neither marks nor local hashes defend against a malicious process running as the same user. The GUI and CLI do not manage System or Apple System rotation. Any future privileged scope needs separate protected configuration, executable, trusted disjoint destinations and authorization; it must never consume this user configuration.

## Consequences

After logout no checks run until the user logs in again. External paths and volumes without extended attributes or atomic exclusive rename may not support rotation. A service remains usable if setup fails. Settings provides sync and explicit uninstall; removing the bundle alone cannot unregister a job. See the README for cleanup.
