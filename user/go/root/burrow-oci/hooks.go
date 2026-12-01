package main

// hooks.go - the lifecycle's hooks: each program run with its args and
// env, the container's state on its stdin, killed at its timeout. A
// failing createRuntime, createContainer or startContainer hook fails the
// container; poststart and poststop failures are logged and ignored, as
// the runtime spec says. Never runs a hook with a relative path.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"burrow/user/go/root/burrow-oci/spec"
)

// runHooks runs hs in order with the state on stdin; the first failure
// is returned.
func runHooks(kind string, hs []spec.Hook, state []byte) error {
	for _, h := range hs {
		if err := runHook(h, state); err != nil {
			return fmt.Errorf("%s hook %s: %v", kind, h.Path, err)
		}
	}
	return nil
}

func runHook(h spec.Hook, state []byte) error {
	if !strings.HasPrefix(h.Path, "/") {
		return fmt.Errorf("path is not absolute")
	}
	ctx := context.Background()
	if h.Timeout != nil {
		if *h.Timeout <= 0 {
			return fmt.Errorf("timeout %d is not positive", *h.Timeout)
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*h.Timeout)*time.Second)
		defer cancel()
	}
	args := h.Args
	if len(args) == 0 {
		args = []string{h.Path}
	}
	c := exec.CommandContext(ctx, h.Path, args[1:]...)
	c.Args = args
	c.Env = h.Env
	c.Stdin = bytes.NewReader(state)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("timed out after %ds", *h.Timeout)
		}
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// hooksOf returns the config's hooks, or none.
func hooksOf(s *spec.Spec) spec.Hooks {
	if s.Hooks == nil {
		return spec.Hooks{}
	}
	return *s.Hooks
}
