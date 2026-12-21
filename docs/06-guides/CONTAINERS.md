# Containers on Burrow

Burrow runs OCI containers with real podman: images pulled from a registry, unpacked into the kernel's overlayfs, started by Burrow's own OCI runtime (`burrow-oci`), networked by netavark through the kernel's nftables, and run by root or by an ordinary user in a user namespace. podman's commands work as on Linux; this guide says what is Burrow's and where it differs. The design is in [ADR-0019](../03-decisions/ADR-0019-containers.md) and ARCHITECTURE.md §7.26, the wave in [WAVE-41](../04-plan/waves/WAVE-41-oci-podman.md). Containers are built from the pieces [JAILS.md](JAILS.md) describes, and [SANDBOXING.md](SANDBOXING.md)'s seccomp profiles apply to them.

For Alpine's packages as everyday programs (a long-lived keep-id container that shares the home, X and sound, driven by `burrow-apk`), see [ALPINE.md](ALPINE.md) (W52).

## 1. Getting podman

```sh
make podman         # podman 6.2, conmon, netavark, aardvark-dns, catatonit, pasta, nft: build/pod-data.img (PODDATA)
make run-unix       # attaches PODDATA at /opt/pod when it is built
```

PODDATA's `pod.env` joins every program's environment when the disk mounts; it names the configuration in `/opt/pod/etc/containers`: cgroupfs (there is no systemd), netavark with its nftables driver, and `burrow-oci` (on every ext2 root as `/bin/burrow-oci`) as the runtime. A container's hostname is its name (`container_name_as_hostname`). Root's images live in `/var/lib/containers/storage`, a user's in `~/.local/share/containers/storage`; podman's run state is under `/run`, a tmpfs on an ext2 root, so it never outlives a restart.

## 2. As root

```sh
podman pull docker.io/library/alpine         # needs the network (make run-unix has one)
podman run --rm alpine echo hi
podman network create demo
podman run -d --name web --network demo -p 8080:8000 python:3.13-alpine python3 -m http.server 8000
podman run --rm --network demo alpine wget -q -O - http://web:8000/    # by name, through aardvark-dns
podman ps; podman logs web; podman stop web; podman rm web
```

`-p` publishes through netavark's DNAT rules in the kernel's nftables (`nft list ruleset` shows them). `make run-unix` forwards only the host's 2222 (to ssh); to reach a published port from the host, add a `hostfwd` for it to the run target's `-nic` (the smokes forward theirs, `tests/smoke/pod-demo.sh`). `--memory`, `--pids-limit` and `--cpus` are cgroup v2 files of the container's group; `--cap-drop`, `--security-opt seccomp=` and `--read-only` work as on Linux.

## 3. As a user

```sh
login burrow                    # login makes /run/user/1000 and delegates a cgroup
podman run --rm alpine id       # uid=0 inside, 1000 outside
podman run -d -p 8081:8000 --name rweb python:3.13-alpine python3 -m http.server 8000
```

busybox `login` does what pam_systemd does on Linux: `/run/user/<uid>` (`XDG_RUNTIME_DIR`, which `/etc/profile` exports) and `user.slice/user-<uid>.slice`, delegated with `pids` and `memory`, so a user's limits hold. `newuidmap` and `newgidmap` map `/etc/subuid` and `/etc/subgid` (`mkroot.py` gives burrow 65536 ids from 100000; `adduser` adds no ranges yet, so another user's containers map one id). A rootless container's network is pasta's, over `/dev/net/tun`, and its published ports are pasta's forwards. `su` does not make a session: use `login`.

## 4. A container as a service

svc runs `podman run` in the foreground; podman forwards svc's SIGTERM to the container, so give it `--init` (catatonit) unless the program handles SIGTERM as pid 1:

```
# /etc/svc/podweb.conf
exec /bin/busybox sh /etc/podweb.sh
restart always
```

`/etc/podweb.sh` reads `/opt/pod/pod.env` and puts `/opt/pod/bin` first in `PATH` (svc gives a service only `PATH`, `HOME` and `SVC_NAME`, and netavark looks for `nft` on `PATH`), then `exec`s `podman run --rm --replace --init --name svcweb -p 8082:8000 ...`.

## 5. Records

Every audit record of a container's process carries `subj.jail` with the container's name: a process with a UTS and a cgroup namespace of its own is in a container, and its hostname names it (ADR-0019). Ids are the kernel's, with `ns_uid` the id inside a user namespace, so a rootless container's root is recorded as uid 1000, `ns_uid` 0. A container that sets its own hostname renames itself in its records; its cgroup and ids do not change.

## 6. What it costs

`make pod-bench` measures it under KVM on four CPUs: `podman run --rm alpine true` takes 1.45 s (the host's podman 1.72 s, rootless with cgroups disabled), a call inside a container costs about what it costs outside (getpid 16 us against 13; the ping-pongs within their noise), the overlay writes 64 MiB as fast as ext2 (0.94 s against 1.01: a container's files are written in place, BUG-0146), and a published port's round trip is 11 ms against 9 for a plain one. A pull is bound by the disk: put the root on virtio-blk (`make run-unix` does), since an IDE disk under nested virtualisation made alpine's pull 171 s instead of 17.

## 7. What is not here

crun and runc (they should follow: `burrow-oci` uses only their calls), `podman build` beyond what needs no buildah features Burrow lacks, Kubernetes and `podman kube`, checkpoint and restore, systemd (`--systemd`, Quadlet), file capabilities, idmapped mounts, time namespaces, cgroup v2's `io` and `cpuset`, and images for another architecture.
