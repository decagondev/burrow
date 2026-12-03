# ADR-0019: Real podman over Burrow's own OCI runtime, Linux's container interfaces in the kernel

- **Status:** Accepted
- **Date:** 2026-12-02
- **Wave:** W41

## Context
W39 gave Burrow jails: namespaces, cgroup v2, veth and a bridge, and a `jail` tool of its own. Containers as people deploy them are something else: OCI images from a registry, a runtime that turns an OCI bundle into a process, a network stack that writes firewall rules, and, increasingly, all of it run by an ordinary user. W41 had to decide whose tools run containers on Burrow, which runtime starts them, what the kernel must serve for them (layered file systems, extended attributes, mount propagation, a firewall, user namespaces, a tun device), and how audit names a container.

## Options
1. **Burrow's own container tool** over W39's `jail`: a pull, an unpacker and a runner of Burrow's. Small, but no other program could deploy to Burrow, and every image feature would be ours to rewrite.
2. **Real podman with a runtime of Burrow's own**: podman, conmon, netavark, aardvark-dns, pasta and nft from their releases, static on a disk; the runtime (`burrow-oci`, in Go) does what runc or crun would, using only the calls the runtime spec names; the kernel serves Linux's interfaces those programs expect.
3. **Real podman with crun or runc** unchanged. The most faithful, but each brings its own large set of calls and features (systemd cgroups, CRIU, idmapped mounts) at once, before Burrow can serve them; a later check, not the first step.

## Decision
We choose option 2.

- podman 6.2 and its helpers are built static into the PODDATA disk at `/opt/pod` (`scripts/podman.sh`), configured by `user/pod/etc/containers` through `pod.env`: cgroupfs (no systemd), netavark with its nftables driver, `burrow-oci` as the runtime.
- `burrow-oci` (`user/go/root/burrow-oci`) implements runc's commands and flags. Its pure `spec` package turns `config.json` into clone flags, mount steps, cgroup files and capability masks; the init builds the container in its own namespaces on one locked thread, waits on `exec.sock` for start, and becomes the process. The runtime-tools validation programs (`make oci-smoke`) pin its behaviour.
- The kernel serves what the programs expect, Linux's way: overlayfs (`kernel/fs/overlay`), extended attributes on ext2 and memfs, mount propagation, nftables over gVisor's own engine (`kernel/nfnl`), user namespaces with Linux's capability rules (`kernel/proc/userns.go`), `/dev/net/tun` for pasta, delegated cgroups, and `clone`'s sharing flags.
- Rootless containers work as on a systemd host: busybox `login` makes `/run/user/<uid>` and delegates `user.slice/user-<uid>.slice` (`user/busybox-patches/login-rundir.patch`), and `newuidmap`/`newgidmap` map `/etc/subuid`'s ranges.
- Audit names a container in `subj.jail` with no new interface: a process with a UTS and a cgroup namespace of its own is in a container, and its hostname is the container's name, because podman's `container_name_as_hostname` is on in Burrow's `containers.conf` (podman passes a container's name to its runtime no other way). A cgroup under `/jails` still names a W39 jail. Ids in a record are the kernel's, with `ns_uid` beside them.

## Consequences
- An OCI image from a registry runs on Burrow the way it does on Linux, as root or as a user, with podman's own commands; the census and the validation programs keep the kernel honest about the calls.
- `burrow-oci` is a second runtime to keep up: a feature podman asks for that it lacks (systemd cgroups, checkpoints, idmapped mounts) is a clear error, never a silent no.
- A container's hostname is its name, minus underscores (podman's rule), unless `--hostname` overrides it, and so is its `subj.jail`: a container that sets its own hostname can rename itself in audit records. The cgroup path and the record's global ids still identify the process.
- crun and runc on Burrow stay a later check: since `burrow-oci` uses only the calls they use, they should follow.
