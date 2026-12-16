# Read-only provider inventory

Provider inventories are explicit, bounded reports. Normal `analyze` never
probes a provider, and provider findings are not scanner cleanup candidates.
Provider output carries its own schema version and status so an unavailable
daemon or unsupported result can be reported without changing filesystem
analysis.

## Docker prototype

Run `reclaimit providers docker [--format plain|json]` to request the Docker
server version and `docker system df --format={{json .}}`. Reclaimit uses fixed
argument vectors with `exec.CommandContext`; it does not invoke a shell. The
command has an eight second default timeout and never exceeds fifteen seconds.
No live provider call is made unless this subcommand is explicitly selected.

The accepted commands follow Docker CLI's documented `docker version
--format` and `docker system df --format` interfaces. See the [Docker CLI
reference](https://docs.docker.com/reference/cli/docker/system/df/) and the
[formatting guide](https://docs.docker.com/engine/cli/formatting/). The server
version is checked before inventory. Counts are typed; human-readable size
values remain strings because their units and display formatting are provider
controlled.

Only the documented `Build Cache` row is marked report-only. Images, local
volumes, VM disks, unknown resource types, malformed rows, and unsupported
output remain protected or fail the inventory closed. Docker Desktop VM disk
reclamation and provider-specific deletion are out of scope. There is no
prune/delete method, and no provider result can be passed to the cleanup
planner.

This prototype uses the installed Docker CLI rather than adding an SDK or
simulator dependency. The CLI is the supported source for the version and disk
usage output being inventoried; a mock daemon would not validate real engine or
Docker Desktop behavior. Tests inject a fake command runner, so they require no
Docker executable or daemon.

Missing CLI/daemon, nonzero exit, timeout, malformed JSON, unknown fields, or
unsupported version output returns an unavailable/failed report with a
sanitized message. Provider failures never block filesystem analysis.
