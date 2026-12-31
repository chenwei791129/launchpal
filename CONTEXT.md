# LaunchPal

LaunchPal is a macOS app for inspecting and managing services registered with launchd.

## Language

### Service categories

**User Service**:
A LaunchAgent that belongs to a single macOS user.

**System Service**:
A system-wide LaunchDaemon that is not part of macOS itself. This category excludes Apple System Services.

**Apple System Service**:
A LaunchDaemon supplied by macOS. It is always read-only in LaunchPal.

### Authorization

**Admin Mode**:
LaunchPal's session-scoped authorization to manage System Services. It does not extend to Apple System Services.

### Launch behavior

**Socket Activation**:
launchd listens on a socket on the job's behalf and starts the program when a connection arrives. LaunchPal can edit the form with one TCP listener and one process per connection.

### Service status

For System Services and Apple System Services, these statuses are estimates rather than direct confirmation from launchd, except when launchd confirms that a job with sockets but no process is Loaded.

**Loaded**:
For a User Service, the job is registered with launchd but has no active process.

**Running**:
For a User Service, launchd reports an active process for the job.

### Log rotation

**Rotation preference**:
A User Service's opt-in to automatic checks of its stdout and stderr paths. Independent of its launch policy and whether the job is loaded.

**Rotation rule**:
The authorization to rotate a distinct log file derived from one or more matching opted-in service plists. Rotation affects all writers, including opted-out services sharing the file.

**Rotator**:
The bundled, one-shot executable run hourly by a shared per-user LaunchAgent.

**Copytruncate**:
Publish a compressed copy before truncating the open source in place. Preserves the inode but can lose concurrent writes.

**Bounded tail catch-up**:
Additional size-limited passes that copy bytes appended during the initial snapshot, without chasing a busy writer indefinitely.
