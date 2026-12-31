# 5. Rotate open log files with bounded copytruncate

**Status:** Accepted

## Context

launchd can hand a long-running process open stdout and stderr descriptors. Renaming a log and opening a replacement (including via newsyslog) leaves those writers on the old inode. Restarting a job to reopen logs is not acceptable. Services may share either stream.

## Decision

Use a single hourly pass, not a per-service timer. Group opted-in references by absolute path. Validate against a current plist before work and again before truncation; a missing or modified plist cannot authorize a different destination. Do not depend on job status.

At 10 MiB, stream exactly the initial size from a verified open descriptor into gzip. Include append growth for at most three further passes and **4 MiB total**. Reject shrinkage, a same-size modification detected at a boundary, unbounded growth, short reads and link or identity changes. Finish gzip, mark the archive, sync and close the temporary file, publish without replacement in the same directory, and sync the directory. Reopen and verify the published file and source path; truncate only the original descriptor. Retain the newest five marked UTC archives per file. Retry cleanup on later checks, including below threshold.

## Consequences

The writer keeps its inode and permissions. The observed launchd append behavior is useful, not a guarantee for arbitrary applications: non-append writers may create holes. **Concurrent writes can still be lost**, including an append between the final stat and truncate. Rewrites, including shrink-and-regrow, are not reliably detectable. A continuously busy writer can prevent rotation. This is not suitable for lossless audit logs.

There must be room for both files. Failure before publication leaves the source alone. Interrupted work can leave a hidden temporary file; never delete an unverified file by wildcard. A crash after publication or failed truncation can leave duplicate data. Keep the archive and retry from the live file on the next run; never replay an earlier truncation. History is observational, not a recovery journal. Size and archive count are targets, not quotas.
