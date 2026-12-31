package main

// userns.go - a container's own user namespace (W52-S03; podman's
// --userns=keep-id asks for one): create makes it with the init's other new
// namespaces in one clone, and Go's ForkExec writes the spec's uidMappings
// and gidMappings to the child's uid_map and gid_map from here, in the
// runtime's namespace, before the child goes on; the child then becomes the
// new namespace's root, so the init keeps its capabilities across execve.
// exec joins it through burrow-oci-enter (user/oci-enter.c), since a Go
// program has several threads and setns(CLONE_NEWUSER) wants one. Never
// joins a user namespace by path (spec.Namespaces refuses it).
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S03).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"burrow/user/go/root/burrow-oci/spec"
)

// enterName is the helper beside this program on every ext2 root.
const enterName = "burrow-oci-enter"

// initAttr is the init's clone: its new namespaces and, with a user one,
// the maps and the new namespace's root.
func initAttr(s *spec.Spec, clone uintptr) *syscall.SysProcAttr {
	a := &syscall.SysProcAttr{Cloneflags: clone}
	if clone&spec.CloneNewUser == 0 {
		return a
	}
	a.UidMappings = idMaps(s.Linux.UIDMappings)
	a.GidMappings = idMaps(s.Linux.GIDMappings)
	a.GidMappingsEnableSetgroups = true // the process's additionalGids need setgroups inside
	a.Credential = &syscall.Credential{Uid: 0, Gid: 0, NoSetGroups: keepGroups(s)}
	return a
}

func idMaps(m []spec.IDMapping) []syscall.SysProcIDMap {
	out := make([]syscall.SysProcIDMap, len(m))
	for i, x := range m {
		out[i] = syscall.SysProcIDMap{ContainerID: int(x.ContainerID), HostID: int(x.HostID), Size: int(x.Size)}
	}
	return out
}

// execCommand is -exec for container s: run directly, or through
// burrow-oci-enter when the container has its own user namespace. The
// ready pipe is the second descriptor after the preserved ones (runExec).
func execCommand(s *spec.State, e execOpts, user, keep bool) (*exec.Cmd, error) {
	args := []string{"-exec", strconv.Itoa(s.Pid), s.Bundle, e.console, strconv.Itoa(e.preserve)}
	if !user {
		cmd := exec.Command("/proc/self/exe", args...)
		cmd.Args[0] = "burrow-oci"
		return cmd, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ns := "/proc/" + strconv.Itoa(s.Pid) + "/ns/user"
	ready := strconv.Itoa(4 + e.preserve)
	cmd := exec.Command(filepath.Join(filepath.Dir(self), enterName), append([]string{ns, ready, self, "burrow-oci"}, args...)...)
	cmd.Args[0] = enterName
	if keep {
		cmd.Env = append(os.Environ(), "BURROW_OCI_KEEP_GROUPS=1")
	}
	return cmd, nil
}
