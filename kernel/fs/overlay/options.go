package overlay

// options.go - mount(2)'s option string for an overlay (W41-S03), as
// Linux reads it: options split at commas, lowerdir's layers at colons, a
// backslash keeping either; lowerdir (required), upperdir and workdir
// (both or neither), userxattr (the overlay's own attributes under
// "user.overlay."), volatile (accepted: nothing here waits for a disk),
// and the options podman and containers/storage pass that change nothing
// here (index, metacopy, redirect_dir, xino, nfs_export, uuid,
// default_permissions) accepted; anything else is EINVAL. Pure: paths are
// the caller's to resolve. Docs: WAVE-41-oci-podman.md (S03).

import (
	"strings"
	"syscall"
)

// Options is what mount(2) asked for; Shown is how /proc/mounts lists it.
type Options struct {
	Lowers      []string
	Upper, Work string
	UserXattr   bool
	Volatile    bool
	Shown       string
}

var ignored = map[string]bool{"index": true, "metacopy": true, "redirect_dir": true, "xino": true,
	"nfs_export": true, "uuid": true, "default_permissions": true}

// ParseOptions reads an overlay's option string.
func ParseOptions(data string) (Options, error) {
	var o Options
	var shown []string
	for _, opt := range split(data, ',') {
		key, val, _ := strings.Cut(opt, "=")
		switch {
		case opt == "":
			continue
		case key == "lowerdir":
			for _, l := range split(val, ':') {
				if l == "" {
					return Options{}, syscall.EINVAL
				}
				o.Lowers = append(o.Lowers, unescape(l))
			}
		case key == "upperdir":
			o.Upper = unescape(val)
		case key == "workdir":
			o.Work = unescape(val)
		case opt == "userxattr":
			o.UserXattr = true
		case opt == "volatile":
			o.Volatile = true
		case ignored[key]:
		default:
			return Options{}, syscall.EINVAL
		}
		shown = append(shown, opt)
	}
	if len(o.Lowers) == 0 || (o.Upper == "") != (o.Work == "") {
		return Options{}, syscall.EINVAL
	}
	o.Shown = strings.Join(shown, ",")
	return o, nil
}

// split cuts s at every sep not after a backslash, keeping the escapes.
func split(s string, sep byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case sep:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// unescape drops the backslash before an escaped character.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
